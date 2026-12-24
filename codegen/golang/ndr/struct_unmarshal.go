package ndr

import (
	"github.com/oiweiwei/midl-gen-go/codegen/golang/emit"
	"github.com/oiweiwei/midl-gen-go/codegen/goprint"
	"github.com/oiweiwei/midl-gen-go/desc"
	"github.com/oiweiwei/midl-gen-go/desc/ndr"
	"github.com/oiweiwei/midl-gen-go/midl"
)

func (p *TypeGenerator) GenStructUnmarshalNDR(ctx *emit.Env) {

	trailingField := p.Struct().LastFieldIndex()
	if ndr.IsConformant(p.Cursor) || ndr.IsVarying(p.Cursor) {
		trailingField--
	}

	p.Method("o *"+p.GoTypeName, "UnmarshalNDR(ctx context.Context, w ndr.Reader) error", func() {
		p.GenLittleEndianScope(ctx)
		// size checks.
		p.GenStructUnmarshalNDRSizeCheck(ctx)
		// write size information.
		p.GenStructUnmarshalNDRSizePreamble(ctx, p.StructLastField())
		// align the structure.
		p.GenDoAlignmentUnmarshalNDR(ctx, ndr.Alignment(p.Cursor))
		// unmarshal fields.
		for i, field := range p.Struct().Fields {
			p.GenFieldLittleEndian(ctx, field, func() {
				p.GenFieldScoped(ctx, field, func() { p.GenFieldUnmarshalNDR(ctx, field, desc.Of(field)) })
			})
			if i == trailingField {
				if f := desc.Of(field); ndr.PlainAlignment(f) != ndr.PlainAlignment(p.Cursor) {
					p.GenDoTrailingGapUnmarshalNDR(ctx, ndr.Alignment(p.Cursor))
				}
			}
		}
		if p.Layer().Pad != 0 {
			p.P("//", "pad", p.Layer().Pad)
			p.GenDoAlignmentUnmarshalNDR(ctx, int(p.Layer().Pad))
		}

		for _, field := range p.Struct().Fields {
			if field.Attrs.Ignore && !field.DefaultValue.IsEmpty() {
				p.P("//", "default value for ignored field", field.Name)
				expr := field.DefaultValue
				p.P(p.EO(ctx, field.Name), "=", p.B(
					p.GoFieldTypeName(ctx, p.Layer(), field),
					p.GenExpr(ctx, expr, p.LookupExprField(ctx, expr), ""),
				))
			}
		}

		p.GenUnmarshalRangeCheck(ctx, p.Struct().Fields)

		p.P("return nil")
	})

}

func (p *TypeGenerator) GenStructUnmarshalNDRSizeCheck(ctx *emit.Env) {
	if rng := p.Layer().Range; rng != nil {
		if rng.Min == rng.Max && rng.Min > 0 {
			p.If(goprint.Tokens("w.Len() !=", rng.Min, "/* size-is check */"), func() {
				p.P("return", "nil")
			})
		} else {
			if rng.Min > 0 {
				p.If(goprint.Tokens("w.Len() <", rng.Min, "/* min-is check */"), func() {
					p.P("return", "nil")
				})
			}
			if rng.Max > 0 {
				p.If(goprint.Tokens("w.Len() >", rng.Max, "/* max-is check */"), func() {
					p.P("return", "nil")
				})
			}
		}
	}
}

func (p *TypeGenerator) GenStructUnmarshalNDRSizePreamble(ctx *emit.Env, field *midl.Field) {
	if !ndr.IsConformant(p.Cursor) {
		return
	}
	p.P("sizeInfo, ok := ctx.Value(ndr.SizeInfo).([]uint64)")
	p.If("!ok", func() {
		p.P("sizeInfo", "=", p.O("NDRSizeInfo()"))
		p.For("i1 := range sizeInfo", func() {
			p.GenReadSize(ctx, "sizeInfo[i1]")
		})
		p.P("ctx = context.WithValue(ctx, ndr.SizeInfo, sizeInfo)")
	})
}

func (p *Emitter) GenReadSize(ctx *emit.Env, sz interface{}) {
	p.CheckErr(p.B("w.ReadSize", p.Amp(sz)))
}

func (p *TypeGenerator) GenFieldUnmarshalNDR(ctx *emit.Env, field *midl.Field, scopes *desc.Cursor, index ...interface{}) {

	if scopes == nil || field.Attrs.Ignore {
		// end.
		return
	}

	var name string

	// reserved field.
	if p.GoFieldName(ctx, field) == "_" && !ctx.Reserved {
		ctx = ctx.WithReserved()
		typeName := p.GoScopeTypeName(ctx, p.Layer(), field, scopes)
		p.P("//", "reserved", field.Name)
		name = "_" + field.Name
		p.P("var", name, typeName)
		ctx, index = ctx.WithVarName(name), nil
	}

	// get variable name.
	if name = p.VarName(ctx, index...); name == "" {
		name = p.O(p.IVar(p.GoFieldName(ctx, field), index...))
	}

	switch {

	case scopes.Type().Is(midl.TypeHandle):

		p.P("//", "skip", "[handle]", field.Name)

	case scopes.Type().IsPrimitiveType():

		// marshal primitive type.

		if scopes.IsBool() && midl.PrimitiveTypeSize(scopes.Kind()) > 1 {

			typeName := emit.GoPrimitiveTypeName(scopes.Kind())

			varName := "_b" + p.ToVar(name)
			p.P("var", varName, typeName)

			p.GenReadTyped("ReadData", p.Amp(varName), typeName, typeName, p.Amp(varName))

			p.P(name, "=", varName, "!=", "0")

		} else if scopes.Is(midl.TypeInt32_64) {
			p.GenReadTyped("ReadData", p.B(p.BPtr("ndr.Int3264"), p.Amp(name)), "ndr.Int3264", p.GoScopeTypeName(ctx, p.Layer(), field, scopes), p.Amp(name))
		} else if scopes.Is(midl.TypeUint32_64) {
			p.GenReadTyped("ReadData", p.B(p.BPtr("ndr.Uint3264"), p.Amp(name)), "ndr.Uint3264", p.GoScopeTypeName(ctx, p.Layer(), field, scopes), p.Amp(name))
		} else if field.Attrs.Format.Rune {
			varName, varType := "_"+p.ToVar(name), ""
			switch scopes.Kind() {
			case midl.TypeChar, midl.TypeUChar, midl.TypeInt8, midl.TypeUint8:
				varType = "uint8"
				p.P("var", varName, "uint8")
			case midl.TypeWChar, midl.TypeUint16, midl.TypeInt16:
				varType = "uint16"
				p.P("var", varName, "uint16")
			}
			p.GenReadTyped("ReadData", p.Amp(varName), varType, varType, p.Amp(varName))
			p.P(name, "=", p.B("rune", varName))
		} else {
			p.GenReadTyped("ReadData", p.Amp(name), emit.GoPrimitiveTypeName(scopes.Kind()), p.GoScopeTypeName(ctx, p.Layer(), field, scopes), p.Amp(name))
		}

	case scopes.Is(midl.TypeEnum):

		// marshal enum.
		if !scopes.IsV1Enum() && scopes.Enum().Is32 {
			varName := "_e" + p.ToVar(name)
			p.P(varName, ":=", p.B(scopes.EnumType(), name))
			p.GenReadTyped("ReadEnum", p.Amp(varName), scopes.EnumType().String(), scopes.EnumType().String(), p.Amp(varName))
			p.P(name, "=", p.B(p.GoScopeTypeName(ctx, p.Layer(), field, scopes), varName))
		} else {
			p.GenReadTyped("ReadEnum", p.B(p.BPtr(scopes.EnumType()), p.Amp(name)), scopes.EnumType().String(), "enum", p.Amp(name))
		}

	case scopes.Is(midl.TypeUnion):

		// marshal union.

		typeName := p.GoScopeTypeName(ctx, p.Layer(), field, scopes, true)

		p.If(goprint.Tokens(name, "== nil"), func() {
			p.P(name, "=", p.Amp(typeName), "{}")
		})

		switchVar := "_sw" + p.ToVar(name)
		if !scopes.Union().IsEncapsulated() {
			p.GenerateSwitchIs(ctx, field, scopes, switchVar)
		}

		if !scopes.Union().IsEncapsulated() {
			p.CheckErr(p.B(name+".UnmarshalUnionNDR", "ctx", "w", switchVar))
		} else {
			p.CheckErr(p.B(name+".UnmarshalNDR", "ctx", "w"))
		}

	case scopes.Is(midl.TypeStruct), scopes.Is(midl.TypeInterface):

		// marshal structure.

		typeName := p.GoScopeTypeName(ctx, p.Layer(), field, scopes, true)

		p.If(goprint.Tokens(name, "== nil"), func() {
			p.P(name, "=", p.Amp(typeName), "{}")
		})

		p.CheckErr(p.B(name+".UnmarshalNDR", "ctx", "w"))

	case scopes.Is(midl.TypePointer):

		fN := "_ptr_" + field.Name

		// render deferred unmarshalling function.
		p.Composite(goprint.Tokens(fN, ":= ndr.UnmarshalNDRFunc ( func(ctx context.Context, w ndr.Reader) error"), func() {
			p.GenLittleEndianScope(ctx) // the referent is read after UnmarshalNDR returned
			p.GenFieldLittleEndianScope(ctx, field)
			p.GenFieldUnmarshalNDR(ctx, field, scopes.Next(), index...)
			p.P("return nil")
		}, ")")

		// render setter function.
		sN := "_s" + "_" + field.Name
		decl := p.GoScopeTypeName(ctx, p.Layer(), field, scopes)

		p.Block(goprint.Tokens(sN, ":= func(ptr any)"), func() {
			p.Switch("ptr := ptr.(type)", func() {
				p.P("case", p.Ptr(decl), ":")
				p.IfElse("ptr == nil", func() {
					p.P(name, "=", p.GoTypeZeroValue(ctx, p.Layer(), field, scopes))
				}, func() {
					p.P(name, "=", p.Ptr("ptr"))
				})
				p.P("default:")
				p.P(p.B("w.SetErr", `fmt.Errorf("invalid pointer type %T for field `+name+`", ptr)`))
			})
		})

		if emit.HasNullMaskBit(ctx, field) && scopes.Next().Type().IsPrimitiveType() {
			mN := "_m" + "_" + field.Name
			p.P(mN, ":=", "func() {", p.O(p.NullMask()), "|=", ctx.NullMask+emit.GoFieldName(ctx, field), "}")
			// read the pointer.
			p.CheckErr(p.GenReadPointer(ctx, scopes, p.Amp(name), sN, mN, fN))
		} else {
			// read the pointer.
			p.CheckErr(p.GenReadPointer(ctx, scopes, p.Amp(name), sN, "", fN))
		}

	case scopes.Is(midl.TypeArray):

		// marshal array.

		ctx := ctx.WithNullMask("") /* clear null mask as arrays are unsupported */

		isConformant, isVarying := ndr.IsConformant(scopes), ndr.IsVarying(scopes)

		dim := 0
		for scopes := scopes; scopes.IsNotFixedArray(); scopes = scopes.Next() {
			dim++
		}

		if field.Position == 0 || ndr.IsTopLevelArray(scopes) {

			if dim := scopes.Dim(); dim.IsString && !dim.NoSizeLimit && dim.Size().Empty() && dim.LengthIs.IsEmpty() {

				// unmarshal string using std-library.

				switch scopes.Next().Kind() {
				case midl.TypeWChar, midl.TypeUint16, midl.TypeInt16:
					if dim.IsNullTerminated {
						p.CheckErr(p.B("ndr.ReadUTF16NString", "ctx", "w", p.Amp(name)))
					} else {
						p.CheckErr(p.B("ndr.ReadUTF16String", "ctx", "w", p.Amp(name)))
					}
				case midl.TypeUChar, midl.TypeChar, midl.TypeUint8, midl.TypeInt8:
					if dim.IsNullTerminated {
						p.CheckErr(p.B("ndr.ReadCharNString", "ctx", "w", p.Amp(name)))
					} else {
						p.CheckErr(p.B("ndr.ReadCharString", "ctx", "w", p.Amp(name)))
					}
				}
				break
			}

			if isConformant {
				// initialize sizeInfo.
				p.Block("sizeInfo := []uint64", func() {
					for i := 0; i < dim; i++ {
						p.P("0", ",")
					}
				})

				p.For("sz1 := range sizeInfo", func() {
					// read max count.
					p.GenReadSize(ctx, p.IVar("sizeInfo", "sz1"))
				})
			}
		}

		// XXX: for non-wire marshaling try to set size-info.
		if isConformant && !isVarying && !ctx.Operation && !ctx.Reserved {
			if sz := scopes.Dim().Size(); !sz.Empty() {
				// check minimum value borders.
				szVar := p.IVar("sizeInfo", scopes.Dim().Dimension)
				p.P("//", "XXX: for opaque unmarshaling")
				if to, val, ok := p.GetMinVarValue(ctx, sz.Is()); ok {
					exprTo := p.GenExpr(ctx, to, field, "uint64", "_to")
					p.If(goprint.Tokens(exprTo, ">", val, "&&", szVar, "== 0"), func() {
						exprSz := p.GenExpr(ctx, sz.Is(), field, "", "_sz")
						p.P(szVar, "=", p.B("uint64", exprSz))
					})
				} else {
					exprSz := p.GenExpr(ctx, sz.Is(), field, "uint64")
					p.If(goprint.Tokens(exprSz, "> 0 &&", szVar, "== 0"), func() {
						p.P(szVar, "=", p.B("uint64", exprSz))
					})
				}
			}
		}

		if isVarying && !p.IsPlainFixedArray(ctx, scopes, field) {

			if !isConformant {
				// initialize sizeInfo.
				p.Block("sizeInfo := []uint64", func() {
					for i := 0; i < dim; i++ {
						p.P("0", ",")
					}
				})
			}

			p.For("sz1 := range sizeInfo", func() {
				// read offset: its own variable, a non-zero offset is refused (C706 14.3.3.3).
				p.P("var", "_offset", "uint64")
				p.GenReadSize(ctx, "_offset")
				p.If("_offset != 0", func() {
					p.P("return", p.B("fmt.Errorf", `"varying array: non-zero offset %d is not supported"`, "_offset"))
				})
				// read actual count.
				p.GenReadSize(ctx, p.IVar("sizeInfo", "sz1"))
			})
		}

		idx := p.Var("i", len(index)+1)

		origName, decl := name, p.GoScopeTypeName(ctx, p.Layer(), field, scopes)

		if scopes.Dim().IsString {

			name = p.BufVar(name)
			ctx, index = ctx.WithVarName(name), nil

			// replace decl with buffer type name.
			switch scopes := scopes.Next(); scopes.Kind() {
			case midl.TypeWChar, midl.TypeUint16, midl.TypeInt16:
				decl = "[]uint16"
			case midl.TypeChar, midl.TypeUChar, midl.TypeInt8, midl.TypeUint8:
				decl = "[]byte"
			}

			p.P("var", name, decl)
		}

		if scopes.Dim().NoSizeLimit {
			p.For(goprint.Tokens(idx+" := 0;", "w.Len() > 0;", idx+"++"), func() {
				p.P(idx, ":=", idx)
				p.P(name, "=", p.B("append", name, p.GoTypeZeroValue(ctx, p.Layer(), field, scopes.Next())))
				p.GenFieldUnmarshalNDR(ctx, field, scopes.Next(), append(index, idx)...)
			})

			if scopes.Dim().IsString {
				if field.Attrs.Format.MultiSize {
					tmpName := "_tmp" + name
					p.P(tmpName, ":=", p.B("string", p.B("utf16.Decode", name)))
					p.If(goprint.Tokens(tmpName, "=", p.B("strings.TrimRight", tmpName, "ndr.ZeroString"), ";", tmpName, "!= \"\""), func() {
						p.P(origName, "=", p.B("strings.Split", tmpName, "ndr.ZeroString"))
					})
					break
				}

				// convert utf16/byte array back to string.
				p.GenStringBufferUnmarshalNDR(ctx, field, scopes, name, origName)
			}
			break
		}

		if p.IsFixedLayout(scopes) {
			p.P(name, "=", p.B("make", decl, scopes.Array().Size()))
		} else {
			szVar := p.IVar("sizeInfo", scopes.Dim().Dimension)
			p.If(goprint.Tokens(szVar, ">", p.B("uint64", "w.Len()"), "/* sanity-check */"), func() {
				p.P("return", `fmt.Errorf("buffer overflow for size %d of array `+name+`", `, szVar, `)`)
			})
			p.P(name, "=", "make(", decl, ",", szVar, ")")
		}

		p.For(goprint.Tokens(idx, ":= range", name), func() {
			// iterate over the array.
			p.P(idx, ":=", idx)
			p.GenFieldUnmarshalNDR(ctx, field, scopes.Next(), append(index, idx)...)
		})

		if scopes.Dim().IsString {

			if field.Attrs.Format.MultiSize {
				tmpName := "_tmp" + name
				p.P(tmpName, ":=", p.B("string", p.B("utf16.Decode", name)))
				p.If(goprint.Tokens(tmpName, "=", p.B("strings.TrimRight", tmpName, "ndr.ZeroString"), ";", tmpName, "!= \"\""), func() {
					p.P(origName, "=", p.B("strings.Split", tmpName, "ndr.ZeroString"))
				})
				break
			}

			// convert utf16/byte array back to string.
			p.GenStringBufferUnmarshalNDR(ctx, field, scopes, name, origName)
		}

	case scopes.Is(midl.TypePipe) && p.Target.IsGoDCERPC():

		p.If(goprint.Tokens(name, "== nil"), func() {
			// buffered: the reader gets the chunks, then io.EOF (closed: nothing comes on the channel)
			p.P("_pipe", ":=", p.B(p.GoScopeTypeNameWithN(ctx, p.Layer(), field, scopes, true, "New")))
			p.P("_pipe.Close()")
			p.P(name, "=", "_pipe")
		})
		p.CheckErr(p.B("call.UnmarshalPipe", "ctx", "w", "&"+p.GoScopeTypeName(ctx, p.Layer(), field, scopes, true)+"Codec", name, "0"))

	case scopes.Is(midl.TypePipe):

		{
			p.If(goprint.Tokens(name, "== nil"), func() {
				p.P(name, "=", p.B(p.GoScopeTypeNameWithN(ctx, p.Layer(), field, scopes, true, "New")))
			})

			field := p.GenPipeField(ctx, scopes.Type())
			scopes := desc.Of(field)

			p.For("", func() {
				p.P("var", "_chunk", p.GoFieldTypeName(ctx, desc.Of(field).Layer(), field))
				p.GenFieldUnmarshalNDR(ctx.WithVarName("_chunk"), field, scopes)
				p.If(goprint.Tokens(p.Len("_chunk"), "== 0 /* end */"), func() {
					p.P("break")
				})

				p.P(name + ".Append(_chunk)")
			})
		}

	default:
		p.P("//", "FIXME:", "unknown type", field.Name)
	}

	if scopes.Is(midl.TypeArray) {

		if field.Attrs.Format.Hex {
			varName := "_hex_" + field.Name
			p.P(varName, ",", "err", ":=", p.B(p.AddImport(emit.HexImport)+"."+"DecodeString", p.B("string", name)))
			p.If("err != nil", func() {
				p.P("return", "err")
			})
			p.P(name, "=", varName)
		}

		if len(field.Attrs.Layout) > 0 {
			for _, field := range field.Attrs.Layout {
				fN := "_layout_" + field.Name
				p.Composite(goprint.Tokens(fN, ":= ndr.UnmarshalNDRFunc ( func(ctx context.Context, w ndr.Reader) error"), func() {
					p.GenFieldUnmarshalNDR(ctx, field, desc.Of(field), index...)
					p.P("return nil")
				}, ")")
				p.If(goprint.Tokens(p.Len(name), "> 0"), func() {
					p.CheckErr(p.B(p.B("w.WithBytes", name)+".Unmarshal", "ctx", fN))
				})
			}
		}
	}

	if ctx.Reserved && (scopes.IsBool() && midl.PrimitiveTypeSize(scopes.Kind()) > 1) {
		// XXX: guard.
		p.P("_", "=", name)
	}

}

func (p *TypeGenerator) GenStringBufferUnmarshalNDR(ctx *emit.Env, field *midl.Field, scopes *desc.Cursor, name, origName string) {

	// convert utf16/byte array back to string.
	switch scopes := scopes.Next(); scopes.Kind() {
	case midl.TypeWChar, midl.TypeUint16, midl.TypeInt16:
		if !field.Attrs.Format.PreserveNull {
			p.P(origName, "=", p.B("strings.TrimRight", p.B("string", p.B("utf16.Decode", name)), "ndr.ZeroString"))
		} else {
			p.P(origName, "=", p.B("string", p.B("utf16.Decode", name)))
		}

	case midl.TypeChar, midl.TypeUChar, midl.TypeInt8, midl.TypeUint8:
		if !field.Attrs.Format.PreserveNull {
			p.P(origName, "=", p.B("strings.TrimRight", p.B("string", name), "ndr.ZeroString"))
		} else {
			p.P(origName, "=", p.B("string", name))
		}
	}
}
