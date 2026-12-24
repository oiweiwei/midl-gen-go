package ndr

import (
	"github.com/oiweiwei/midl-gen-go/codegen/golang/emit"
	"github.com/oiweiwei/midl-gen-go/codegen/goprint"
	"github.com/oiweiwei/midl-gen-go/desc"
	"github.com/oiweiwei/midl-gen-go/desc/ndr"
	"github.com/oiweiwei/midl-gen-go/midl"
)

func (p *TypeGenerator) GenZeroUnionFieldMarshalNDR(ctx *emit.Env, field *midl.Field, scopes *desc.Cursor, index ...interface{}) {

	name := p.VarName(ctx)
	if name == "" {
		name = p.O(p.IVar(p.GoFieldName(ctx, field), index...))
	}

	typeName := p.GoScopeTypeName(ctx, p.Layer(), field, scopes, true)

	if scopes.Union().IsEncapsulated() {
		p.CheckErr(p.B("("+p.Amp(typeName)+"{}).MarshalNDR", "ctx", "w"))
	} else {
		switchVar := "_sw" + p.ToVar(name)
		p.CheckErr(p.B("("+p.Amp(typeName)+"{}).MarshalUnionNDR", "ctx", "w", switchVar))
	}
}

func (p *TypeGenerator) GenZeroStructFieldMarshalNDR(ctx *emit.Env, field *midl.Field, scopes *desc.Cursor, index ...interface{}) {

	typeName := p.GoScopeTypeName(ctx, p.Layer(), field, scopes, true)

	p.CheckErr(p.B("("+p.Amp(typeName)+"{}).MarshalNDR", "ctx", "w"))
}

func (p *TypeGenerator) GenZeroPointerFieldMarshalNDR(ctx *emit.Env, field *midl.Field, scopes *desc.Cursor, index ...interface{}) {
	p.CheckErr(p.B("w.WritePointer", "nil"))
}

func (p *TypeGenerator) GenZeroEnumFieldMarshalNDR(ctx *emit.Env, field *midl.Field, scopes *desc.Cursor, index ...interface{}) {

	// WriteEnum on both targets: Windows NDR64 writes every enum element, the zero fill of
	// an array included, as 4 octets (EXP-MIDL-007); WriteData(uint16) wrote 2.
	p.GenWriteTyped("WriteEnum", p.B(scopes.Layer().EnumType(), "0"), scopes.Layer().EnumType().String(), "", "0")
}

func (p *TypeGenerator) GenZeroArrayFieldMarhalNDR(ctx *emit.Env, field *midl.Field, scopes *desc.Cursor, index ...interface{}) {

	name := p.VarName(ctx)
	if name == "" {
		name = p.O(p.IVar(p.GoFieldName(ctx, field), index...))
	}

	ctx = ctx.WithVarName(emit.ZeroLen)

	idx := p.Var("i", len(index)+1)

	if p.IsFixedLayout(scopes) {
		p.For(goprint.Tokens(idx, ":=", p.Len(name), ";", p.B("uint64", idx), "<", scopes.Array().Size(), ";", idx, "++"), func() {
			p.GenZeroFieldMarshalNDR(ctx, field, scopes.Next(), append(index, idx)...)
		})
	} else if ndr.IsConformant(scopes) || scopes.Array().IsFixed() && !scopes.Dim().LengthIs.IsEmpty() {
		p.For(goprint.Tokens(idx, ":=", p.Len(name), ";", p.B("uint64", idx), "<", p.IVar("sizeInfo", scopes.Dim().Dimension), ";", idx, "++"), func() {
			p.GenZeroFieldMarshalNDR(ctx, field, scopes.Next(), append(index, idx)...)
		})
	}
}

func (p *TypeGenerator) GenZeroFieldMarshalNDR(ctx *emit.Env, field *midl.Field, scopes *desc.Cursor, index ...interface{}) {

	if scopes == nil {
		return
	}

	switch {

	case scopes.Type().IsPrimitiveType():
		if typeName := emit.GoPrimitiveTypeName(scopes.Kind()); scopes.IsBool() && midl.PrimitiveTypeSize(scopes.Kind()) > 1 {
			p.GenWriteTyped("WriteData", p.B(typeName, "0"), typeName, "", "0")
		} else if typeName := PrimitiveWireTypeName(field, scopes); typeName != "" {
			p.GenWriteTyped("WriteData", p.B(typeName, "0"), typeName, "", "0")
		} else if zero := p.GoTypeZeroValue(ctx, p.Layer(), field, scopes); zero == "false" {
			p.GenWriteTyped("WriteData", zero, "bool", "", zero)
		} else {
			p.GenWriteTyped("WriteData", zero, emit.GoPrimitiveTypeName(scopes.Kind()), "", "0")
		}
	case scopes.Is(midl.TypeEnum):
		p.GenZeroEnumFieldMarshalNDR(ctx, field, scopes, index...)
	case scopes.Is(midl.TypeUnion):
		p.GenZeroUnionFieldMarshalNDR(ctx, field, scopes, index...)
	case scopes.Is(midl.TypeStruct), scopes.Is(midl.TypeInterface):
		p.GenZeroStructFieldMarshalNDR(ctx, field, scopes, index...)
	case scopes.Is(midl.TypePointer):
		p.GenZeroPointerFieldMarshalNDR(ctx, field, scopes, index...)
	case scopes.Is(midl.TypeArray):
		if p.GoFieldName(ctx, field) == "_" {
			// reserved field size information.
			if !p.GenMarshalSizeInfo(ctx, field, scopes, index...) {
				break
			}
		}
		p.GenZeroArrayFieldMarhalNDR(ctx, field, scopes, index...)
	}
}

// GoTypeZeroValue function returns the zero value for the given type. (nil, "", intX(0), uintX(0), false).
func (p *Emitter) GoTypeZeroValue(ctx *emit.Env, attr *midl.TypeAttr, field *midl.Field, scopes *desc.Cursor) string {

	for scopes != nil {
		switch scopes.Kind() {
		case midl.TypeArray, midl.TypeUnion, midl.TypeCUnion, midl.TypeStruct, midl.TypeInterface, midl.TypeVoid:
			// catch constructed types.
			if scopes.Dim().IsString && !field.Attrs.Format.MultiSize {
				return `""`
			}
			return "nil"
		case midl.TypePointer:
			scopes = scopes.Next()
			continue
		case midl.TypePipe:
			return "nil"
		}

		break
	}

	// primitive type.

	n := p.GoScopeTypeName(ctx, attr, field, scopes)
	if n == "bool" {
		return "false"
	}

	return n + "(0)"
}
