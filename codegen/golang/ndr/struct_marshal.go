package ndr

import (
	"fmt"

	"github.com/oiweiwei/midl-gen-go/codegen/golang/emit"
	"github.com/oiweiwei/midl-gen-go/codegen/goprint"
	"github.com/oiweiwei/midl-gen-go/desc"
	"github.com/oiweiwei/midl-gen-go/desc/ndr"
	"github.com/oiweiwei/midl-gen-go/midl"
)

func (p *TypeGenerator) GenStructNDRSizeInfo(ctx *emit.Env) {

	if !ndr.IsConformant(p.Cursor) {
		return
	}

	p.P()
	p.Method("o *"+p.GoTypeName, "NDRSizeInfo() []uint64", func() {

		// the size information of a struct that ends with a conformant struct is asked of that
		// member, which is nil in a value that is about to be read: a nil one is a zero one.
		p.If("o == nil", func() {
			p.P("o", "=", "&"+p.GoTypeName+"{}")
		})

		last := p.Struct().LastField()
		if scopes := desc.Of(last); !scopes.Is(midl.TypeArray) {
			p.P("return", p.O(p.GoFieldName(ctx, last))+".NDRSizeInfo()")
		} else {

			var dims []string

			for i := 0; scopes.IsNotFixedArray(); scopes, i = scopes.Next(), i+1 {
				dims = append(dims, p.GenArraySizeVar(ctx, last, i, scopes, "Size", scopes.Dim().Size().Is()))
			}
			p.Block("return []uint64", func() {
				for _, dim := range dims {
					p.P(dim, ",")
				}
			})
		}

	})
}

func (p *TypeGenerator) GenStructMarshalNDRSizePreamble(ctx *emit.Env, field *midl.Field) {
	if !ndr.IsConformant(p.Cursor) {
		return
	}
	p.P("sizeInfo, ok := ctx.Value(ndr.SizeInfo).([]uint64)")
	p.If("!ok", func() {
		p.P("sizeInfo", "=", p.O("NDRSizeInfo()"))
		p.For("sz1 := range sizeInfo", func() {
			p.GenWriteSize(ctx, p.IVar("sizeInfo", "sz1"))
		})
		p.P("ctx = context.WithValue(ctx, ndr.SizeInfo, sizeInfo)")
	})
}

// DeclaresSizeLocals reports whether the code of the struct member declares the local variables of the array
// size information (sizeInfo, dimLength1, the string buffer and so on): the member is an array that is not
// laid out as plain fixed number of elements.
func (p *TypeGenerator) DeclaresSizeLocals(field *midl.Field) bool {
	scopes := desc.Of(field)
	return scopes.Is(midl.TypeArray) && !p.IsPlainFixedArray(nil, scopes, field)
}

// GenFieldScoped runs gen, that emits the code of the struct member, in its own block if another member of the
// struct declares the same local variables: the members are emitted in one function body, so, e.g., two
// fixed [string] members would declare sizeInfo and dimLength1 twice. A struct with a single such member
// is left unwrapped.
func (p *TypeGenerator) GenFieldScoped(ctx *emit.Env, field *midl.Field, gen func()) {
	n := 0
	for _, f := range p.Struct().Fields {
		if p.DeclaresSizeLocals(f) {
			n++
		}
	}
	if n < 2 || !p.DeclaresSizeLocals(field) {
		gen()
		return
	}
	p.Block("", gen)
}

// GenLittleEndianScope makes a format(little_endian) type code itself little-endian whatever the
// drep of the PDU (MS-OAUT, [SPEC ms-oaut 2.2.23.1]; ndr-improvements.md D2): the previous
// representation comes back when the method returns. go-dcerpc target only: go-msrpc's ndr
// has no SetDataRepresentation, the attribute changes nothing there.
func (p *TypeGenerator) GenLittleEndianScope(ctx *emit.Env) {
	if !p.Target.IsGoDCERPC() || p.Layer() == nil || !p.Layer().Format.LittleEndian {
		return
	}
	p.P("//", "format(little_endian):", "little-endian", "whatever", "the", "data", "representation", "of", "the", "PDU.")
	p.P("defer", "w.SetDataRepresentation(w.SetDataRepresentation(ndr.DefaultDataRepresentation))")
}

// GenFieldLittleEndian emits gen inside a function literal that is little-endian whatever the
// drep when the member carries format(little_endian) ([SPEC ms-oaut 2.2.29.1]: all _wireVARIANT
// members but _varUnion); the members around it keep the drep of the stub. go-dcerpc only.
func (p *TypeGenerator) GenFieldLittleEndian(ctx *emit.Env, field *midl.Field, gen func()) {
	if !p.Target.IsGoDCERPC() || field.Attrs == nil || !field.Attrs.Format.LittleEndian {
		gen()
		return
	}
	p.P("//", "format(little_endian)", field.Name+":", "little-endian", "whatever", "the", "data", "representation", "of", "the", "PDU.")
	p.P("if err := func() error {")
	p.P("defer", "w.SetDataRepresentation(w.SetDataRepresentation(ndr.DefaultDataRepresentation))")
	gen()
	p.P("return nil")
	p.P("}(); err != nil {")
	p.P("return err")
	p.P("}")
}

// GenFieldLittleEndianScope makes the deferred referent of a format(little_endian) member, or a
// format(little_endian) union arm, little-endian for the rest of the enclosing function.
func (p *TypeGenerator) GenFieldLittleEndianScope(ctx *emit.Env, field *midl.Field) {
	if !p.Target.IsGoDCERPC() || field == nil || field.Attrs == nil || !field.Attrs.Format.LittleEndian {
		return
	}
	p.P("//", "format(little_endian)", field.Name+":", "little-endian", "whatever", "the", "data", "representation", "of", "the", "PDU.")
	p.P("defer", "w.SetDataRepresentation(w.SetDataRepresentation(ndr.DefaultDataRepresentation))")
}

func (p *TypeGenerator) GenStructMarshalNDR(ctx *emit.Env) {

	trailingField := p.Struct().LastFieldIndex()
	if ndr.IsConformant(p.Cursor) || ndr.IsVarying(p.Cursor) {
		trailingField--
	}

	p.Method("o *"+p.GoTypeName, "MarshalNDR(ctx context.Context, w ndr.Writer) error", func() {
		p.GenLittleEndianScope(ctx)
		// prepare payload.
		p.CheckErr("o." + p.XXX() + "PreparePayload(ctx)")
		// write size information.
		p.GenStructMarshalNDRSizePreamble(ctx, p.StructLastField())
		// align the structure.
		p.GenDoAlignmentMarshalNDR(ctx, ndr.Alignment(p.Cursor))
		// marshal fields.
		for i, field := range p.Struct().Fields {
			// marshal field.
			p.GenFieldLittleEndian(ctx, field, func() {
				p.GenFieldScoped(ctx, field, func() { p.GenFieldMarshalNDR(ctx, field, desc.Of(field)) })
			})
			// add trailing gap.
			if i == trailingField {
				if f := desc.Of(field); ndr.PlainAlignment(f) != ndr.PlainAlignment(p.Cursor) {
					p.GenDoTrailingGapMarshalNDR(ctx, ndr.Alignment(p.Cursor))
				}
			}
		}
		if p.Layer().Pad != 0 {
			p.P("//", "pad", p.Layer().Pad)
			p.GenDoAlignmentMarshalNDR(ctx, int(p.Layer().Pad))
		}
		p.P("return nil")
	})

}

func (p *TypeGenerator) GenFieldMarshalNDR(ctx *emit.Env, field *midl.Field, scopes *desc.Cursor, index ...interface{}) {

	if scopes == nil || field.Attrs.Ignore {
		// end.
		return
	}

	// reserved field.
	if p.GoFieldName(ctx, field) == "_" {
		p.P("//", "reserved", field.Name)
		p.GenZeroFieldMarshalNDR(ctx.WithVarName(emit.ZeroLen), field, scopes, index...)
		return
	}

	// get variable name.
	name := p.VarName(ctx, index...)
	if name == "" {
		name = p.O(p.IVar(p.GoFieldName(ctx, field), index...))
	}

	switch {

	case scopes.Type().Is(midl.TypeHandle):

		p.P("//", "skip", "[handle]", field.Name)

	case scopes.Type().IsPrimitiveType():

		// marshal primitive type.

		if scopes.IsBool() && midl.PrimitiveTypeSize(scopes.Kind()) > 1 {
			typeName := emit.GoPrimitiveTypeName(scopes.Kind())
			p.IfElse(goprint.Tokens("!", name), func() {
				p.GenWriteTyped("WriteData", p.B(typeName, "0"), typeName, "", "0")
			}, func() {
				p.GenWriteTyped("WriteData", p.B(typeName, "1"), typeName, "", "1")
			})
		} else if typeName := PrimitiveWireTypeName(field, scopes); typeName != "" {
			p.GenWriteTyped("WriteData", p.B(typeName, name), typeName, p.GoScopeTypeName(ctx, p.Layer(), field, scopes), name)
		} else if field.Attrs.Format.Rune {
			// rune of another kind: nothing is written (as before).
		} else {
			p.GenWriteTyped("WriteData", name, emit.GoPrimitiveTypeName(scopes.Kind()), p.GoScopeTypeName(ctx, p.Layer(), field, scopes), name)
		}

	case scopes.Is(midl.TypeEnum):

		// marshal enum.

		p.GenWriteTyped("WriteEnum", p.B(scopes.EnumType(), name), scopes.EnumType().String(), "enum", name)

	case scopes.Is(midl.TypeUnion):

		// marshal union.

		switchVar := "_sw" + p.ToVar(name)
		if !scopes.Union().IsEncapsulated() {
			p.GenerateSwitchIs(ctx, field, scopes, switchVar)
		}

		p.IfElse(goprint.Tokens(name, "!= nil"), func() {
			if !scopes.Union().IsEncapsulated() {
				p.CheckErr(p.B(name+".MarshalUnionNDR", "ctx", "w", switchVar))
			} else {
				p.CheckErr(p.B(name+".MarshalNDR", "ctx", "w"))
			}
		}, func() {
			p.GenZeroUnionFieldMarshalNDR(ctx, field, scopes, index...)
		})

	case scopes.Is(midl.TypeStruct), scopes.Is(midl.TypeInterface):

		// marshal structure.

		p.IfElse(goprint.Tokens(name, "!= nil"), func() {
			p.CheckErr(p.B(name+".MarshalNDR", "ctx", "w"))
		}, func() {
			p.GenZeroStructFieldMarshalNDR(ctx, field, scopes, index...)
		})

	case scopes.Is(midl.TypePointer):

		// marshal pointer.

		var nullChk string

		if next := scopes.Next(); next.Type().IsPrimitiveType() {

			if field.Attrs.DefaultNull != nil {
				if len(field.Attrs.DefaultNull) > 0 {
					for _, expr := range field.Attrs.DefaultNull {
						chk := p.GenExpr(ctx, expr, p.LookupExprField(ctx, expr), "")
						if nullChk == "" {
							nullChk = fmt.Sprintf("!%s", chk)
						} else {
							nullChk = fmt.Sprintf("%s || !%s", nullChk, chk)
						}
					}
				} else {
					nullChk = fmt.Sprintf("%s != %v", name, p.GoTypeZeroValue(ctx, p.Layer(), field, scopes))
				}
			}

			if emit.HasNullMaskBit(ctx, field) {
				if nullChk != "" {
					nullChk += "&& "
				}
				nullChk += fmt.Sprintf("(%s & %s == 0 || %s != %s)", p.O(p.NullMask()), ctx.NullMask+emit.GoFieldName(ctx, field),
					name, p.GoTypeZeroValue(ctx, p.Layer(), field, scopes))
			}

			if nullChk == "" && !scopes.Layer().Pointer.IsWeak(ctx.Operation) {
				p.P("// XXX: pointer default mask was not generated as conditions")
				p.P("// for automatic generation were not met.")
				p.P("// If this behavior is not desired, use goext_default_null([cond]) attribute.")
			}
		}

		if nullChk != "" {
			p.IfElse(goprint.Tokens(nullChk), func() {
				fN := "_ptr_" + field.Name
				p.Composite(goprint.Tokens(fN, ":= ndr.MarshalNDRFunc ( func(ctx context.Context, w ndr.Writer) error"), func() {
					p.GenLittleEndianScope(ctx) // the referent is written after MarshalNDR returned
					p.GenFieldLittleEndianScope(ctx, field)
					p.GenFieldMarshalNDR(ctx, field, scopes.Next(), index...)
					p.P("return nil")
				}, ")")
				p.CheckErr(p.B("w.WritePointer", p.Amp(name), fN))
			}, func() {
				p.GenZeroPointerFieldMarshalNDR(ctx, field, scopes, index...)
			})
		} else {

			sizeChk := ""
			if next := scopes.Next(); next.Is(midl.TypeArray) && !next.Dim().Size().Empty() {
				// immitate memory allocation for conformance array.
				sizeChk = fmt.Sprintf("|| %s > 0", p.GenExpr(ctx, next.Dim().Size().Is(), p.LookupExprField(ctx, next.Dim().Size().Is()), ""))
			}

			p.IfElse(goprint.Tokens(name, "!=", p.GoTypeZeroValue(ctx, p.Layer(), field, scopes), sizeChk), func() {
				fN := "_ptr_" + field.Name
				p.Composite(goprint.Tokens(fN, ":= ndr.MarshalNDRFunc ( func(ctx context.Context, w ndr.Writer) error"), func() {
					p.GenLittleEndianScope(ctx) // the referent is written after MarshalNDR returned
					p.GenFieldLittleEndianScope(ctx, field)
					p.GenFieldMarshalNDR(ctx, field, scopes.Next(), index...)
					p.P("return nil")
				}, ")")
				p.CheckErr(p.B("w.WritePointer", p.Amp(name), fN))
			}, func() {
				p.GenZeroPointerFieldMarshalNDR(ctx, field, scopes, index...)
			})
		}

	case scopes.Is(midl.TypeArray):

		// marshal array.

		ctx := ctx.WithNullMask("") /* clear null mask as arrays are unsupported */

		if !p.GenMarshalSizeInfo(ctx, field, scopes, index...) {
			break
		}

		idx := p.Var("i", len(index)+1)

		if scopes.Dim().IsString {
			name = p.GenWriteStringBuffer(ctx, scopes, field, index...)
			ctx, index = ctx.WithVarName(name), nil
		}

		if scopes.Dim().NoSizeLimit {
			p.For(goprint.Tokens(idx, ":= range", name), func() {
				p.P(idx, ":=", idx)
				p.GenFieldMarshalNDR(ctx, field, scopes.Next(), append(index, idx)...)
			})
			break
		}

		p.For(goprint.Tokens(idx, ":= range", name), func() {
			// iterate over the array.
			p.P(idx, ":=", idx)
			if p.IsFixedLayout(scopes) {
				// break if index exceeds the fixed-array limit.
				p.If(goprint.Tokens(p.B("uint64", idx), ">=", scopes.Array().Size()), func() {
					p.P("break")
				})
			} else {
				// break if index exceeds the conformance/varyingness limit.
				p.If(goprint.Tokens(p.B("uint64", idx), ">=", p.IVar("sizeInfo", scopes.Dim().Dimension)), func() {
					p.P("break")
				})
			}
			p.GenFieldMarshalNDR(ctx, field, scopes.Next(), append(index, idx)...)
		})

		p.GenZeroFieldMarshalNDR(ctx, field, scopes, index...)

	case scopes.Is(midl.TypePipe) && p.Target.IsGoDCERPC():

		p.P("//", "marshal", "pipe", field.Name)
		p.CheckErr(p.B("call.MarshalPipe", "ctx", "w", "&"+p.GoScopeTypeName(ctx, p.Layer(), field, scopes, true)+"Codec", name, "0"))

	case scopes.Is(midl.TypePipe):

		p.P("//", "marshal", "pipe", field.Name)

		field := p.GenPipeField(ctx, scopes.Type())

		p.If(goprint.Tokens(name, "!= nil"), func() {
			p.For(goprint.Tokens("_chunk := range", name+".Pipe()"), func() {
				p.GenFieldMarshalNDR(ctx.WithVarName("_chunk"), field, desc.Of(field))
			})
		})
		p.GenWriteSize(ctx, "0")

	default:
		p.P("//", "FIXME", "unknown type", field.Name)
	}
}

// IsPlainFixedArray reports whether the array at the cursor is a fixed array that is written as its
// elements, with no size information. A fixed [string] is not: it is a varying string, its offset
// and actual count are written (C706: "Varying Strings"; the same in Samba's pidl) wherever the
// member is in the struct. It used to be that the offset and the count were written only if the string
// was the last member.
func (p *TypeGenerator) IsPlainFixedArray(ctx *emit.Env, scopes *desc.Cursor, field *midl.Field) bool {
	return !ndr.IsTopLevelArray(scopes) && p.IsFixedLayout(scopes)
}

// IsFixedLayout reports whether the array at the cursor is laid out as its fixed number of elements:
// it is not a string (a varying string) and has no length_is (a varying array).
func (p *TypeGenerator) IsFixedLayout(scopes *desc.Cursor) bool {
	return scopes.Array().IsFixed() && !scopes.Dim().IsString && scopes.Dim().LengthIs.IsEmpty()
}

func (p *TypeGenerator) GenMarshalSizeInfo(ctx *emit.Env, field *midl.Field, scopes *desc.Cursor, index ...interface{}) bool {

	// get variable name.
	name := p.VarName(ctx, index...)
	if name == "" {
		name = p.O(p.IVar(p.GoFieldName(ctx, field), index...))
	}

	if p.IsPlainFixedArray(ctx, scopes, field) {
		return true
	}

	isConformant, isVarying := ndr.IsConformant(scopes), ndr.IsVarying(scopes)

	if field.Position == 0 || ndr.IsTopLevelArray(scopes) {

		// for non-top level array size information is handled via NDRSizeInfo.

		if dim := scopes.Dim(); dim.IsString && !dim.NoSizeLimit && dim.Size().Empty() && dim.LengthIs.IsEmpty() {

			// top-level string.

			if name == emit.ZeroLen {
				name = `""`
			}

			switch scopes.Next().Kind() {
			case midl.TypeWChar, midl.TypeUint16, midl.TypeInt16:
				if dim.IsNullTerminated {
					p.CheckErr(p.B("ndr.WriteUTF16NString", "ctx", "w", name))
				} else {
					p.CheckErr(p.B("ndr.WriteUTF16String", "ctx", "w", name))
				}
			case midl.TypeUChar, midl.TypeChar, midl.TypeUint8:
				if dim.IsNullTerminated {
					p.CheckErr(p.B("ndr.WriteCharNString", "ctx", "w", name))
				} else {
					p.CheckErr(p.B("ndr.WriteCharString", "ctx", "w", name))
				}
			}

			return false

			// else, string length should be retrieved from external parameters
			// size is, length is, and so on.
		}

		if isConformant {

			dims := []string{}
			for scopes, i := scopes, len(index); scopes.IsNotFixedArray(); scopes, i = scopes.Next(), i+1 {
				dims = append(dims, p.GenArraySizeVar(ctx, field, i, scopes, "Size", scopes.Dim().Size().Is()))
				// write max_count.
				p.GenWriteSize(ctx, dims[len(dims)-1])
			}

			p.Block("sizeInfo := []uint64", func() {
				for _, dim := range dims {
					p.P(dim, ",")
				}
			})
		}
	}

	if isVarying {

		if !isConformant {
			p.Block("sizeInfo := []uint64", func() {
				for scopes, i := scopes, len(index); scopes.IsNotFixedArray(); scopes, i = scopes.Next(), i+1 {
					p.P(0, ",")
				}
			})
		}

		for scopes, i := scopes, len(index); scopes.IsNotFixedArray(); scopes, i = scopes.Next(), i+1 {
			dim := p.GenArraySizeVar(ctx, field, i, scopes, "Length", scopes.Dim().LengthIs)
			if !isConformant {
				if scopes.Array().IsFixed() && !scopes.Dim().IsString {
					// a fixed array holds no more than its size.
					p.If(goprint.Tokens(dim, ">", scopes.Array().Size()), func() {
						p.P(dim, "=", p.B("uint64", scopes.Array().Size()))
					})
				}
				p.P(p.IVar("sizeInfo", scopes.Dim().Dimension), "=", dim)
			} else {
				p.IfElse(goprint.Tokens(dim, ">", p.IVar("sizeInfo", scopes.Dim().Dimension)), func() {
					p.P(dim, "=", p.IVar("sizeInfo", scopes.Dim().Dimension))
				}, func() {
					// reset the size information back for padding and etc.
					p.P(p.IVar("sizeInfo", scopes.Dim().Dimension), "=", dim)
				})
			}
			// write offset.
			p.GenWriteSize(ctx, 0)
			// write actual_count.
			p.GenWriteSize(ctx, dim)
		}
	}

	return true
}

func (p *TypeGenerator) GenArraySizeVar(ctx *emit.Env, field *midl.Field, i int, scopes *desc.Cursor, name string, sizeExpr midl.Expr) string {

	if !scopes.IsNotFixedArray() {
		return ""
	}

	dimVar := p.Var("dim"+name, i+1)

	if !sizeExpr.IsEmpty() {
		p.P(dimVar, ":=", p.B("uint64", p.GenExpr(ctx, sizeExpr, p.LookupExprField(ctx, sizeExpr), "uint64")))
		// check minimum value borders.
		if to, val, ok := p.GetMinVarValue(ctx, sizeExpr); ok {
			p.If(goprint.Tokens(p.GenExpr(ctx, to, p.LookupExprField(ctx, to), ""), "<", val), func() {
				p.P(dimVar, "=", "uint64(0)")
			})
		}
		return dimVar
	}

	if i == 0 {
		// short-path.
		// get variable name.
		name := p.VarName(ctx)
		if name == "" {
			name = p.O(emit.GoFieldName(ctx, field))
		}
		p.P(dimVar, ":=", p.DataLen(ctx, field, scopes, name))
		return dimVar
	}

	// calculate size on the fly.
	p.P(dimVar, ":=", "uint64(0)")
	p.GenRange(ctx, p.O(p.GoFieldName(ctx, field)), 0, i, func(ctx *emit.Env, n string) {
		lenVar := p.Var("len" + emit.Title(dimVar))
		p.If(goprint.Tokens(lenVar, ":=", p.DataLen(ctx, field, scopes, n), ";", lenVar, ">", dimVar), func() {
			p.P(dimVar, "=", lenVar)
		})
	})

	return dimVar
}

// GenWriteStringBuffer function ...
func (p *TypeGenerator) GenWriteStringBuffer(ctx *emit.Env, scopes *desc.Cursor, field *midl.Field, index ...interface{}) string {

	name := p.O(p.IVar(p.GoFieldName(ctx, field), index...))

	// XXX: either use ZeroString as a pointer discriminator.
	// p.P(name, "=", p.B("strings.TrimPrefix", name, "ndr.ZeroString"))

	varName := p.BufVar(name)

	if field.Attrs.Format.MultiSize {
		p.P("var", varName, "[]uint16")
		p.For(goprint.Tokens("i1 := range", name), func() {
			p.P(varName, "=", p.B("append", varName, p.B("utf16.Encode", p.B("[]rune", p.Var(name, "[i1]")))+"..."))
			p.P(varName, "=", p.B("append", varName, p.B("uint16", "0")))
		})
		p.P(varName, "=", p.B("append", varName, p.B("uint16", "0")))
		return varName
	}

	switch scopes := scopes.Next(); scopes.Kind() {
	case midl.TypeWChar, midl.TypeUint16, midl.TypeInt16:
		p.P(varName, ":=", p.B("utf16.Encode", p.B("[]rune", name)))
	case midl.TypeChar, midl.TypeUChar, midl.TypeInt8, midl.TypeUint8:
		p.P(varName, ":=", p.B("[]byte", name))
	default:
		p.P(`return errors.New("cannot handle ` + scopes.Kind().String() + ` to string type conversion")`)
	}

	if scopes.Dim().NoSizeLimit {
		// skip for unlimited size types.
		return varName
	}

	if scopes.Dim().IsNullTerminated {

		// declared with [string] attribute. size written should be one less
		// to include zero.

		if scopes.Array().IsFixed() {
			size := scopes.Array().Size()
			p.If(goprint.Tokens(p.B("uint64", p.Len(varName)), ">", size, "- 1"), func() {
				p.P(varName, "=", varName+fmt.Sprintf("[:%d-1]", size))
			})
		} else {
			sizeInfo := p.IVar("sizeInfo", scopes.Dim().Dimension)
			p.If(goprint.Tokens(p.B("uint64", p.Len(varName)), ">", sizeInfo, "- 1"), func() {
				p.P(varName, "=", varName+p.IVar("", ":"+sizeInfo+"-1"))
			})
		}

		zeroValue := p.B(emit.GoPrimitiveTypeName(scopes.Next().Kind()), "0")

		// append zeroValue only if string is not zero.
		p.If(goprint.Tokens(name, "!= ndr.ZeroString"), func() {
			p.P(varName, "=", p.B("append", varName, zeroValue))
		})

	} else {

		if scopes.Array().IsFixed() {
			size := scopes.Array().Size()
			p.If(goprint.Tokens(p.B("uint64", p.Len(varName)), ">", size), func() {
				p.P(varName, "=", varName+fmt.Sprintf("[:%d]", size))
			})
		} else {
			sizeInfo := p.IVar("sizeInfo", scopes.Dim().Dimension)
			p.If(goprint.Tokens(p.B("uint64", p.Len(varName)), ">", sizeInfo), func() {
				p.P(varName, "=", varName+p.IVar("", ":"+sizeInfo))
			})
		}
	}

	return varName
}

// PrimitiveWireTypeName returns the Go type a primitive field value is converted to before it is
// written (ndr.Int3264 / ndr.Uint3264 for the 32/64-bit polymorphic types, uint8 / uint16 for a rune),
// or "" when the value is written as its own Go type. The normal and the zero (reserved) field
// paths both use it, so a reserved field has the same wire width as a named one.
func PrimitiveWireTypeName(field *midl.Field, scopes *desc.Cursor) string {
	switch {
	case scopes.Is(midl.TypeInt32_64):
		return "ndr.Int3264"
	case scopes.Is(midl.TypeUint32_64):
		return "ndr.Uint3264"
	case field.Attrs.Format.Rune:
		switch scopes.Kind() {
		case midl.TypeChar, midl.TypeUChar, midl.TypeUint8:
			return "uint8"
		case midl.TypeWChar, midl.TypeUint16, midl.TypeInt16:
			return "uint16"
		}
	}
	return ""
}
