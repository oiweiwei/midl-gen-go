package ndr

import (
	"strings"

	"github.com/oiweiwei/midl-gen-go/codegen/golang/emit"
	"github.com/oiweiwei/midl-gen-go/codegen/goprint"
	"github.com/oiweiwei/midl-gen-go/desc"
	"github.com/oiweiwei/midl-gen-go/desc/ndr"
	"github.com/oiweiwei/midl-gen-go/midl"
)

func (p *TypeGenerator) GenUnionUnmarshalNDR(ctx *emit.Env) {

	p.P()

	switchType := p.SwitchType(ctx, p.Cursor)

	sw := p.Union().Switch

	header := goprint.Tokens("func", "(o *"+p.GoTypeName+")", "UnmarshalNDR(ctx context.Context, w ndr.Reader)", "error")
	if sw == nil {
		header = goprint.Tokens("func", "(o *"+p.GoTypeName+")", "UnmarshalUnionNDR(ctx context.Context, w ndr.Reader, sw "+switchType+")", "error")
	}

	p.Block(header, func() {

		p.GenLittleEndianScope(ctx)

		swVar := "sw"
		if sw != nil {
			swVar = p.O(emit.GoMemberName(ctx, sw.Name))
		}

		p.GenDoUnionAlignemntUnmarshalNDR(ctx, ndr.Alignment(p.Cursor))

		if sw != nil {
			if p.IsEnumSwitch(ctx, p.Cursor) {
				p.GenReadTyped("ReadEnum", p.B(p.BPtr(switchType), p.Amp(swVar)), switchType, "switch", p.Amp(swVar))
			} else {
				p.GenReadTyped("ReadData", p.B(p.BPtr(switchType), p.Amp(swVar)), switchType, "switch", p.Amp(swVar))
			}
		} else {
			if p.IsEnumSwitch(ctx, p.Cursor) {
				p.CheckErr(p.B("w.ReadSwitch", p.B("ndr.Enum", p.B(p.BPtr(switchType), p.Amp(swVar)))))
			} else {
				p.CheckErr(p.B("w.ReadSwitch", p.B(p.BPtr(switchType), p.Amp(swVar))))
			}
		}

		if emit.MSUnion(ctx) && sw == nil {
			p.P("//", "ms_union")
			p.GenDoAlignmentUnmarshalNDR(ctx, ndr.Alignment(p.Cursor))
		} else {
			p.GenDoUnionAlignemntUnmarshalNDR(ctx, ndr.Alignment(p.Cursor))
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
				armName := p.UnionArmName(ctx, cases)
				if p.IsArmPointerToPrimitiveType(ctx, cases) {
					p.GenUnionArmPrimitiveTypeUnmarshalNDR(ctx, cases, armName)
				} else {
					p.P("o.Value", "=", p.Amp(armName)+"{}")
					if len(cases.Arms) > 0 {
						p.CheckErr(p.B("o.Value.UnmarshalNDR", "ctx", "w"))
					}
				}
			}

			p.P("default", ":")
			if defaultCase == nil {
				p.P("return", `fmt.Errorf("unsupported switch case value %v", `+swVar+`)`)
			} else if len(defaultCase.Arms) > 0 {
				armName := p.UnionArmName(ctx, defaultCase)
				if p.IsArmPointerToPrimitiveType(ctx, defaultCase) {
					p.GenUnionArmPrimitiveTypeUnmarshalNDR(ctx, defaultCase, armName)
				} else {
					p.P("o.Value", "=", p.Amp(armName)+"{}")
					if len(defaultCase.Arms) > 0 {
						p.CheckErr(p.B("o.Value.UnmarshalNDR", "ctx", "w"))
					}
				}
			}
		})
		p.P("return", "nil")
	})

}

func (p *TypeGenerator) GenUnionArmPrimitiveTypeUnmarshalNDR(ctx *emit.Env, cases *midl.UnionCase, armName string) {
	// a format(little_endian) arm: the referent id too.
	p.GenFieldLittleEndian(ctx, cases.Arms[0], func() { p.GenUnionArmPrimitiveTypePointerUnmarshalNDR(ctx, cases, armName) })
}

// GenUnionArmPrimitiveTypePointerUnmarshalNDR reads the pointer of a pointer-to-primitive arm.
func (p *TypeGenerator) GenUnionArmPrimitiveTypePointerUnmarshalNDR(ctx *emit.Env, cases *midl.UnionCase, armName string) {
	// Null pointers skip the deferred callback, including when reusing a union.
	p.P("o.Value", "=", "nil")
	// render deferred unmarshalling function.
	p.Composite("_ptr_o := ndr.UnmarshalNDRFunc ( func(ctx context.Context, w ndr.Reader) error", func() {
		p.GenLittleEndianScope(ctx)
		p.P("o.Value", "=", p.Amp(armName)+"{}")
		p.CheckErr(p.B("o.Value.UnmarshalNDR", "ctx", "w"))
		p.P("return nil")
	}, ")")
	p.Block("_s_o := func(ptr any)", func() {
		p.Switch("ptr := ptr.(type)", func() {
			p.P("case", "**"+armName, ":")
			p.IfElse("ptr == nil", func() {
				p.P("o.Value", "=", "nil")
			}, func() {
				p.P("o.Value", "=", "*ptr")
			})
			p.P("default", ":")
			p.P(p.B("w.SetErr", `fmt.Errorf("invalid pointer type %T for field o.Value", ptr)`))
		})
	})
	p.CheckErr(p.GenReadPointer(ctx, desc.Of(cases.Arms[0]), p.Amp("o.Value"), "_s_o", "", "_ptr_o"))
}

func (p *TypeGenerator) GenUnionArmUnmarshalNDR(ctx *emit.Env, arm *midl.UnionCase, caseName string) {

	p.Method("o *"+caseName, "UnmarshalNDR(ctx context.Context, w ndr.Reader) error", func() {

		if len(arm.Arms) > 0 {
			p.GenFieldLittleEndianScope(ctx, arm.Arms[0])
		}

		if p.IsEmbeddedArmStruct(ctx, arm) {
			p.GenDoAlignmentUnmarshalNDR(ctx, ndr.Alignment(desc.Of(arm.Arms[0])))
		}

		for _, field := range p.ArmFields(ctx, arm) {
			scopes := desc.Of(field)
			if p.IsArmPointerToPrimitiveType(ctx, arm) {
				scopes = scopes.Next()
			}
			p.GenFieldUnmarshalNDR(ctx, field, scopes)
		}

		p.P("return nil")
	})
}
