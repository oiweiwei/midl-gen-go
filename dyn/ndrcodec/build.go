package ndrcodec

import (
	"fmt"
	"sync"

	"github.com/oiweiwei/midl-gen-go/desc"
	layout "github.com/oiweiwei/midl-gen-go/desc/ndr"
	"github.com/oiweiwei/midl-gen-go/midl"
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
}

// NewBuilder returns a builder for the types of the registry.
func NewBuilder(reg *desc.Registry) *Builder {
	return &Builder{reg: reg, structs: map[*desc.Type]*structCodec{}}
}

// Field returns the codec of the values of the field, e.g. of a struct field or a
// parameter of a message.
func (b *Builder) Field(f *desc.Field) (Codec[any], error) {
	return b.node(f.Cursor(), f.Site(), where(f))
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

// node builds the codec for the type at the cursor and what follows it.
func (b *Builder) node(c *desc.Cursor, site desc.Site, at string) (Codec[any], error) {

	switch {

	case c.Is(midl.TypePointer):
		switch kind := site.EffectivePointer(c); kind {
		case midl.PointerTypeUnique:
			inner, err := b.node(c.Next(), site, at)
			if err != nil {
				return nil, err
			}
			return Any(Pointer(inner)), nil
		default:
			return nil, &UnsupportedError{What: "[" + kind.String() + "] pointer", Where: at}
		}

	case c.Is(midl.TypeArray):
		arr := c.Array()
		if !arr.IsFixed() || c.Dim().IsString {
			return nil, &UnsupportedError{What: "conformant, varying or string array", Where: at}
		}
		elem, err := b.node(c.Next(), site, at)
		if err != nil {
			return nil, err
		}
		return Any(FixedArray(int(arr.Size()), elem)), nil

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

	if layout.IsConformant(cur) || layout.IsVarying(cur) {
		b.forget(t)
		return nil, &UnsupportedError{What: "a conformant or varying struct", Where: t.Name}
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

	return Any[Struct](sc), nil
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
