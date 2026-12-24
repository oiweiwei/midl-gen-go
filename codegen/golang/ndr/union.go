package ndr

import (
	"fmt"
	"strings"

	"github.com/oiweiwei/midl-gen-go/codegen/golang/emit"
	"github.com/oiweiwei/midl-gen-go/codegen/goprint"
	"github.com/oiweiwei/midl-gen-go/desc"
	"github.com/oiweiwei/midl-gen-go/desc/ndr"
	"github.com/oiweiwei/midl-gen-go/midl"
)

func (p *TypeGenerator) GenUnion(ctx *emit.Env) {

	sw := p.Union().Switch

	if p.Layer().Parent != "" {
		p.P("//", p.GoTypeName, "structure", "represents", emit.RPCName(p.Layer().Parent), "union", "anonymous", "member.")
	} else {
		p.P("//", p.GoTypeName, "structure", "represents", emit.RPCName(p.Alias()), "RPC", "union.")
	}
	if p.Doc != nil {
		p.P("//")
		p.GenComment(ctx, p.Doc.Documentation)
	}

	p.Structure(p.GoTypeName, func() {
		if sw != nil {
			p.P(emit.GoMemberName(ctx, sw.Name), p.SwitchType(ctx, p.Cursor))
		}
		p.CB(func() {
			p.P("Types that are assignable to Value")
			p.P()
			for _, cases := range p.Union().Body {
				if cases.IsDefault && len(cases.Arms) == 0 {
					continue
				}
				p.P("*" + p.UnionArmName(ctx, cases))
			}
		})
		p.P("Value", "is_"+p.GoTypeName, "`json:\"value\"`")
	})

	p.GenerateUnionGetValue(ctx)

	p.P()
	p.Block(goprint.Tokens("type", "is_"+p.GoTypeName, "interface"), func() {
		p.P("ndr.Marshaler")
		p.P("ndr.Unmarshaler")
		p.P("is_"+p.GoTypeName, "()")
	})

	if !p.Union().IsEncapsulated() {
		p.GenerateNDRSwitchValue(ctx)
	}
	p.GenLayout(ctx)
	p.GenUnionMarshalNDR(ctx)
	p.GenUnionUnmarshalNDR(ctx)

	for _, cases := range p.Union().Body {
		// generate interface definition.
		p.GenUnionArm(ctx, cases)
	}
}

func (p *TypeGenerator) GenerateUnionGetValue(ctx *emit.Env) {

	p.P()

	p.Method("o *"+p.GoTypeName, "GetValue() any", func() {
		p.If("o == nil", func() {
			p.P("return", "nil")
		})

		p.Switch("value := (interface{})(o.Value).(type)", func() {
			for _, cases := range p.Union().Body {
				if len(cases.Arms) == 0 || p.GoFieldName(ctx, cases.Arms[0]) == "_" {
					continue
				}

				// determine for-sure.
				p.P("case", "*"+p.UnionArmName(ctx, cases), ":")
				p.If("value != nil", func() {
					if p.IsEmbeddedArmStruct(ctx, cases) {
						p.P("return", "value")
					} else {
						p.P("return", "value."+p.GoFieldName(ctx, cases.Arms[0]))
					}
				})
			}
		})

		p.P("return", "nil")
	})

}

func (p *TypeGenerator) SwitchTypeZeroValue(ctx *emit.Env, switchType string) any {
	switch switchType {
	case "string":
		return `""`
	}
	return 0
}

func (p *TypeGenerator) GenerateNDRSwitchValue(ctx *emit.Env) {

	switchType := p.SwitchType(ctx, p.Cursor)

	p.P()
	p.Method("o *"+p.GoTypeName, goprint.Tokens("NDRSwitchValue(sw "+switchType+")", switchType), func() {
		p.If("o == nil", func() {
			p.P("return", p.B(switchType, p.SwitchTypeZeroValue(ctx, switchType)))
		})
		p.Switch("(interface{})(o.Value).(type)", func() {
			for _, cases := range p.Union().Body {
				if len(cases.Labels) == 0 {
					continue
				}
				// determine for-sure.
				p.P("case", "*"+p.UnionArmName(ctx, cases), ":")
				if len(cases.Labels) > 1 {
					p.Switch("sw", func() {
						var labels []string
						for _, label := range cases.Labels {
							labels = append(labels, p.B(switchType, label))
						}
						p.P("case", strings.Join(labels, ",\n"), ":")
						p.P("return", "sw")
					})
				}
				p.P("return", p.B(switchType, cases.Labels[0]))
			}
		})
		p.P("return", p.B(switchType, p.SwitchTypeZeroValue(ctx, switchType)))
	})
}

func (p *TypeGenerator) GenerateSwitchIs(ctx *emit.Env, field *midl.Field, scopes *desc.Cursor, switchVar string) {
	switchIs, switchType := field.Attrs.SwitchIs, p.SwitchType(ctx, scopes)
	p.P(switchVar, ":=", p.B(switchType, p.GenExpr(ctx, switchIs, p.LookupExprField(ctx, switchIs), switchType)))
}

func (p *TypeGenerator) IsEnumSwitch(ctx *emit.Env, scopes *desc.Cursor) bool {
	if p.Union() != nil && p.Union().IsEncapsulated() {
		return false
	}

	return desc.OfType(scopes.Layer().SwitchType).Is(midl.TypeEnum)
}

func (p *TypeGenerator) SwitchType(ctx *emit.Env, scopes *desc.Cursor) string {

	var switchType string

	if p.Union() != nil && p.Union().IsEncapsulated() {
		switchType = p.Emitter.GoFieldTypeName(ctx, p.Layer(), &midl.Field{
			Attrs: &midl.FieldAttr{},
			Type:  p.Union().Switch.Type,
		})
	} else {
		if scope := desc.OfType(scopes.Layer().SwitchType); scope.Is(midl.TypeEnum) {
			switchType = scope.EnumType().String()
		} else {
			switchType = p.Emitter.GoFieldTypeName(ctx, p.Layer(), &midl.Field{
				Attrs: &midl.FieldAttr{},
				Type:  scopes.Layer().SwitchType,
			})
		}
	}

	return switchType
}

func (p *TypeGenerator) GenUnionMarshalNDR(ctx *emit.Env) {

	p.P()

	switchType := p.SwitchType(ctx, p.Cursor)

	sw := p.Union().Switch

	header := goprint.Tokens("func", "(o *"+p.GoTypeName+")", "MarshalNDR(ctx context.Context, w ndr.Writer)", "error")
	if sw == nil {
		header = goprint.Tokens("func", "(o *"+p.GoTypeName+")", "MarshalUnionNDR(ctx context.Context, w ndr.Writer, sw "+switchType+")", "error")
	}

	p.Block(header, func() {

		p.GenLittleEndianScope(ctx)

		// XXX: perform more strict type checking.
		// p.P("_switch, ok := sw.(" + switchType + ")")
		// p.If("!ok", func() {
		//	p.P("return", `fmt.Errorf("incompatible switch type %%T, expected `+switchType+`", sw)`)
		// })

		swVar := "sw"
		if sw != nil {
			swVar = p.O(emit.GoMemberName(ctx, sw.Name))
		}

		p.GenDoUnionAlignemntMarshalNDR(ctx, ndr.Alignment(p.Cursor))

		if sw != nil {
			if p.IsEnumSwitch(ctx, p.Cursor) {
				p.GenWriteTyped("WriteEnum", p.B(switchType, swVar), switchType, "switch", swVar)
			} else {
				p.GenWriteTyped("WriteData", p.B(switchType, swVar), switchType, "switch", swVar)
			}
		} else {
			if p.IsEnumSwitch(ctx, p.Cursor) {
				p.CheckErr(p.B("w.WriteSwitch", p.B("ndr.Enum", p.B(switchType, swVar))))
			} else {
				p.CheckErr(p.B("w.WriteSwitch", p.B(switchType, swVar)))
			}
		}

		if emit.MSUnion(ctx) && sw == nil {
			p.P("//", "ms_union")
			p.GenDoAlignmentMarshalNDR(ctx, ndr.Alignment(p.Cursor))
		} else {
			p.GenDoUnionAlignemntMarshalNDR(ctx, ndr.Alignment(p.Cursor))
		}

		p.Switch(swVar, func() {
			var defaultCase *midl.UnionCase
			for _, cases := range p.Union().Body {
				if cases.IsDefault {
					defaultCase = cases
					continue
				}
				labels := []string{}
				for _, label := range cases.Labels {
					labels = append(labels, p.B(switchType, label))
				}
				p.P("case", strings.Join(labels, ",\n"), ":")
				if len(cases.Arms) == 0 {
					continue
				}

				armName := p.UnionArmName(ctx, cases)

				if p.IsArmPointerToPrimitiveType(ctx, cases) {
					// special case, take care of the nil value for the union arm containing
					// primitive type.
					p.GenUnionArmPrimitiveTypeMarshalNDR(ctx, cases, armName)
				} else if len(cases.Arms) > 0 {
					p.P("_o, _ := o.Value.(*" + armName + ")")
					p.IfElse("_o != nil", func() {
						p.CheckErr(p.B("_o.MarshalNDR", "ctx", "w"))
					}, func() {
						p.CheckErr(p.B("("+p.Amp(armName+"{}")+")"+".MarshalNDR", "ctx", "w"))
					})
				} else {
					p.P("//", "no-op")
				}
			}

			p.P("default", ":")
			if defaultCase == nil {
				p.P("return", `fmt.Errorf("unsupported switch case value %v", `+swVar+`)`)
			} else if len(defaultCase.Arms) > 0 {
				armName := p.UnionArmName(ctx, defaultCase)
				if p.IsArmPointerToPrimitiveType(ctx, defaultCase) {
					// special case, take care of the nil value for the union arm containing
					// primitive type.
					p.GenUnionArmPrimitiveTypeMarshalNDR(ctx, defaultCase, armName)
				} else if len(defaultCase.Arms) > 0 {
					p.P("_o, _ := o.Value.(*" + armName + ")")
					p.IfElse("_o != nil", func() {
						p.CheckErr(p.B("_o.MarshalNDR", "ctx", "w"))
					}, func() {
						if p.IsArmPointerToPrimitiveType(ctx, defaultCase) {
							p.GenZeroPointerFieldMarshalNDR(ctx, nil, nil)
						} else {
							p.CheckErr(p.B("("+p.Amp(armName+"{}")+")"+".MarshalNDR", "ctx", "w"))
						}
					})
				} else {
					p.P("//", "no-op")
				}
			}
		})
		p.P("return nil")
	})

}

func (p *TypeGenerator) GenUnionArmPrimitiveTypeMarshalNDR(ctx *emit.Env, cases *midl.UnionCase, armName string) {
	// a format(little_endian) arm: the referent id too.
	p.GenFieldLittleEndian(ctx, cases.Arms[0], func() { p.GenUnionArmPrimitiveTypePointerMarshalNDR(ctx, cases, armName) })
}

// GenUnionArmPrimitiveTypePointerMarshalNDR writes the pointer of a pointer-to-primitive arm.
func (p *TypeGenerator) GenUnionArmPrimitiveTypePointerMarshalNDR(ctx *emit.Env, cases *midl.UnionCase, armName string) {
	p.P("_o, _ := o.Value.(*" + armName + ")")
	p.IfElse("_o != nil", func() {
		p.Composite("_ptr_o := ndr.MarshalNDRFunc ( func(ctx context.Context, w ndr.Writer) error", func() {
			p.GenLittleEndianScope(ctx)
			p.CheckErr(p.B("_o.MarshalNDR", "ctx", "w"))
			p.P("return nil")
		}, ")")
		p.CheckErr(p.B("w.WritePointer", p.Amp("_o"), "_ptr_o"))
	}, func() {
		p.GenZeroPointerFieldMarshalNDR(ctx, nil, nil)
	})
}

func (p *TypeGenerator) IsArmPointerToPrimitiveType(ctx *emit.Env, cases *midl.UnionCase) bool {

	if len(cases.Arms) != 1 {
		return false
	}

	scopes := desc.Of(cases.Arms[0])
	return scopes.Is(midl.TypePointer) && scopes.Next().Type().IsPrimitiveType()
}

func (p *TypeGenerator) UnionArmName(ctx *emit.Env, cases *midl.UnionCase) string {

	caseName := p.GoTypeName

	if parts := strings.Split(caseName, "_"); len(parts) == 2 && strings.Contains(parts[0], parts[1]) {
		caseName = parts[0]
	} else if len(parts) == 2 && strings.Contains(parts[1], strings.ReplaceAll(parts[0], "Enum", "")) {
		caseName = parts[1]
	} else if len(parts) == 2 && strings.Contains(parts[1], strings.ReplaceAll(parts[0], "Record", "")) {
		caseName = parts[1]
	} else if len(parts) == 2 && parts[1] == "Value" {
		caseName = parts[0]
	}

	if len(cases.Arms) > 0 {
		// use arm name as a union arm type name.
		n := emit.GoMemberName(ctx, cases.Arms[0].Name)

		if strings.Contains(n, caseName) || strings.Contains(caseName, n) {
			n = strings.ReplaceAll(n, caseName, "")
		}

		if n == "_" {
			n = emit.GoNameNoReserved(ctx, cases.Arms[0].Name)
		}

		if n != "" {
			return caseName + "_" + n
		}
	}

	if cases.IsDefault {
		// there must be at most one default case for a union.
		return caseName + "_Default" + strings.Split(p.GoTypeName, "_")[0]
	}

	// try find suitable name by enumeration label.
	if switchType := p.Layer().SwitchType; switchType != nil {
		if switchType = switchType.Base(); switchType.Is(midl.TypeEnum) {
			for _, e := range switchType.Enum.Elems {
				for _, label := range cases.Labels {
					val, ok := label.(midl.Expr).Int64()
					if !ok {
						continue
					}
					if e.ID == int(val) {
						return caseName + "_" + emit.GoName(ctx, e.Value)
					}
				}
			}
		}
	}

	if len(cases.Labels) > 0 {
		return caseName + "_" + fmt.Sprintf("%v", cases.Labels[0])
	}

	// A union arm that consists solely of a terminating semicolon
	// is legal and specifies a null arm. (no name, no labels).
	return caseName + "_" + fmt.Sprintf("%d", cases.Position)
}

func (p *TypeGenerator) GenUnionArmInterface(ctx *emit.Env, cases *midl.UnionCase) {
	p.P()
	p.P("func", "(*"+p.UnionArmName(ctx, cases)+")", "is_"+p.GoTypeName, "()", "{}")
}

func (p *TypeGenerator) GenUnionArm(ctx *emit.Env, cases *midl.UnionCase) {

	if cases.IsDefault && len(cases.Arms) == 0 {
		return
	}

	caseName := p.UnionArmName(ctx, cases)

	p.P()
	if cases.IsDefault {
		p.P("//", caseName, "structure", "represents", emit.RPCName(p.Alias()), "RPC", "default", "union arm.")
	} else {
		p.P("//", caseName, "structure", "represents", emit.RPCName(p.Alias()), "RPC", "union arm.")
		p.P("//")
		p.P("//", "It has following labels:", cases.String())
	}

	p.Structure(caseName, func() {
		for _, field := range p.ArmFields(ctx, cases) {
			p.GenStructField(ctx, field)
		}
	})

	p.GenUnionArmInterface(ctx, cases)
	p.GenUnionArmMarshalNDR(ctx, cases, caseName)
	p.GenUnionArmUnmarshalNDR(ctx, cases, caseName)

	// skip embedded struct, because it will be generated as an arm.
	if !p.IsEmbeddedArmStruct(ctx, cases) {
		p.GenSubTypes(ctx, cases.Arms)
	}
}

func (p *TypeGenerator) ArmFields(ctx *emit.Env, cases *midl.UnionCase) []*midl.Field {

	if p.IsEmbeddedArmStruct(ctx, cases) {
		return cases.Arms[0].Type.Struct.Fields
	}

	return cases.Arms
}

func (p *TypeGenerator) IsEmbeddedArmStruct(ctx *emit.Env, cases *midl.UnionCase) bool {
	return len(cases.Arms) > 0 && (cases.Arms[0].Type.Is(midl.TypeStruct) || cases.Arms[0].Type.Is(midl.TypeUnion)) && cases.Arms[0].Type.Name == "" && cases.Arms[0].Type.Tag == ""
}

func (p *TypeGenerator) GenUnionArmMarshalNDR(ctx *emit.Env, arm *midl.UnionCase, caseName string) {

	p.P()
	p.Method("o *"+caseName, "MarshalNDR(ctx context.Context, w ndr.Writer) error", func() {

		if len(arm.Arms) > 0 {
			p.GenFieldLittleEndianScope(ctx, arm.Arms[0])
		}

		if p.IsEmbeddedArmStruct(ctx, arm) {
			p.GenDoAlignmentMarshalNDR(ctx, ndr.Alignment(desc.Of(arm.Arms[0])))
		}

		for _, field := range p.ArmFields(ctx, arm) {
			scopes := desc.Of(field)
			if p.IsArmPointerToPrimitiveType(ctx, arm) {
				scopes = scopes.Next()
			}
			p.GenFieldMarshalNDR(ctx, field, scopes)
		}

		p.P("return nil")
	})
}

func (p *TypeGenerator) GenCUnion(ctx *emit.Env) {

	p.Structure(p.GoTypeName, func() {
		for _, cases := range p.Union().Body {
			for _, field := range cases.Arms {
				p.GenStructField(ctx, field)
			}
		}
	})

	for _, cases := range p.Union().Body {
		p.GenSubTypes(ctx, cases.Arms)
	}
}
