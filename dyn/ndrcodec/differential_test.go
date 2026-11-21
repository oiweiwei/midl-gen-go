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
	"github.com/oiweiwei/midl-gen-go/midl"
)

// The dynamic codec must write the bytes generated code writes, and read them back.
// Each case describes one value twice: as the generated static type and as a dynamic
// value of the IDL type.

func ptr(v any) *any { return &v }

type staticType interface {
	ndr.Marshaler
	ndr.Unmarshaler
}

type diffCase struct {
	name    string
	idlType string
	static  staticType        // the value as generated code has it
	fresh   func() staticType // an empty static value to decode into
	dynamic any               // the value as the dynamic codec has it
}

func cases() []diffCase {
	return []diffCase{
		{
			"primitives", "PRIMS",
			&t1.Prims{C: 0x11, S: -2, L: 0x01020304, H: -5, F: 1.5, D: 2.25},
			func() staticType { return &t1.Prims{} },
			ndrcodec.Struct{"c": uint8(0x11), "s": int16(-2), "l": int32(0x01020304), "h": int64(-5), "f": float32(1.5), "d": 2.25},
		},
		{
			"fixed arrays", "FIXED",
			&t1.Fixed{A: []int32{1, 2, 3}, B: []int16{-1, 7}},
			func() staticType { return &t1.Fixed{} },
			ndrcodec.Struct{"a": []any{int32(1), int32(2), int32(3)}, "b": []any{int16(-1), int16(7)}},
		},
		{
			"nested struct", "NESTED",
			&t1.Nested{X: 9, P: &t1.Prims{C: 1, S: 2, L: 3, H: 4, F: 5, D: 6}},
			func() staticType { return &t1.Nested{} },
			ndrcodec.Struct{"x": int32(9), "p": ndrcodec.Struct{"c": uint8(1), "s": int16(2), "l": int32(3), "h": int64(4), "f": float32(5), "d": 6.0}},
		},
		{
			"alignment padding", "PADDED",
			&t1.Padded{C: 7, H: 0x1122334455667788},
			func() staticType { return &t1.Padded{} },
			ndrcodec.Struct{"c": uint8(7), "h": int64(0x1122334455667788)},
		},
		{
			"unique pointers, present", "WITHPTR",
			&t1.Withptr{Id: 1, Leaf: &t1.Leaf{V: 9}, Num: 5},
			func() staticType { return &t1.Withptr{} },
			ndrcodec.Struct{"id": int32(1), "leaf": ptr(ndrcodec.Struct{"v": int32(9)}), "num": ptr(int32(5))},
		},
		{
			"unique pointers, null", "WITHPTR",
			&t1.Withptr{Id: 2, NullMask: t1.WithptrNullMaskNum},
			func() staticType { return &t1.Withptr{} },
			ndrcodec.Struct{"id": int32(2), "leaf": nil, "num": nil},
		},
		{
			"array of structs", "STRUCTARR",
			&t1.Structarr{A: []*t1.Leaf{{V: 1}, {V: 2}}, Tail: 3},
			func() staticType { return &t1.Structarr{} },
			ndrcodec.Struct{"a": []any{ndrcodec.Struct{"v": int32(1)}, ndrcodec.Struct{"v": int32(2)}}, "tail": int16(3)},
		},
	}
}

func registry(t *testing.T) *desc.Registry {
	t.Helper()
	r, _, err := desc.LoadIDL("t1.idl", midl.WithoutBuiltins(), midl.WithInclude("testdata"))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestDifferential(t *testing.T) {
	reg := registry(t)
	b := ndrcodec.NewBuilder(reg)

	for _, tc := range cases() {
		t.Run(tc.name, func(t *testing.T) {
			typ, ok := reg.FindType(tc.idlType)
			if !ok {
				t.Fatalf("no type %s", tc.idlType)
			}
			codec, err := b.Type(typ)
			if err != nil {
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
			if !reflect.DeepEqual(decoded, tc.dynamic) {
				t.Errorf("the dynamic codec reads another value\n got  %#v\n want %#v", decoded, tc.dynamic)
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
		"CONF": "conformant",
		"UN":   "union",
		"REF":  "[ref] pointer",
		"STR":  "conformant, varying or string array",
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
