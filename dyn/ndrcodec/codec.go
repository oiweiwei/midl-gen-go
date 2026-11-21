// Package ndrcodec marshals and unmarshals values with the NDR transfer syntax by
// driving the runtime of go-msrpc (package ndr), the way generated code does.
//
// It is built from small generic combinators: a Codec[T] reads and writes a T, and
// Prim, FixedArray, Pointer and Struct compose codecs into codecs of larger types.
// They are type safe and usable on their own, for static types. A Builder
// composes them from the descriptors of an IDL file (package desc) into codecs of
// dynamic values, with Any bridging a Codec[T] to a Codec[any]: that is how an IDL file
// loaded at run time is spoken without generated code.
//
// Unmarshal is written in continuation style: a codec calls set with the value
// when the value exists. A pointer's referent is read later (the runtime defers it
// until ReadDeferred), and the unique pointers of the runtime never call a setter for
// it: the deferred reader itself stores the referent. With set the caller decides where
// a value goes, so the destination is stable until the data arrives: a map entry, a
// slice element, a struct field.
package ndrcodec

import (
	"context"
	"fmt"
	"reflect"

	"github.com/oiweiwei/go-msrpc/ndr"
)

// Codec marshals and unmarshals the values of type T.
type Codec[T any] interface {
	// Marshal writes v.
	Marshal(ctx context.Context, w ndr.Writer, v T) error
	// Unmarshal reads a value and passes it to set. For a type that contains
	// pointers set may be called before the referents are read; they are filled in
	// when the runtime reads its deferred data (ndr.Reader.ReadDeferred), which the
	// caller of the top-level unmarshal arranges.
	Unmarshal(ctx context.Context, r ndr.Reader, set func(T)) error
}

// Primitive is the set of types ndr.Writer.WriteData writes as NDR primitives.
type Primitive interface {
	~bool | ~int8 | ~uint8 | ~int16 | ~uint16 | ~int32 | ~uint32 | ~int64 | ~uint64 | ~float32 | ~float64
}

type primitive[T Primitive] struct{}

// Prim returns the codec of the primitive type T: it is aligned to its size.
func Prim[T Primitive]() Codec[T] { return primitive[T]{} }

func (primitive[T]) Marshal(ctx context.Context, w ndr.Writer, v T) error { return w.WriteData(v) }

func (primitive[T]) Unmarshal(ctx context.Context, r ndr.Reader, set func(T)) error {
	var v T
	if err := r.ReadData(&v); err != nil {
		return err
	}
	set(v)
	return nil
}

type fixedArray[T any] struct {
	n    int
	elem Codec[T]
}

// FixedArray returns the codec of an array of exactly n elements, each written by
// elem. Marshaling a slice of another length is an error.
func FixedArray[T any](n int, elem Codec[T]) Codec[[]T] { return fixedArray[T]{n, elem} }

func (a fixedArray[T]) Marshal(ctx context.Context, w ndr.Writer, v []T) error {
	if len(v) != a.n {
		return fmt.Errorf("ndrcodec: array of %d elements where %d are needed", len(v), a.n)
	}
	for i := range v {
		if err := a.elem.Marshal(ctx, w, v[i]); err != nil {
			return err
		}
	}
	return nil
}

func (a fixedArray[T]) Unmarshal(ctx context.Context, r ndr.Reader, set func([]T)) error {
	s := make([]T, a.n)
	for i := range s {
		if err := a.elem.Unmarshal(ctx, r, func(v T) { s[i] = v }); err != nil {
			return err
		}
	}
	set(s)
	return nil
}

type pointer[T any] struct {
	elem Codec[T]
}

// Pointer returns the codec of a unique pointer to a T: a referent id now, the referent
// when the runtime writes its deferred data; a nil pointer is the id 0.
func Pointer[T any](elem Codec[T]) Codec[*T] { return pointer[T]{elem} }

func (p pointer[T]) Marshal(ctx context.Context, w ndr.Writer, v *T) error {
	if v == nil {
		return w.WritePointer(nil)
	}
	return w.WritePointer(v, ndr.MarshalNDRFunc(func(ctx context.Context, w ndr.Writer) error {
		return p.elem.Marshal(ctx, w, *v)
	}))
}

func (p pointer[T]) Unmarshal(ctx context.Context, r ndr.Reader, set func(*T)) error {
	return r.ReadPointerWithHook(new(*T), ndr.PointerHook{OnNull: func() { set(nil) }},
		ndr.UnmarshalNDRFunc(func(ctx context.Context, r ndr.Reader) error {
			v := new(T)
			if err := p.elem.Unmarshal(ctx, r, func(e T) { *v = e }); err != nil {
				return err
			}
			set(v)
			return nil
		}))
}

// Field is a named field of a Struct.
type Field struct {
	Name  string
	Codec Codec[any]
}

// Struct is the value of a struct of dynamic type: the fields by name. A field that is
// absent is the zero value of its type.
type Struct = map[string]any

type structCodec struct {
	align  int
	fields []Field
}

// StructOf returns the codec of a struct: it is aligned to align (the symbolic alignment
// of package desc/ndr), then the fields follow in order.
func StructOf(align int, fields ...Field) Codec[Struct] { return &structCodec{align, fields} }

func (s *structCodec) Marshal(ctx context.Context, w ndr.Writer, v Struct) error {
	if s.align > 1 {
		if err := w.WriteAlign(s.align); err != nil {
			return err
		}
	}
	for _, f := range s.fields {
		if err := f.Codec.Marshal(ctx, w, v[f.Name]); err != nil {
			return fmt.Errorf("%s: %w", f.Name, err)
		}
	}
	return nil
}

func (s *structCodec) Unmarshal(ctx context.Context, r ndr.Reader, set func(Struct)) error {
	if s.align > 1 {
		if err := r.ReadAlign(s.align); err != nil {
			return err
		}
	}
	m := make(Struct, len(s.fields))
	for _, f := range s.fields {
		name := f.Name
		if err := f.Codec.Unmarshal(ctx, r, func(v any) { m[name] = v }); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	set(m)
	return nil
}

type anyCodec[T any] struct {
	c Codec[T]
}

// Any returns the codec of c for dynamic values: a value of another type than T is an
// error, nil is the zero value of T.
func Any[T any](c Codec[T]) Codec[any] { return anyCodec[T]{c} }

func (a anyCodec[T]) Marshal(ctx context.Context, w ndr.Writer, v any) error {
	var t T
	if v != nil {
		var ok bool
		if t, ok = v.(T); !ok {
			return fmt.Errorf("ndrcodec: a value of type %T where %T is needed", v, t)
		}
	}
	return a.c.Marshal(ctx, w, t)
}

func (a anyCodec[T]) Unmarshal(ctx context.Context, r ndr.Reader, set func(any)) error {
	return a.c.Unmarshal(ctx, r, func(t T) {
		// a null pointer is nil, not a nil pointer in a non-nil interface.
		if v := reflect.ValueOf(t); v.Kind() == reflect.Pointer && v.IsNil() {
			set(nil)
			return
		}
		set(t)
	})
}

// Marshaler adapts a codec and a value to an ndr.Marshaler, which ndr.Marshal and the
// operations of the runtime take.
func Marshaler[T any](c Codec[T], v T) ndr.Marshaler {
	return ndr.MarshalNDRFunc(func(ctx context.Context, w ndr.Writer) error { return c.Marshal(ctx, w, v) })
}

// Unmarshaler adapts a codec to an ndr.Unmarshaler that stores the value it reads in *dst
// (see ndr.Unmarshal).
func Unmarshaler[T any](c Codec[T], dst *T) ndr.Unmarshaler {
	return ndr.UnmarshalNDRFunc(func(ctx context.Context, r ndr.Reader) error {
		return c.Unmarshal(ctx, r, func(v T) { *dst = v })
	})
}
