package ndrcodec

import (
	"fmt"
	ndrreflect "github.com/oiweiwei/go-msrpc/ndr/reflect"
	"sync"

	"github.com/oiweiwei/midl-gen-go/desc"
	layout "github.com/oiweiwei/midl-gen-go/desc/ndr"
	"github.com/oiweiwei/midl-gen-go/midl"
	"github.com/oiweiwei/midl-gen-go/midl/expr"
)

// UnsupportedError reports an IDL construct the builder cannot marshal (yet).
type UnsupportedError struct {
	// What is the construct, e.g. "union" or "[ref] pointer".
	What string
	// Where says where it was met, e.g. "Entry.annotation".
	Where string
}

func (e *UnsupportedError) Error() string {
	return fmt.Sprintf("ndrcodec: %s is not supported (at %s)", e.What, e.Where)
}

// Builder composes the codecs of dynamic values from descriptors. It caches the codec
// of every struct, so recursive types (a list node that points to the next one) work,
// and is safe for concurrent use.
//
// The values the codecs read and write are: the primitive types of Go (int32, uint8,
// bool, ...) for IDL primitives (char is uint8, wchar_t is uint16), Struct for structs,
// []any for arrays, *any for pointers (nil is the null pointer).
type Builder struct {
	reg *desc.Registry

	mu      sync.Mutex
	structs map[*desc.Type]*structCodec
	descs   map[*desc.Type]*ndrreflect.TypeDesc
}

// NewBuilder returns a builder for the types of the registry.
func NewBuilder(reg *desc.Registry) *Builder {
	return &Builder{reg: reg, structs: map[*desc.Type]*structCodec{}, descs: map[*desc.Type]*ndrreflect.TypeDesc{}}
}

// Field returns the codec of the values of the field, e.g. of a struct field or a
// parameter of a message.
func (b *Builder) Field(f *desc.Field) (Codec[any], error) {
	return b.node(f.Cursor(), f.Site(), scopeOf(f), f)
}

// scopeOf returns the scope of the members the field is one of.
func scopeOf(f *desc.Field) *scope {
	var fields []*desc.Field
	switch {
	case f.Owner != nil:
		fields = f.Owner.Fields
	case f.Message != nil:
		fields = f.Message.Fields
	}
	sc := &scope{names: map[string]bool{}}
	for _, o := range fields {
		sc.names[o.Name] = true
		sc.last = o.Name
	}
	return sc
}

// Type returns the codec of the values of a struct type.
func (b *Builder) Type(t *desc.Type) (Codec[any], error) {
	return b.typeCodec(t, t.Name)
}

func where(f *desc.Field) string {
	switch {
	case f.Owner != nil:
		return f.Owner.Name + "." + f.Name
	case f.Message != nil:
		return f.Message.Name + "." + f.Name
	}
	return f.Name
}

// scope is what the members of one struct (or message) know of each other: the size_is of
// an array refers to its siblings.
type scope struct {
	names map[string]bool
	// last is the name of the last member: the one a conformant array may end the struct with.
	last string
}

// checkSize verifies that the members a size expression refers to exist.
func (sc *scope) checkSize(x expr.Expr, at string) error {
	for _, id := range x.Idents() {
		if !sc.names[id] {
			return fmt.Errorf("ndrcodec: %s: the size %s refers to %q, which is not a member", at, x, id)
		}
	}
	return nil
}

// node builds the codec for the type at the cursor and what follows it.
func (b *Builder) node(c *desc.Cursor, site desc.Site, sc *scope, f *desc.Field) (Codec[any], error) {

	at := where(f)

	switch {

	case c.Is(midl.TypePointer):
		switch kind := site.EffectivePointer(c); kind {
		case midl.PointerTypeUnique:
			next := c.Next()
			inner, err := b.node(next, site, sc, f)
			if err != nil {
				return nil, err
			}
			// a pointer to a conformant array is there if the array is not nil or not empty.
			if next.Is(midl.TypeArray) && isConformantArray(next) {
				return Any[*any](sizedPointer{elem: inner, size: arraySize(next)}), nil
			}
			return Any(Pointer(inner)), nil
		default:
			return nil, &UnsupportedError{What: "[" + kind.String() + "] pointer", Where: at}
		}

	case c.Is(midl.TypeArray):
		return b.array(c, site, sc, f)

	case c.Is(midl.TypeStruct):
		t := b.reg.TypeOf(c.Type())
		if t == nil {
			return nil, &UnsupportedError{What: "a struct that is not in the registry", Where: at}
		}
		return b.typeCodec(t, at)
	}

	if codec, ok := primitiveCodec(c.Kind()); ok {
		return codec, nil
	}

	return nil, &UnsupportedError{What: c.Kind().String(), Where: at}
}

// isConformantArray reports whether the array at the cursor has a size known at run time
// only from a size_is (not a string, not varying).
func isConformantArray(c *desc.Cursor) bool {
	d := c.Dim()
	return !c.Array().IsFixed() && !d.IsString && !d.Size().Empty() && d.LengthIs.IsEmpty() && d.FirstIs.IsEmpty() && d.LastIs.IsEmpty()
}

func arraySize(c *desc.Cursor) sizeFunc { return exprSize(c.Dim().Size().Is()) }

func (b *Builder) array(c *desc.Cursor, site desc.Site, sc *scope, f *desc.Field) (Codec[any], error) {

	at := where(f)
	arr, dim := c.Array(), c.Dim()

	switch {

	case arr.IsFixed() && !dim.IsString:
		elem, err := b.node(c.Next(), site, sc, f)
		if err != nil {
			return nil, err
		}
		return Any(FixedArray(int(arr.Size()), elem)), nil

	case dim.IsString && !arr.IsFixed() && dim.Size().Empty() && dim.LengthIs.IsEmpty() && layout.IsTopLevelArray(c):
		// a [string] reached through a pointer: the size words and the characters are written by
		// the runtime.
		switch c.Next().Kind() {
		case midl.TypeWChar, midl.TypeUint16, midl.TypeInt16:
			return Any(UTF16String(dim.IsNullTerminated)), nil
		case midl.TypeChar, midl.TypeUChar, midl.TypeUint8:
			return Any(CharString(dim.IsNullTerminated)), nil
		}
		return nil, &UnsupportedError{What: "a string of " + c.Next().Kind().String(), Where: at}

	case isConformantArray(c):
		if dim.NoSizeLimit || dim.Dimension != 0 || c.Next().Is(midl.TypeArray) {
			return nil, &UnsupportedError{What: "a multi-dimensional conformant array", Where: at}
		}
		size := dim.Size().Is()
		if err := sc.checkSize(size, at); err != nil {
			return nil, err
		}
		elem, err := b.node(c.Next(), site, sc, f)
		if err != nil {
			return nil, err
		}
		a := conformantArray[any]{elem: elem, size: exprSize(size)}
		if !layout.IsTopLevelArray(c) {
			// the array that ends a struct: its size word is hoisted.
			if f.Owner == nil || f.Name != sc.last {
				return nil, &UnsupportedError{What: "a conformant array that does not end its struct", Where: at}
			}
			a.hoisted = true
		}
		return Any[[]any](a), nil
	}

	return nil, &UnsupportedError{What: "a varying or string array of this form", Where: at}
}

// typeCodec builds, once, the codec of a struct.
func (b *Builder) typeCodec(t *desc.Type, at string) (Codec[any], error) {

	if t.Kind != desc.KindStruct {
		return nil, &UnsupportedError{What: t.Kind.String(), Where: at}
	}

	b.mu.Lock()
	sc, ok := b.structs[t]
	if ok {
		b.mu.Unlock()
		return Any[Struct](sc), nil
	}
	sc = &structCodec{}
	b.structs[t] = sc
	b.mu.Unlock()

	cur := desc.OfType(t.Midl)

	if layout.IsVarying(cur) {
		b.forget(t)
		return nil, &UnsupportedError{What: "a varying struct", Where: t.Name}
	}

	sc.align = layout.Alignment(cur)

	for _, f := range t.Fields {
		if f.Midl.Attrs != nil && f.Midl.Attrs.Ignore {
			continue
		}
		codec, err := b.Field(f)
		if err != nil {
			b.forget(t)
			return nil, err
		}
		sc.fields = append(sc.fields, Field{Name: f.Name, Codec: codec})
	}

	if layout.IsConformant(cur) {
		conf, err := b.conformance(t, sc)
		if err != nil {
			b.forget(t)
			return nil, err
		}
		sc.conf = conf
	}

	return Any[Struct](sc), nil
}

// conformance describes how the size words of a conformant struct are computed: from its last
// member, which is an array or another conformant struct.
func (b *Builder) conformance(t *desc.Type, sc *structCodec) (*conformance, error) {

	last := t.Fields[len(t.Fields)-1]
	cur := last.Cursor()

	switch {
	case cur.Is(midl.TypeArray) && isConformantArray(cur):
		size := exprSize(cur.Dim().Size().Is())
		return &conformance{dims: 1, sizeInfo: func(v Struct) ([]uint64, error) {
			n, err := size(&env{vals: v})
			return []uint64{n}, err
		}}, nil

	case cur.Is(midl.TypeStruct):
		inner := b.reg.TypeOf(cur.Type())
		if inner == nil {
			break
		}
		ic, err := b.typeCodec(inner, t.Name+"."+last.Name)
		if err != nil {
			return nil, err
		}
		nested, ok := ic.(anyCodec[Struct])
		if !ok || nested.c.(*structCodec).conf == nil {
			break
		}
		nc := nested.c.(*structCodec).conf
		name := last.Name
		return &conformance{dims: nc.dims, sizeInfo: func(v Struct) ([]uint64, error) {
			iv, _ := v[name].(Struct)
			return nc.sizeInfo(iv)
		}}, nil
	}

	return nil, &UnsupportedError{What: "a conformant struct of this form", Where: t.Name + "." + last.Name}
}

func (b *Builder) forget(t *desc.Type) {
	b.mu.Lock()
	delete(b.structs, t)
	b.mu.Unlock()
}

// primitiveCodec returns the codec of an IDL primitive type.
func primitiveCodec(k midl.Kind) (Codec[any], bool) {
	switch k {
	case midl.TypeInt8:
		return Any(Prim[int8]()), true
	case midl.TypeUint8, midl.TypeChar, midl.TypeUChar:
		return Any(Prim[uint8]()), true
	case midl.TypeInt16:
		return Any(Prim[int16]()), true
	case midl.TypeUint16, midl.TypeWChar:
		return Any(Prim[uint16]()), true
	case midl.TypeInt32:
		return Any(Prim[int32]()), true
	case midl.TypeUint32, midl.TypeError:
		return Any(Prim[uint32]()), true
	case midl.TypeInt64:
		return Any(Prim[int64]()), true
	case midl.TypeUint64:
		return Any(Prim[uint64]()), true
	case midl.TypeFloat32:
		return Any(Prim[float32]()), true
	case midl.TypeFloat64:
		return Any(Prim[float64]()), true
	case midl.TypeBoolean:
		return Any(Prim[bool]()), true
	}
	return nil, false
}
