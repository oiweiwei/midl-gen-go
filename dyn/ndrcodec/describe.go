package ndrcodec

import (
	ndrreflect "github.com/oiweiwei/go-msrpc/ndr/reflect"
	"github.com/oiweiwei/midl-gen-go/desc"
	layout "github.com/oiweiwei/midl-gen-go/desc/ndr"
	"github.com/oiweiwei/midl-gen-go/midl"
)

// Describe function returns the runtime descriptor (ndrreflect.TypeDesc) of a struct type: what the
// runtime needs to write and read its values as ndr.Struct. The descriptor of a type is built
// once, and the descriptors of types that refer to each other refer to each other.
//
// What the runtime cannot yet express is an UnsupportedError that says what and where.
func (b *Builder) Describe(t *desc.Type) (*ndrreflect.TypeDesc, error) {
	return b.describeType(t, t.Name)
}

func (b *Builder) describeType(t *desc.Type, at string) (*ndrreflect.TypeDesc, error) {

	if t.Kind != desc.KindStruct {
		return nil, &UnsupportedError{What: t.Kind.String(), Where: at}
	}

	b.mu.Lock()
	d, ok := b.descs[t]
	if ok {
		b.mu.Unlock()
		return d, nil
	}
	d = &ndrreflect.TypeDesc{Kind: ndrreflect.KindStruct, Name: t.Name}
	b.descs[t] = d
	b.mu.Unlock()

	fail := func(err error) (*ndrreflect.TypeDesc, error) {
		b.mu.Lock()
		delete(b.descs, t)
		b.mu.Unlock()
		return nil, err
	}

	cur := desc.OfType(t.Midl)

	if layout.IsConformant(cur) || layout.IsVarying(cur) {
		return fail(&UnsupportedError{What: "a conformant or varying struct", Where: at})
	}

	d.Align = layout.Alignment(cur)
	d.Pad = int(cur.Layer().Pad)

	last := t.Midl.Struct.LastFieldIndex()

	for i, f := range t.Fields {
		fd := ndrreflect.FieldDesc{Name: f.Name}
		if f.Midl.Attrs != nil && f.Midl.Attrs.Ignore {
			fd.Ignore = true
			d.Fields = append(d.Fields, fd)
			continue
		}
		typ, err := b.describeNode(f.Cursor(), f.Site(), where(f))
		if err != nil {
			return fail(err)
		}
		fd.Type = typ
		d.Fields = append(d.Fields, fd)

		// the trailing gap follows the last member if its alignment is not the struct's.
		if i == last && layout.PlainAlignment(f.Cursor()) != layout.PlainAlignment(cur) && d.Align > 1 {
			d.Gap = d.Align
		}
	}

	return d, nil
}

func (b *Builder) describeNode(c *desc.Cursor, site desc.Site, at string) (*ndrreflect.TypeDesc, error) {

	switch {

	case c.Is(midl.TypePointer):
		kind := site.EffectivePointer(c)
		if kind != midl.PointerTypeUnique {
			return nil, &UnsupportedError{What: "[" + kind.String() + "] pointer", Where: at}
		}
		elem, err := b.describeNode(c.Next(), site, at)
		if err != nil {
			return nil, err
		}
		return &ndrreflect.TypeDesc{Kind: ndrreflect.KindPointer, Elem: elem}, nil

	case c.Is(midl.TypeArray):
		arr, dim := c.Array(), c.Dim()
		if !arr.IsFixed() || dim.IsString {
			return nil, &UnsupportedError{What: "a conformant, varying or string array", Where: at}
		}
		elem, err := b.describeNode(c.Next(), site, at)
		if err != nil {
			return nil, err
		}
		return &ndrreflect.TypeDesc{Kind: ndrreflect.KindArray, Len: int(arr.Size()), Elem: elem}, nil

	case c.Is(midl.TypeStruct):
		t := b.reg.TypeOf(c.Type())
		if t == nil {
			return nil, &UnsupportedError{What: "a struct that is not in the registry", Where: at}
		}
		return b.describeType(t, at)
	}

	if k, ok := primitiveKind(c.Kind()); ok {
		return &ndrreflect.TypeDesc{Kind: k}, nil
	}

	return nil, &UnsupportedError{What: c.Kind().String(), Where: at}
}

func primitiveKind(k midl.Kind) (ndrreflect.Kind, bool) {
	switch k {
	case midl.TypeInt8:
		return ndrreflect.KindInt8, true
	case midl.TypeUint8, midl.TypeChar, midl.TypeUChar:
		return ndrreflect.KindUint8, true
	case midl.TypeInt16:
		return ndrreflect.KindInt16, true
	case midl.TypeUint16, midl.TypeWChar:
		return ndrreflect.KindUint16, true
	case midl.TypeInt32:
		return ndrreflect.KindInt32, true
	case midl.TypeUint32, midl.TypeError:
		return ndrreflect.KindUint32, true
	case midl.TypeInt64:
		return ndrreflect.KindInt64, true
	case midl.TypeUint64:
		return ndrreflect.KindUint64, true
	case midl.TypeFloat32:
		return ndrreflect.KindFloat32, true
	case midl.TypeFloat64:
		return ndrreflect.KindFloat64, true
	case midl.TypeBoolean:
		return ndrreflect.KindBool, true
	}
	return 0, false
}
