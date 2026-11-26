package ndrcodec

import (
	"fmt"
	ndrreflect "github.com/oiweiwei/go-msrpc/ndr/reflect"
	"github.com/oiweiwei/midl-gen-go/desc"
	layout "github.com/oiweiwei/midl-gen-go/desc/ndr"
	"github.com/oiweiwei/midl-gen-go/midl"
	"github.com/oiweiwei/midl-gen-go/midl/expr"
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

	names := map[string]bool{}
	for _, f := range t.Fields {
		names[f.Name] = true
	}

	d.Align = layout.Alignment(cur)
	d.Pad = int(cur.Layer().Pad)

	last := t.Midl.Struct.LastFieldIndex()
	if layout.IsConformant(cur) || layout.IsVarying(cur) {
		// the member that ends a conformant struct is not followed by the gap, it is
		// the one before it that is.
		last--
	}

	for i, f := range t.Fields {
		fd := ndrreflect.FieldDesc{Name: f.Name}
		if f.Midl.Attrs != nil && f.Midl.Attrs.Ignore {
			fd.Ignore = true
			d.Fields = append(d.Fields, fd)
			continue
		}
		typ, err := b.describeNode(f.Cursor(), f.Site(), where(f), names)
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

// describeNode describes the type at the cursor; names are the members of the struct it
// belongs to, which the sizes of arrays refer to.
func (b *Builder) describeNode(c *desc.Cursor, site desc.Site, at string, names map[string]bool) (*ndrreflect.TypeDesc, error) {

	switch {

	case c.Is(midl.TypePointer):
		kind := site.EffectivePointer(c)
		if kind != midl.PointerTypeUnique {
			return nil, &UnsupportedError{What: "[" + kind.String() + "] pointer", Where: at}
		}
		elem, err := b.describeNode(c.Next(), site, at, names)
		if err != nil {
			return nil, err
		}
		return &ndrreflect.TypeDesc{Kind: ndrreflect.KindPointer, Elem: elem}, nil

	case c.Is(midl.TypeArray):
		arr, dim := c.Array(), c.Dim()

		switch {

		case arr.IsFixed() && !dim.IsString:
			elem, err := b.describeNode(c.Next(), site, at, names)
			if err != nil {
				return nil, err
			}
			return &ndrreflect.TypeDesc{Kind: ndrreflect.KindArray, Len: int(arr.Size()), Elem: elem}, nil

		case dim.IsString && !arr.IsFixed() && dim.Size().Empty() && dim.LengthIs.IsEmpty() && layout.IsTopLevelArray(c):
			// a [string] reached through a pointer: the runtime writes the size words and the characters.
			switch c.Next().Kind() {
			case midl.TypeWChar, midl.TypeUint16, midl.TypeInt16:
				return &ndrreflect.TypeDesc{Kind: ndrreflect.KindString, CharSize: 2, Terminated: dim.IsNullTerminated}, nil
			case midl.TypeChar, midl.TypeUChar, midl.TypeUint8:
				return &ndrreflect.TypeDesc{Kind: ndrreflect.KindString, CharSize: 1, Terminated: dim.IsNullTerminated}, nil
			}
			return nil, &UnsupportedError{What: "a string of " + c.Next().Kind().String(), Where: at}

		case isConformantVaryingArray(c):
			if dim.NoSizeLimit || dim.Dimension != 0 || c.Next().Is(midl.TypeArray) {
				return nil, &UnsupportedError{What: "a multi-dimensional conformant array", Where: at}
			}
			size, length := dim.Size().Is(), dim.LengthIs
			for _, id := range append(size.Idents(), length.Idents()...) {
				if !names[id] {
					return nil, &UnsupportedError{What: "a size that refers to " + id + ", which is not a member", Where: at}
				}
			}
			elem, err := b.describeNode(c.Next(), site, at, names)
			if err != nil {
				return nil, err
			}
			return &ndrreflect.TypeDesc{Kind: ndrreflect.KindArray, Elem: elem, Size: boundOf(size), Length: boundOf(length)}, nil

		case isConformantArray(c):
			if dim.NoSizeLimit || dim.Dimension != 0 || c.Next().Is(midl.TypeArray) {
				return nil, &UnsupportedError{What: "a multi-dimensional conformant array", Where: at}
			}
			size := dim.Size().Is()
			for _, id := range size.Idents() {
				if !names[id] {
					return nil, &UnsupportedError{What: "a size that refers to " + id + ", which is not a member", Where: at}
				}
			}
			elem, err := b.describeNode(c.Next(), site, at, names)
			if err != nil {
				return nil, err
			}
			return &ndrreflect.TypeDesc{Kind: ndrreflect.KindArray, Elem: elem, Size: boundOf(size)}, nil
		}

		return nil, &UnsupportedError{What: "a varying array that is not conformant, or a fixed string (the generator is inconsistent for them)", Where: at}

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

// isConformantVaryingArray reports whether the array at the cursor has a size (size_is) and a
// length (length_is) known at run time only.
func isConformantVaryingArray(c *desc.Cursor) bool {
	d := c.Dim()
	return !c.Array().IsFixed() && !d.IsString && !d.Size().Empty() && !d.LengthIs.IsEmpty() && d.FirstIs.IsEmpty() && d.LastIs.IsEmpty()
}

// boundOf returns the size of a conformant array: the member it is, or the expression
// over the members.
func boundOf(x expr.Expr) *ndrreflect.Bound {
	if ids := x.Idents(); len(ids) == 1 && x.String() == ids[0] {
		return &ndrreflect.Bound{Field: ids[0]}
	}
	return &ndrreflect.Bound{Func: func(s *ndrreflect.Struct) (uint64, error) {
		r, err := x.Eval(structEnv{s})
		if err != nil {
			return 0, fmt.Errorf("size %s: %w", x, err)
		}
		if v, ok := r.Int64(); ok {
			return uint64(v), nil
		}
		if v, ok := r.Uint64(); ok {
			return v, nil
		}
		return 0, fmt.Errorf("size %s is not an integer", x)
	}}
}

// structEnv gives the members of a dynamic struct to an expression.
type structEnv struct{ s *ndrreflect.Struct }

// LookupExpr implements expr.Env.
func (e structEnv) LookupExpr(name string) (expr.Expr, bool) {
	v, ok := e.s.Field(name)
	if !ok {
		return expr.Expr{}, false
	}
	return toExpr(v)
}
