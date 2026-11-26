package ndrcodec_test

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/oiweiwei/go-msrpc/ndr"
	"github.com/oiweiwei/midl-gen-go/desc"
	"github.com/oiweiwei/midl-gen-go/dyn/ndrcodec"
	t1 "github.com/oiweiwei/midl-gen-go/dyn/ndrcodec/internal/gen/t1/t1/v1"
	t2 "github.com/oiweiwei/midl-gen-go/dyn/ndrcodec/internal/gen/t2/t2/v1"
	t3 "github.com/oiweiwei/midl-gen-go/dyn/ndrcodec/internal/gen/t3/t3/v1"
	t4 "github.com/oiweiwei/midl-gen-go/dyn/ndrcodec/internal/gen/t4/t4/v1"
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
			ndrcodec.Struct{"c": uint8(0x11), "s": int16(-2), "l": int32(0x01020304), "h": int64(-5), "f": float32(1.5), "d": 2.25},
			nil,
		},
		{
			"fixed arrays", "", "FIXED",
			&t1.Fixed{A: []int32{1, 2, 3}, B: []int16{-1, 7}},
			func() staticType { return &t1.Fixed{} },
			ndrcodec.Struct{"a": []any{int32(1), int32(2), int32(3)}, "b": []any{int16(-1), int16(7)}},
			nil,
		},
		{
			"nested struct", "", "NESTED",
			&t1.Nested{X: 9, P: &t1.Prims{C: 1, S: 2, L: 3, H: 4, F: 5, D: 6}},
			func() staticType { return &t1.Nested{} },
			ndrcodec.Struct{"x": int32(9), "p": ndrcodec.Struct{"c": uint8(1), "s": int16(2), "l": int32(3), "h": int64(4), "f": float32(5), "d": 6.0}},
			nil,
		},
		{
			"alignment padding", "", "PADDED",
			&t1.Padded{C: 7, H: 0x1122334455667788},
			func() staticType { return &t1.Padded{} },
			ndrcodec.Struct{"c": uint8(7), "h": int64(0x1122334455667788)},
			nil,
		},
		{
			"unique pointers, present", "", "WITHPTR",
			&t1.Withptr{Id: 1, Leaf: &t1.Leaf{V: 9}, Num: 5},
			func() staticType { return &t1.Withptr{} },
			ndrcodec.Struct{"id": int32(1), "leaf": ptr(ndrcodec.Struct{"v": int32(9)}), "num": ptr(int32(5))},
			nil,
		},
		{
			"unique pointers, null", "", "WITHPTR",
			&t1.Withptr{Id: 2, NullMask: t1.WithptrNullMaskNum},
			func() staticType { return &t1.Withptr{} },
			ndrcodec.Struct{"id": int32(2), "leaf": nil, "num": nil},
			nil,
		},
		{
			"array of structs", "", "STRUCTARR",
			&t1.Structarr{A: []*t1.Leaf{{V: 1}, {V: 2}}, Tail: 3},
			func() staticType { return &t1.Structarr{} },
			ndrcodec.Struct{"a": []any{ndrcodec.Struct{"v": int32(1)}, ndrcodec.Struct{"v": int32(2)}}, "tail": int16(3)},
			nil,
		},

		// strings: a pointer to a string, written by the runtime.
		{"wide string", "t2.idl", "WSTR", &t2.Wstr{Id: 1, Name: "h\u00e9llo"}, func() staticType { return &t2.Wstr{} },
			ndrcodec.Struct{"id": int32(1), "name": ptr("h\u00e9llo")}, nil},
		{"null string", "t2.idl", "WSTR", &t2.Wstr{Id: 2}, func() staticType { return &t2.Wstr{} },
			ndrcodec.Struct{"id": int32(2), "name": nil}, nil},
		{"narrow string", "t2.idl", "CSTR", &t2.Cstr{Name: "abc"}, func() staticType { return &t2.Cstr{} },
			ndrcodec.Struct{"name": ptr("abc")}, nil},

		// a conformant array behind a pointer: the size word is size_is, the pointer is there if
		// the array is not nil or not empty.
		{"conformant array via pointer", "t2.idl", "CONFPTR", &t2.Confptr{N: 3, Data: []int32{7, 8, 9}}, func() staticType { return &t2.Confptr{} },
			ndrcodec.Struct{"n": int32(3), "data": ptr([]any{int32(7), int32(8), int32(9)})}, nil},
		{"empty array, null pointer", "t2.idl", "CONFPTR", &t2.Confptr{}, func() staticType { return &t2.Confptr{} },
			ndrcodec.Struct{"n": int32(0), "data": nil}, nil},
		{"a short array is padded with zeros", "t2.idl", "CONFPTR", &t2.Confptr{N: 4, Data: []int32{1, 2}}, func() staticType { return &t2.Confptr{} },
			ndrcodec.Struct{"n": int32(4), "data": ptr([]any{int32(1), int32(2)})},
			ndrcodec.Struct{"n": int32(4), "data": ptr([]any{int32(1), int32(2), int32(0), int32(0)})}},
		{"nil array of a non-zero size", "t2.idl", "CONFPTR", &t2.Confptr{N: 2}, func() staticType { return &t2.Confptr{} },
			ndrcodec.Struct{"n": int32(2), "data": nil},
			ndrcodec.Struct{"n": int32(2), "data": ptr([]any{int32(0), int32(0)})}},
		{"a long array is cut at the size", "t2.idl", "CONFPTR", &t2.Confptr{N: 1, Data: []int32{5, 6, 7}}, func() staticType { return &t2.Confptr{} },
			ndrcodec.Struct{"n": int32(1), "data": ptr([]any{int32(5), int32(6), int32(7)})},
			ndrcodec.Struct{"n": int32(1), "data": ptr([]any{int32(5)})}},

		// a conformant struct: the size word comes first, before the alignment gap, and once for
		// the outermost struct.
		{"conformant struct", "t2.idl", "CONFARR", &t2.Confarr{N: 2, Data: []int32{5, 6}}, func() staticType { return &t2.Confarr{} },
			ndrcodec.Struct{"n": int32(2), "data": []any{int32(5), int32(6)}}, nil},
		{"conformant struct in a struct", "t2.idl", "OUTER", &t2.Outer{X: 1, C: &t2.Confarr{N: 2, Data: []int32{5, 6}}}, func() staticType { return &t2.Outer{} },
			ndrcodec.Struct{"x": int32(1), "c": ndrcodec.Struct{"n": int32(2), "data": []any{int32(5), int32(6)}}}, nil},

		// conformant and varying: size, offset, length, the elements that are sent.
		{"conformant varying via pointer", "t3.idl", "CONFVARYPTR", &t3.Confvaryptr{N: 4, M: 2, Data: []int32{1, 2, 3, 4}}, func() staticType { return &t3.Confvaryptr{} },
			ndrcodec.Struct{"n": int32(4), "m": int32(2), "data": ptr([]any{int32(1), int32(2), int32(3), int32(4)})},
			ndrcodec.Struct{"n": int32(4), "m": int32(2), "data": ptr([]any{int32(1), int32(2)})}},
		{"length is cut at the size", "t3.idl", "CONFVARYPTR", &t3.Confvaryptr{N: 2, M: 5, Data: []int32{1, 2}}, func() staticType { return &t3.Confvaryptr{} },
			ndrcodec.Struct{"n": int32(2), "m": int32(5), "data": ptr([]any{int32(1), int32(2)})}, nil},
		{"conformant varying struct", "t3.idl", "CONFVARY", &t3.Confvary{N: 4, M: 2, Data: []int32{7, 8, 9}}, func() staticType { return &t3.Confvary{} },
			ndrcodec.Struct{"n": int32(4), "m": int32(2), "data": []any{int32(7), int32(8), int32(9)}},
			ndrcodec.Struct{"n": int32(4), "m": int32(2), "data": []any{int32(7), int32(8)}}},
		{"conformant varying struct, prepared", "t3.idl", "CONFVARY", &t3.Confvary{Data: []int32{7, 8, 9}}, func() staticType { return &t3.Confvary{} },
			ndrcodec.Struct{"n": int32(0), "m": int32(0), "data": []any{int32(7), int32(8), int32(9)}},
			ndrcodec.Struct{"n": int32(3), "m": int32(3), "data": []any{int32(7), int32(8), int32(9)}}},

		// pointers of the other kinds.
		{"ref pointers", "t4.idl", "REFS", &t4.Refs{R: 5, L: &t4.Leaf{V: 7}}, func() staticType { return &t4.Refs{} },
			ndrcodec.Struct{"r": ptr(int32(5)), "l": ptr(ndrcodec.Struct{"v": int32(7)})}, nil},
		{"full pointers", "t4.idl", "FULLS", &t4.Fulls{Id: 1, P: 5, Q: &t4.Leaf{V: 2}}, func() staticType { return &t4.Fulls{} },
			ndrcodec.Struct{"id": int32(1), "p": ptr(int32(5)), "q": ptr(ndrcodec.Struct{"v": int32(2)})}, nil},

		// enumerations: 32 bits for v1_enum, 16 otherwise.
		{"enums", "t4.idl", "ENUMS", &t4.Enums{E: t4.E1B1, F: t4.E2Y2, S: 3}, func() staticType { return &t4.Enums{} },
			ndrcodec.Struct{"e": uint32(2), "f": uint16(1), "s": int16(3)}, nil},

		// unions: the discriminant is a member, and is written again in front of the arm.
		{"union, primitive arm", "t4.idl", "WITHU", &t4.Withu{Kind: 1, U: &t4.U{Value: &t4.U_A{A: 9}}, Tail: 5}, func() staticType { return &t4.Withu{} },
			ndrcodec.Struct{"kind": int32(1), "u": dunion{int32(1), int32(9)}, "tail": int32(5)}, nil},
		{"union, short arm", "t4.idl", "WITHU", &t4.Withu{Kind: 2, U: &t4.U{Value: &t4.U_B{B: -3}}, Tail: 5}, func() staticType { return &t4.Withu{} },
			ndrcodec.Struct{"kind": int32(2), "u": dunion{int32(2), int16(-3)}, "tail": int32(5)}, nil},
		{"union, struct arm", "t4.idl", "WITHU", &t4.Withu{Kind: 3, U: &t4.U{Value: &t4.U_C{C: &t4.Leaf{V: 4}}}, Tail: 5}, func() staticType { return &t4.Withu{} },
			ndrcodec.Struct{"kind": int32(3), "u": dunion{int32(3), ndrcodec.Struct{"v": int32(4)}}, "tail": int32(5)}, nil},
		{"union, default arm is empty", "t4.idl", "WITHU", &t4.Withu{Kind: 9, U: &t4.U{}, Tail: 5}, func() staticType { return &t4.Withu{} },
			ndrcodec.Struct{"kind": int32(9), "u": dunion{int32(9), nil}, "tail": int32(5)}, nil},
		{"encapsulated union", "t4.idl", "WITHENCU", &t4.Withencu{E: &t4.Encu{K: 2, Value: &t4.Encu_B{B: 6}}}, func() staticType { return &t4.Withencu{} },
			ndrcodec.Struct{"e": dunion{int32(2), int16(6)}}, nil},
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

func TestDifferential(t *testing.T) {
	for _, tc := range cases() {
		t.Run(tc.name, func(t *testing.T) {
			reg := registry(t, tc.idl)
			b := ndrcodec.NewBuilder(reg)
			typ, ok := reg.FindType(tc.idlType)
			if !ok {
				t.Fatalf("no type %s", tc.idlType)
			}
			codec, err := b.Type(typ)
			if err != nil {
				var ue *ndrcodec.UnsupportedError
				if errors.As(err, &ue) {
					t.Skip(err) // the old engine, which is going away, lacks it
				}
				t.Fatal(err)
			}

			want, err := ndr.Marshal(tc.static)
			if err != nil {
				t.Fatal(err)
			}
			got, err := ndr.Marshal(ndrcodec.Marshaler(codec, tc.dynamic))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("the dynamic codec writes different bytes\n got  %x\n want %x", got, want)
			}

			// read the bytes back dynamically: the value, and then the same bytes again.
			var decoded any
			if err := ndr.Unmarshal(want, ndrcodec.Unmarshaler(codec, &decoded)); err != nil {
				t.Fatal(err)
			}
			wantDecoded := tc.dynamic
			if tc.decoded != nil {
				wantDecoded = tc.decoded
			}
			if !reflect.DeepEqual(decoded, wantDecoded) {
				t.Errorf("the dynamic codec reads another value\n got  %#v\n want %#v", decoded, wantDecoded)
			}
			if again, err := ndr.Marshal(ndrcodec.Marshaler(codec, decoded)); err != nil || !bytes.Equal(again, want) {
				t.Errorf("round trip: %x %v", again, err)
			}

			// generated code reads what the dynamic codec wrote.
			fresh := tc.fresh()
			if err := ndr.Unmarshal(got, fresh); err != nil {
				t.Fatalf("generated code cannot read what the dynamic codec wrote: %v", err)
			}
			if back, err := ndr.Marshal(fresh); err != nil || !bytes.Equal(back, want) {
				t.Errorf("static round trip: %x %v", back, err)
			}
		})
	}
}

// The builder says what it cannot do; it must never mis-marshal in silence.
func TestUnsupportedIsReported(t *testing.T) {
	r, _, err := desc.LoadIDL("unsupported.idl", midl.WithoutBuiltins(), midl.WithInclude("testdata"))
	if err != nil {
		t.Fatal(err)
	}
	b := ndrcodec.NewBuilder(r)

	for typeName, what := range map[string]string{
		"VARY":   "varying or string array",
		"UN":     "union",
		"REF":    "[ref] pointer",
		"FIXSTR": "varying or string array",
	} {
		typ, ok := r.FindType(typeName)
		if !ok {
			t.Fatalf("no type %s", typeName)
		}
		_, err := b.Type(typ)
		var ue *ndrcodec.UnsupportedError
		if !errors.As(err, &ue) {
			t.Errorf("%s: want an UnsupportedError, got %v", typeName, err)
			continue
		}
		if !strings.Contains(ue.What, what) || ue.Where == "" {
			t.Errorf("%s: %+v", typeName, ue)
		}
	}
}

func TestWrongValueTypeIsAnError(t *testing.T) {
	reg := registry(t)
	typ, _ := reg.FindType("PRIMS")
	codec, err := ndrcodec.NewBuilder(reg).Type(typ)
	if err != nil {
		t.Fatal(err)
	}
	// an int where the IDL says short: the codec does not convert.
	_, err = ndr.Marshal(ndrcodec.Marshaler[any](codec, ndrcodec.Struct{"s": 5}))
	if err == nil || !strings.Contains(err.Error(), "s:") || !strings.Contains(err.Error(), "int16") {
		t.Errorf("want an error that names the field and the type, got %v", err)
	}
	_, err = ndr.Marshal(ndrcodec.Marshaler[any](codec, ndrcodec.Struct{"c": uint8(1), "s": int16(1)}))
	if err != nil {
		t.Errorf("absent fields are zero values: %v", err)
	}
}
