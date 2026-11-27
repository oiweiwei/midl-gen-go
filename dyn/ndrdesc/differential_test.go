package ndrdesc_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/oiweiwei/go-msrpc/ndr"
	"github.com/oiweiwei/midl-gen-go/desc"
	"github.com/oiweiwei/midl-gen-go/dyn/ndrdesc"
	t1 "github.com/oiweiwei/midl-gen-go/dyn/ndrdesc/internal/gen/t1/t1/v1"
	t2 "github.com/oiweiwei/midl-gen-go/dyn/ndrdesc/internal/gen/t2/t2/v1"
	t3 "github.com/oiweiwei/midl-gen-go/dyn/ndrdesc/internal/gen/t3/t3/v1"
	t4 "github.com/oiweiwei/midl-gen-go/dyn/ndrdesc/internal/gen/t4/t4/v1"
	"github.com/oiweiwei/midl-gen-go/midl"
)

// The dynamic codec must write the bytes generated code writes, and read them back.
// Each case describes one value twice: as the generated static type and as a dynamic
// value of the IDL type.

func ptr(v any) *any { return &v }

// dunion is a dynamic union: the discriminant and the value of the arm.
type dunion struct{ sw, val any }

type staticType interface {
	ndr.Marshaler
	ndr.Unmarshaler
}

type diffCase struct {
	name    string
	idl     string // the IDL file; t1.idl if empty
	idlType string
	static  staticType        // the value as generated code has it
	fresh   func() staticType // an empty static value to decode into
	dynamic any               // the value as the dynamic codec has it
	// decoded is what reading the bytes gives, if it is not the value written (a short
	// array is padded with zeros, say); nil: the value.
	decoded any
}

func cases() []diffCase {
	return []diffCase{
		{
			"primitives", "", "PRIMS",
			&t1.Prims{C: 0x11, S: -2, L: 0x01020304, H: -5, F: 1.5, D: 2.25},
			func() staticType { return &t1.Prims{} },
			Struct{"c": uint8(0x11), "s": int16(-2), "l": int32(0x01020304), "h": int64(-5), "f": float32(1.5), "d": 2.25},
			nil,
		},
		{
			"fixed arrays", "", "FIXED",
			&t1.Fixed{A: []int32{1, 2, 3}, B: []int16{-1, 7}},
			func() staticType { return &t1.Fixed{} },
			Struct{"a": []any{int32(1), int32(2), int32(3)}, "b": []any{int16(-1), int16(7)}},
			nil,
		},
		{
			"nested struct", "", "NESTED",
			&t1.Nested{X: 9, P: &t1.Prims{C: 1, S: 2, L: 3, H: 4, F: 5, D: 6}},
			func() staticType { return &t1.Nested{} },
			Struct{"x": int32(9), "p": Struct{"c": uint8(1), "s": int16(2), "l": int32(3), "h": int64(4), "f": float32(5), "d": 6.0}},
			nil,
		},
		{
			"alignment padding", "", "PADDED",
			&t1.Padded{C: 7, H: 0x1122334455667788},
			func() staticType { return &t1.Padded{} },
			Struct{"c": uint8(7), "h": int64(0x1122334455667788)},
			nil,
		},
		{
			"unique pointers, present", "", "WITHPTR",
			&t1.Withptr{Id: 1, Leaf: &t1.Leaf{V: 9}, Num: 5},
			func() staticType { return &t1.Withptr{} },
			Struct{"id": int32(1), "leaf": ptr(Struct{"v": int32(9)}), "num": ptr(int32(5))},
			nil,
		},
		{
			"unique pointers, null", "", "WITHPTR",
			&t1.Withptr{Id: 2, NullMask: t1.WithptrNullMaskNum},
			func() staticType { return &t1.Withptr{} },
			Struct{"id": int32(2), "leaf": nil, "num": nil},
			nil,
		},
		{
			"array of structs", "", "STRUCTARR",
			&t1.Structarr{A: []*t1.Leaf{{V: 1}, {V: 2}}, Tail: 3},
			func() staticType { return &t1.Structarr{} },
			Struct{"a": []any{Struct{"v": int32(1)}, Struct{"v": int32(2)}}, "tail": int16(3)},
			nil,
		},

		// strings: a pointer to a string, written by the runtime.
		{"wide string", "t2.idl", "WSTR", &t2.Wstr{Id: 1, Name: "h\u00e9llo"}, func() staticType { return &t2.Wstr{} },
			Struct{"id": int32(1), "name": ptr("h\u00e9llo")}, nil},
		{"null string", "t2.idl", "WSTR", &t2.Wstr{Id: 2}, func() staticType { return &t2.Wstr{} },
			Struct{"id": int32(2), "name": nil}, nil},
		{"narrow string", "t2.idl", "CSTR", &t2.Cstr{Name: "abc"}, func() staticType { return &t2.Cstr{} },
			Struct{"name": ptr("abc")}, nil},

		// a conformant array behind a pointer: the size word is size_is, the pointer is there if
		// the array is not nil or not empty.
		{"conformant array via pointer", "t2.idl", "CONFPTR", &t2.Confptr{N: 3, Data: []int32{7, 8, 9}}, func() staticType { return &t2.Confptr{} },
			Struct{"n": int32(3), "data": ptr([]any{int32(7), int32(8), int32(9)})}, nil},
		{"empty array, null pointer", "t2.idl", "CONFPTR", &t2.Confptr{}, func() staticType { return &t2.Confptr{} },
			Struct{"n": int32(0), "data": nil}, nil},
		{"a short array is padded with zeros", "t2.idl", "CONFPTR", &t2.Confptr{N: 4, Data: []int32{1, 2}}, func() staticType { return &t2.Confptr{} },
			Struct{"n": int32(4), "data": ptr([]any{int32(1), int32(2)})},
			Struct{"n": int32(4), "data": ptr([]any{int32(1), int32(2), int32(0), int32(0)})}},
		{"nil array of a non-zero size", "t2.idl", "CONFPTR", &t2.Confptr{N: 2}, func() staticType { return &t2.Confptr{} },
			Struct{"n": int32(2), "data": nil},
			Struct{"n": int32(2), "data": ptr([]any{int32(0), int32(0)})}},
		{"a long array is cut at the size", "t2.idl", "CONFPTR", &t2.Confptr{N: 1, Data: []int32{5, 6, 7}}, func() staticType { return &t2.Confptr{} },
			Struct{"n": int32(1), "data": ptr([]any{int32(5), int32(6), int32(7)})},
			Struct{"n": int32(1), "data": ptr([]any{int32(5)})}},

		// a conformant struct: the size word comes first, before the alignment gap, and once for
		// the outermost struct.
		{"conformant struct", "t2.idl", "CONFARR", &t2.Confarr{N: 2, Data: []int32{5, 6}}, func() staticType { return &t2.Confarr{} },
			Struct{"n": int32(2), "data": []any{int32(5), int32(6)}}, nil},
		{"conformant struct in a struct", "t2.idl", "OUTER", &t2.Outer{X: 1, C: &t2.Confarr{N: 2, Data: []int32{5, 6}}}, func() staticType { return &t2.Outer{} },
			Struct{"x": int32(1), "c": Struct{"n": int32(2), "data": []any{int32(5), int32(6)}}}, nil},

		// conformant and varying: size, offset, length, the elements that are sent.
		{"conformant varying via pointer", "t3.idl", "CONFVARYPTR", &t3.Confvaryptr{N: 4, M: 2, Data: []int32{1, 2, 3, 4}}, func() staticType { return &t3.Confvaryptr{} },
			Struct{"n": int32(4), "m": int32(2), "data": ptr([]any{int32(1), int32(2), int32(3), int32(4)})},
			Struct{"n": int32(4), "m": int32(2), "data": ptr([]any{int32(1), int32(2)})}},
		{"length is cut at the size", "t3.idl", "CONFVARYPTR", &t3.Confvaryptr{N: 2, M: 5, Data: []int32{1, 2}}, func() staticType { return &t3.Confvaryptr{} },
			Struct{"n": int32(2), "m": int32(5), "data": ptr([]any{int32(1), int32(2)})}, nil},
		{"conformant varying struct", "t3.idl", "CONFVARY", &t3.Confvary{N: 4, M: 2, Data: []int32{7, 8, 9}}, func() staticType { return &t3.Confvary{} },
			Struct{"n": int32(4), "m": int32(2), "data": []any{int32(7), int32(8), int32(9)}},
			Struct{"n": int32(4), "m": int32(2), "data": []any{int32(7), int32(8)}}},
		{"conformant varying struct, prepared", "t3.idl", "CONFVARY", &t3.Confvary{Data: []int32{7, 8, 9}}, func() staticType { return &t3.Confvary{} },
			Struct{"n": int32(0), "m": int32(0), "data": []any{int32(7), int32(8), int32(9)}},
			Struct{"n": int32(3), "m": int32(3), "data": []any{int32(7), int32(8), int32(9)}}},

		// pointers of the other kinds.
		{"ref pointers", "t4.idl", "REFS", &t4.Refs{R: 5, L: &t4.Leaf{V: 7}}, func() staticType { return &t4.Refs{} },
			Struct{"r": ptr(int32(5)), "l": ptr(Struct{"v": int32(7)})}, nil},
		{"full pointers", "t4.idl", "FULLS", &t4.Fulls{Id: 1, P: 5, Q: &t4.Leaf{V: 2}}, func() staticType { return &t4.Fulls{} },
			Struct{"id": int32(1), "p": ptr(int32(5)), "q": ptr(Struct{"v": int32(2)})}, nil},

		// enumerations: 32 bits for v1_enum, 16 otherwise.
		{"enums", "t4.idl", "ENUMS", &t4.Enums{E: t4.E1B1, F: t4.E2Y2, S: 3}, func() staticType { return &t4.Enums{} },
			Struct{"e": uint32(2), "f": uint16(1), "s": int16(3)}, nil},

		// unions: the discriminant is a member, and is written again in front of the arm.
		{"union, primitive arm", "t4.idl", "WITHU", &t4.Withu{Kind: 1, U: &t4.U{Value: &t4.U_A{A: 9}}, Tail: 5}, func() staticType { return &t4.Withu{} },
			Struct{"kind": int32(1), "u": dunion{int32(1), int32(9)}, "tail": int32(5)}, nil},
		{"union, short arm", "t4.idl", "WITHU", &t4.Withu{Kind: 2, U: &t4.U{Value: &t4.U_B{B: -3}}, Tail: 5}, func() staticType { return &t4.Withu{} },
			Struct{"kind": int32(2), "u": dunion{int32(2), int16(-3)}, "tail": int32(5)}, nil},
		{"union, struct arm", "t4.idl", "WITHU", &t4.Withu{Kind: 3, U: &t4.U{Value: &t4.U_C{C: &t4.Leaf{V: 4}}}, Tail: 5}, func() staticType { return &t4.Withu{} },
			Struct{"kind": int32(3), "u": dunion{int32(3), Struct{"v": int32(4)}}, "tail": int32(5)}, nil},
		{"union, default arm is empty", "t4.idl", "WITHU", &t4.Withu{Kind: 9, U: &t4.U{}, Tail: 5}, func() staticType { return &t4.Withu{} },
			Struct{"kind": int32(9), "u": dunion{int32(9), nil}, "tail": int32(5)}, nil},
		{"encapsulated union", "t4.idl", "WITHENCU", &t4.Withencu{E: &t4.Encu{K: 2, Value: &t4.Encu_B{B: 6}}}, func() staticType { return &t4.Withencu{} },
			Struct{"e": dunion{int32(2), int16(6)}}, nil},

		// a fixed [string] is a varying string: offset, count with the terminator, the characters, where
		// ever it is in the struct (the wide one is not the last member, and used to be written as a plain array).
		{"fixed narrow string", "t3.idl", "FIXSTR", &t3.Fixstr{Id: 1, Name: "abc"}, func() staticType { return &t3.Fixstr{} },
			Struct{"id": int32(1), "name": "abc"}, nil},
		{"fixed wide string, not last", "t3.idl", "FIXWSTR", &t3.Fixwstr{Name: "h\u00e9", S: 7}, func() staticType { return &t3.Fixwstr{} },
			Struct{"name": "h\u00e9", "s": int16(7)}, nil},
		{"fixed string, empty", "t3.idl", "FIXWSTR", &t3.Fixwstr{S: 7}, func() staticType { return &t3.Fixwstr{} },
			Struct{"name": "", "s": int16(7)}, nil},
		{"fixed string, the longest that fits", "t3.idl", "FIXSTR", &t3.Fixstr{Id: 1, Name: "abcdefg"}, func() staticType { return &t3.Fixstr{} },
			Struct{"id": int32(1), "name": "abcdefg"}, nil},

		// a fixed array with length_is is a varying array: offset and count in front of the elements that are
		// sent, in place, wherever it is in the struct.
		{"fixed varying array", "t3.idl", "VARYFIX", &t3.Varyfix{M: 2, Data: []int32{7, 8, 9}, Tail: 5}, func() staticType { return &t3.Varyfix{} },
			Struct{"m": int32(2), "data": []any{int32(7), int32(8), int32(9)}, "tail": int32(5)},
			Struct{"m": int32(2), "data": []any{int32(7), int32(8)}, "tail": int32(5)}},
		{"fixed varying array, prepared", "t3.idl", "VARYFIX", &t3.Varyfix{Data: []int32{7, 8, 9}, Tail: 5}, func() staticType { return &t3.Varyfix{} },
			Struct{"m": int32(0), "data": []any{int32(7), int32(8), int32(9)}, "tail": int32(5)},
			Struct{"m": int32(3), "data": []any{int32(7), int32(8), int32(9)}, "tail": int32(5)}},
		{"fixed varying array, length cut at the size", "t3.idl", "VARYFIX", &t3.Varyfix{M: 9, Data: []int32{1, 2, 3, 4}, Tail: 5}, func() staticType { return &t3.Varyfix{} },
			Struct{"m": int32(9), "data": []any{int32(1), int32(2), int32(3), int32(4)}, "tail": int32(5)}, nil},
		{"fixed varying array, empty", "t3.idl", "VARYFIX", &t3.Varyfix{Tail: 5}, func() staticType { return &t3.Varyfix{} },
			Struct{"m": int32(0), "data": []any(nil), "tail": int32(5)},
			Struct{"m": int32(0), "data": []any{}, "tail": int32(5)}},
	}
}

func registry(t *testing.T, idl ...string) *desc.Registry {
	t.Helper()
	name := "t1.idl"
	if len(idl) > 0 && idl[0] != "" {
		name = idl[0]
	}
	r, _, err := desc.LoadIDL(name, midl.WithoutBuiltins(), midl.WithInclude("testdata"))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The builder says what it cannot do; it must never mis-marshal in silence.
func TestUnsupportedIsReported(t *testing.T) {

	reg := registry(t, "t3.idl")
	b := ndrdesc.NewBuilder(reg)

	// first_is and last_is on a fixed array are not done, in generated code either.
	for _, name := range []string{"FIRSTFIX"} {
		typ, ok := reg.FindType(name)
		if !ok {
			t.Fatalf("no type %s", name)
		}
		_, err := b.Describe(typ)
		var ue *ndrdesc.UnsupportedError
		if !errors.As(err, &ue) {
			t.Errorf("%s: want an UnsupportedError, got %v", name, err)
			continue
		}
		if !strings.Contains(ue.What, "a fixed array with first_is or last_is") || ue.Where == "" {
			t.Errorf("%s: %+v", name, ue)
		}
	}
}
