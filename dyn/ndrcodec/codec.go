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
	"math/big"
	"reflect"

	"github.com/oiweiwei/go-msrpc/ndr"
	"github.com/oiweiwei/midl-gen-go/midl/expr"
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
	return a.marshalIn(ctx, w, v, nil)
}

func (a fixedArray[T]) marshalIn(ctx context.Context, w ndr.Writer, v []T, e *env) error {
	if len(v) != a.n {
		return fmt.Errorf("ndrcodec: array of %d elements where %d are needed", len(v), a.n)
	}
	for i := range v {
		if err := marshalIn(a.elem, ctx, w, v[i], e); err != nil {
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
	return p.marshalIn(ctx, w, v, nil)
}

func (p pointer[T]) marshalIn(ctx context.Context, w ndr.Writer, v *T, e *env) error {
	if v == nil {
		return w.WritePointer(nil)
	}
	// the referent is written later, in a context of its own: what it needs of the
	// struct it is a member of is captured here.
	return w.WritePointer(v, ndr.MarshalNDRFunc(func(ctx context.Context, w ndr.Writer) error {
		return marshalIn(p.elem, ctx, w, *v, e)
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

// conformance is what makes a struct conformant: its last member is an array whose size is
// known only at run time, or a conformant struct. The size words of the array are not written
// in place but in front of the outermost struct that contains it.
type conformance struct {
	// dims is the number of size words.
	dims int
	// sizeInfo computes the size words from the value of the struct.
	sizeInfo func(v Struct) ([]uint64, error)
}

type structCodec struct {
	align  int
	fields []Field
	conf   *conformance
}

// StructOf returns the codec of a struct: it is aligned to align (the symbolic alignment
// of package desc/ndr), then the fields follow in order.
func StructOf(align int, fields ...Field) Codec[Struct] {
	return &structCodec{align: align, fields: fields}
}

func (s *structCodec) Marshal(ctx context.Context, w ndr.Writer, v Struct) error {

	if s.conf != nil {
		// the size words precede the struct and its alignment gap; once, for the outermost struct.
		if _, ok := ctx.Value(ndr.SizeInfo).([]uint64); !ok {
			si, err := s.conf.sizeInfo(v)
			if err != nil {
				return err
			}
			for _, sz := range si {
				if err := w.WriteSize(sz); err != nil {
					return err
				}
			}
			ctx = context.WithValue(ctx, ndr.SizeInfo, si)
		}
	}

	if s.align > 1 {
		if err := w.WriteAlign(s.align); err != nil {
			return err
		}
	}

	e := &env{vals: v}
	for _, f := range s.fields {
		if err := marshalIn(f.Codec, ctx, w, v[f.Name], e); err != nil {
			return fmt.Errorf("%s: %w", f.Name, err)
		}
	}
	return nil
}

func (s *structCodec) Unmarshal(ctx context.Context, r ndr.Reader, set func(Struct)) error {

	if s.conf != nil {
		if _, ok := ctx.Value(ndr.SizeInfo).([]uint64); !ok {
			si := make([]uint64, s.conf.dims)
			for i := range si {
				if err := r.ReadSize(&si[i]); err != nil {
					return err
				}
			}
			ctx = context.WithValue(ctx, ndr.SizeInfo, si)
		}
	}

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

func (a anyCodec[T]) marshalIn(ctx context.Context, w ndr.Writer, v any, e *env) error {
	var t T
	if v != nil {
		var ok bool
		if t, ok = v.(T); !ok {
			return fmt.Errorf("ndrcodec: a value of type %T where %T is needed", v, t)
		}
	}
	return marshalIn[T](a.c, ctx, w, t, e)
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

// env is what a codec of a sized type needs to know of the struct (or message) it is a
// member of: the values of the other members, which size_is and length_is refer to.
type env struct {
	vals Struct
}

// LookupExpr implements expr.Env: the value of a member as an integer; an absent member is
// zero, as a Go struct's zero value is.
func (e *env) LookupExpr(name string) (expr.Expr, bool) {
	if e == nil {
		return expr.Expr{}, false
	}
	return toExpr(e.vals[name])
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

// sizeFunc computes a size (a size_is, length_is) from the members of the struct.
type sizeFunc func(e *env) (uint64, error)

// exprSize returns the sizeFunc of an IDL expression. A negative value is the large number
// it becomes when converted to an unsigned one, as in generated code.
func exprSize(x expr.Expr) sizeFunc {
	return func(e *env) (uint64, error) {
		r, err := x.Eval(e)
		if err != nil {
			return 0, fmt.Errorf("ndrcodec: size %s: %w", x, err)
		}
		if v, ok := r.Int64(); ok {
			return uint64(v), nil
		}
		if v, ok := r.Uint64(); ok {
			return v, nil
		}
		return 0, fmt.Errorf("ndrcodec: size %s is not an integer", x)
	}
}

// scoped is implemented by the codecs that need the env: sized arrays, and the codecs that
// contain them.
type scoped[T any] interface {
	marshalIn(ctx context.Context, w ndr.Writer, v T, e *env) error
}

func marshalIn[T any](c Codec[T], ctx context.Context, w ndr.Writer, v T, e *env) error {
	if s, ok := c.(scoped[T]); ok {
		return s.marshalIn(ctx, w, v, e)
	}
	return c.Marshal(ctx, w, v)
}

type conformantArray[T any] struct {
	elem Codec[T]
	// size is the number of elements; nil: the length of the slice.
	size sizeFunc
	// dim is the index of the size word of the array in the size information.
	dim int
	// hoisted is true for the array that ends a struct: its size word is in the size
	// information of the outermost struct, not in front of the array.
	hoisted bool
}

// Conformant returns the codec of a conformant array: the size word, the number of elements
// (the length of the slice), then the elements.
func Conformant[T any](elem Codec[T]) Codec[[]T] { return conformantArray[T]{elem: elem} }

func (a conformantArray[T]) Marshal(ctx context.Context, w ndr.Writer, v []T) error {
	return a.marshalIn(ctx, w, v, nil)
}

func (a conformantArray[T]) marshalIn(ctx context.Context, w ndr.Writer, v []T, e *env) error {

	var size uint64

	if a.hoisted {
		si, _ := ctx.Value(ndr.SizeInfo).([]uint64)
		if a.dim >= len(si) {
			return fmt.Errorf("ndrcodec: the size of the array is not known: no size information")
		}
		size = si[a.dim]
	} else {
		size = uint64(len(v))
		if a.size != nil {
			var err error
			if size, err = a.size(e); err != nil {
				return err
			}
		}
		if err := w.WriteSize(size); err != nil {
			return err
		}
	}

	// the elements up to the size, then zeros for what the slice does not have.
	for i := range v {
		if uint64(i) >= size {
			break
		}
		if err := marshalIn(a.elem, ctx, w, v[i], e); err != nil {
			return err
		}
	}
	var zero T
	for i := uint64(len(v)); i < size; i++ {
		if err := marshalIn(a.elem, ctx, w, zero, e); err != nil {
			return err
		}
	}
	return nil
}

func (a conformantArray[T]) Unmarshal(ctx context.Context, r ndr.Reader, set func([]T)) error {

	var size uint64

	if a.hoisted {
		si, _ := ctx.Value(ndr.SizeInfo).([]uint64)
		if a.dim >= len(si) {
			return fmt.Errorf("ndrcodec: the size of the array is not known: no size information")
		}
		size = si[a.dim]
	} else if err := r.ReadSize(&size); err != nil {
		return err
	}

	if size > uint64(r.Len()) {
		return fmt.Errorf("ndrcodec: buffer overflow for size %d of an array", size)
	}

	s := make([]T, size)
	for i := range s {
		if err := a.elem.Unmarshal(ctx, r, func(v T) { s[i] = v }); err != nil {
			return err
		}
	}
	set(s)
	return nil
}

// sizedPointer is the pointer to a conformant array: it is there if the array is not nil or its
// size is not zero, as a pointer to memory that was allocated is, even if the memory is empty.
type sizedPointer struct {
	elem Codec[any]
	size sizeFunc
}

func (p sizedPointer) Marshal(ctx context.Context, w ndr.Writer, v *any) error {
	return p.marshalIn(ctx, w, v, nil)
}

func (p sizedPointer) marshalIn(ctx context.Context, w ndr.Writer, v *any, e *env) error {
	present := v != nil
	if !present && p.size != nil {
		n, err := p.size(e)
		if err != nil {
			return err
		}
		present = n > 0
	}
	if !present {
		return w.WritePointer(nil)
	}
	var elem any
	if v != nil {
		elem = *v
	}
	return w.WritePointer(&elem, ndr.MarshalNDRFunc(func(ctx context.Context, w ndr.Writer) error {
		return marshalIn(p.elem, ctx, w, elem, e)
	}))
}

func (p sizedPointer) Unmarshal(ctx context.Context, r ndr.Reader, set func(*any)) error {
	return pointer[any]{p.elem}.Unmarshal(ctx, r, set)
}

type stringCodec struct {
	wide, terminated bool
}

// UTF16String returns the codec of a string of 16-bit characters (wchar_t): the size words,
// then the characters; terminated is true for a [string] (a zero character ends it).
func UTF16String(terminated bool) Codec[string] {
	return stringCodec{wide: true, terminated: terminated}
}

// CharString returns the codec of a string of 8-bit characters, see UTF16String.
func CharString(terminated bool) Codec[string] { return stringCodec{terminated: terminated} }

func (c stringCodec) Marshal(ctx context.Context, w ndr.Writer, v string) error {
	switch {
	case c.wide && c.terminated:
		return ndr.WriteUTF16NString(ctx, w, v)
	case c.wide:
		return ndr.WriteUTF16String(ctx, w, v)
	case c.terminated:
		return ndr.WriteCharNString(ctx, w, v)
	}
	return ndr.WriteCharString(ctx, w, v)
}

func (c stringCodec) Unmarshal(ctx context.Context, r ndr.Reader, set func(string)) error {
	var v string
	var err error
	switch {
	case c.wide && c.terminated:
		err = ndr.ReadUTF16NString(ctx, r, &v)
	case c.wide:
		err = ndr.ReadUTF16String(ctx, r, &v)
	case c.terminated:
		err = ndr.ReadCharNString(ctx, r, &v)
	default:
		err = ndr.ReadCharString(ctx, r, &v)
	}
	if err != nil {
		return err
	}
	set(v)
	return nil
}
