package ndrdesc

import (
	"fmt"
	ndrreflect "github.com/oiweiwei/go-msrpc/ndr/reflect"
	"github.com/oiweiwei/midl-gen-go/desc"
	layout "github.com/oiweiwei/midl-gen-go/desc/ndr"
	"github.com/oiweiwei/midl-gen-go/midl"
	"github.com/oiweiwei/midl-gen-go/midl/expr"
	"math/big"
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

	var unions []int // members that are unions without a discriminant of their own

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
		if err := checkInlineVarying(f, where(f)); err != nil {
			return fail(err)
		}
		typ, err := b.describeNode(f.Cursor(), f.Site(), where(f), names)
		if err != nil {
			return fail(err)
		}
		if typ.Kind == ndrreflect.KindUnion && !typ.Encapsulated {
			// the discriminant of the union is another member, so this use of the union is its own.
			sw, ok := f.Midl.Attrs.SwitchIs.FirstIdent()
			if !ok || !names[sw] {
				return fail(&UnsupportedError{What: "a union without a switch_is that is a member", Where: where(f)})
			}
			c := *typ
			c.SwitchIs = sw
			typ = &c
			unions = append(unions, len(d.Fields))
		}
		fd.Type = typ
		d.Fields = append(d.Fields, fd)

		// the trailing gap follows the last member if its alignment is not the struct's.
		if i == last && layout.PlainAlignment(f.Cursor()) != layout.PlainAlignment(cur) && d.Align > 1 {
			d.Gap = d.Align
		}
	}

	// the discriminant of such a union is of the type of the member it is in.
	for _, i := range unions {
		u := d.Fields[i].Type
		if j := d.FieldIndex(u.SwitchIs); j >= 0 && d.Fields[j].Type != nil {
			u.Switch = d.Fields[j].Type
		}
	}

	return d, nil
}

// checkInlineVarying rejects a fixed array with first_is or last_is: neither the generator nor the
// engine does them (length_is is a varying array, and is done).
func checkInlineVarying(f *desc.Field, at string) error {
	a := f.Midl.Attrs
	if a == nil || (len(a.FirstIs) == 0 && len(a.LastIs) == 0) {
		return nil
	}
	if c := f.Cursor(); c.Is(midl.TypeArray) && c.Array().IsFixed() {
		return &UnsupportedError{What: "a fixed array with first_is or last_is", Where: at}
	}
	return nil
}

// describeUnion describes a union type: the cases and, for an encapsulated union, the discriminant.
func (b *Builder) describeUnion(t *desc.Type, c *desc.Cursor, at string) (*ndrreflect.TypeDesc, error) {

	b.mu.Lock()
	d, ok := b.descs[t]
	if ok {
		b.mu.Unlock()
		return d, nil
	}
	d = &ndrreflect.TypeDesc{Kind: ndrreflect.KindUnion, Name: t.Name}
	b.descs[t] = d
	b.mu.Unlock()

	fail := func(err error) (*ndrreflect.TypeDesc, error) {
		b.mu.Lock()
		delete(b.descs, t)
		b.mu.Unlock()
		return nil, err
	}

	d.Align = layout.Alignment(c)

	if t.Switch != nil {
		d.Encapsulated = true
		k, ok := primitiveKind(desc.OfType(t.Switch.Type).Kind())
		if !ok {
			return fail(&UnsupportedError{What: "a discriminant of this type", Where: at})
		}
		d.Switch = &ndrreflect.TypeDesc{Kind: k}
	}

	for _, uc := range t.Cases {
		cd := ndrreflect.CaseDesc{Default: uc.Default}
		for _, l := range uc.Labels {
			n, ok := l.Int64()
			if !ok {
				return fail(&UnsupportedError{What: "a label of the union that is not an integer: " + l.String(), Where: at})
			}
			cd.Labels = append(cd.Labels, n)
		}
		if len(uc.Arms) > 1 {
			return fail(&UnsupportedError{What: "a union arm of several members", Where: at})
		}
		if len(uc.Arms) == 1 {
			arm := uc.Arms[0]
			cd.Name = arm.Name
			typ, err := b.describeNode(arm.Cursor(), arm.Site(), at+"."+arm.Name, nil)
			if err != nil {
				return fail(err)
			}
			cd.Type = typ
		}
		d.Cases = append(d.Cases, cd)
	}

	return d, nil
}

// describeNode describes the type at the cursor; names are the members of the struct it
// belongs to, which the sizes of arrays refer to.
func (b *Builder) describeNode(c *desc.Cursor, site desc.Site, at string, names map[string]bool) (*ndrreflect.TypeDesc, error) {

	switch {

	case c.Is(midl.TypePointer):
		var pk ndrreflect.PointerKind
		switch kind := site.EffectivePointer(c); kind {
		case midl.PointerTypeUnique:
			pk = ndrreflect.PointerUnique
		case midl.PointerTypeRef:
			pk = ndrreflect.PointerRef
		case midl.PointerTypePtr:
			pk = ndrreflect.PointerFull
		default:
			return nil, &UnsupportedError{What: "[" + kind.String() + "] pointer", Where: at}
		}
		elem, err := b.describeNode(c.Next(), site, at, names)
		if err != nil {
			return nil, err
		}
		return &ndrreflect.TypeDesc{Kind: ndrreflect.KindPointer, Pointer: pk, Elem: elem}, nil

	case c.Is(midl.TypeEnum):
		// an enumeration is 32 bits for v1_enum and 16 bits otherwise.
		k := ndrreflect.KindUint16
		if layout.PlainAlignment(c) == 4 {
			k = ndrreflect.KindUint32
		}
		return &ndrreflect.TypeDesc{Kind: k, Enum: true}, nil

	case c.Is(midl.TypeUnion):
		t := b.reg.TypeOf(c.Type())
		if t == nil {
			return nil, &UnsupportedError{What: "a union that is not in the registry", Where: at}
		}
		return b.describeUnion(t, c, at)

	case c.Is(midl.TypeArray):
		arr, dim := c.Array(), c.Dim()

		switch {

		case arr.IsFixed() && !dim.IsString && !dim.LengthIs.IsEmpty():
			// a fixed array with length_is is a varying array.
			for _, id := range dim.LengthIs.Idents() {
				if !names[id] {
					return nil, &UnsupportedError{What: "a length that refers to " + id + ", which is not a member", Where: at}
				}
			}
			elem, err := b.describeNode(c.Next(), site, at, names)
			if err != nil {
				return nil, err
			}
			return &ndrreflect.TypeDesc{Kind: ndrreflect.KindArray, Len: int(arr.Size()), Elem: elem, Length: boundOf(dim.LengthIs)}, nil

		case arr.IsFixed() && dim.IsString:
			// a fixed array of characters that is a [string]: a varying string.
			if !dim.IsNullTerminated || !dim.LengthIs.IsEmpty() || !dim.Size().Empty() || arr.Size() < 1 {
				return nil, &UnsupportedError{What: "a fixed string of this form", Where: at}
			}
			switch c.Next().Kind() {
			case midl.TypeWChar, midl.TypeUint16, midl.TypeInt16:
				return &ndrreflect.TypeDesc{Kind: ndrreflect.KindString, CharSize: 2, Terminated: true, StrLen: int(arr.Size())}, nil
			case midl.TypeChar, midl.TypeUChar, midl.TypeUint8:
				return &ndrreflect.TypeDesc{Kind: ndrreflect.KindString, CharSize: 1, Terminated: true, StrLen: int(arr.Size())}, nil
			}
			return nil, &UnsupportedError{What: "a string of " + c.Next().Kind().String(), Where: at}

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

		return nil, &UnsupportedError{What: "an array of this form (varying, not conformant, with first_is or last_is, or a string)", Where: at}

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

// DescribeOperation function returns the runtime descriptor of an operation: the messages of
// the request and of the response. The parameters are written one after another, each followed
// by the referents of its pointers; the [ref] pointer that a parameter is, is not on the wire: only
// what it points to is.
func (b *Builder) DescribeOperation(op *desc.Operation) (*ndrreflect.OperationDesc, error) {

	d := &ndrreflect.OperationDesc{Name: fmt.Sprintf("/%s/v%d/%s", op.Interface.Name, op.Interface.Version.Major, op.Name), Num: op.Num}

	var err error
	if d.Request, err = b.describeMessage(op.Request()); err != nil {
		return nil, err
	}
	if d.Response, err = b.describeMessage(op.Response()); err != nil {
		return nil, err
	}
	return d, d.Validate()
}

func (b *Builder) describeMessage(m *desc.Message) (*ndrreflect.TypeDesc, error) {

	d := &ndrreflect.TypeDesc{Kind: ndrreflect.KindStruct, Name: m.Name, Params: true}

	names := map[string]bool{}
	for _, f := range m.Fields {
		names[f.Name] = true
	}

	var unions []int

	for _, f := range m.Fields {

		at := m.Name + "." + f.Name
		fd := ndrreflect.FieldDesc{Name: f.Name}

		c := f.Cursor()
		if c.Is(midl.TypePointer) && f.Site().EffectivePointer(c) == midl.PointerTypeRef {
			c = c.Next() // the pointer of a top-level [ref] parameter is not transmitted.
		}

		if err := checkInlineVarying(f, at); err != nil {
			return nil, err
		}
		typ, err := b.describeNode(c, f.Site(), at, names)
		if err != nil {
			return nil, err
		}
		if typ.Kind == ndrreflect.KindUnion && !typ.Encapsulated {
			sw, ok := f.Midl.Attrs.SwitchIs.FirstIdent()
			if !ok || !names[sw] {
				return nil, &UnsupportedError{What: "a union without a switch_is that is a member", Where: at}
			}
			cp := *typ
			cp.SwitchIs = sw
			typ = &cp
			unions = append(unions, len(d.Fields))
		}
		fd.Type = typ
		d.Fields = append(d.Fields, fd)
	}

	for _, i := range unions {
		u := d.Fields[i].Type
		if j := d.FieldIndex(u.SwitchIs); j >= 0 {
			u.Switch = d.Fields[j].Type
		}
	}
	return d, nil
}

func toExpr(v any) (expr.Expr, bool) {
	switch x := v.(type) {
	case nil:
		return expr.Int64(0), true
	case *any:
		if x == nil {
			return expr.Int64(0), true
		}
		return toExpr(*x)
	case int8:
		return expr.Int64(int64(x)), true
	case int16:
		return expr.Int64(int64(x)), true
	case int32:
		return expr.Int64(int64(x)), true
	case int64:
		return expr.Int64(x), true
	case uint8:
		return expr.Int64(int64(x)), true
	case uint16:
		return expr.Int64(int64(x)), true
	case uint32:
		return expr.Int64(int64(x)), true
	case uint64:
		return expr.Int(new(big.Int).SetUint64(x)), true
	}
	return expr.Expr{}, false
}
