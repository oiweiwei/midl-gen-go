package main

import (
	"strings"
	"testing"

	"github.com/oiweiwei/midl-gen-go/codegen/golang/emit"
)

// TestZeroUses3264: a reserved field and the padding of a short fixed array write the
// __int3264 types through ndr.Int3264 / ndr.Uint3264 like a named field, so the wire
// width (4 octets NDR20, 8 octets NDR64) matches the decoder (EXCEPINFO pvReserved).
func TestZeroUses3264(t *testing.T) {
	for _, target := range []emit.Target{emit.TargetGoMSRPC} {
		files, err := GenFixture(t, target, "fx_zero")
		if err != nil {
			t.Fatalf("%s: %v", target, err)
		}
		v1 := files["v1.go"]
		for _, want := range []string{
			"// reserved Reserved\n\tif err := w.WriteData(ndr.Uint3264(0)); err != nil {",
			"// reserved Reserved1\n\tif err := w.WriteData(ndr.Int3264(0)); err != nil {",
			"uint64(i1) < 4; i1++ {\n\t\tif err := w.WriteData(ndr.Uint3264(0)); err != nil {",
			"// reserved Reserved2\n\tif err := w.WriteData(int32(0)); err != nil {",
			"uint64(i1) < 2; i1++ {\n\t\tif err := w.WriteData(int32(0)); err != nil {",
		} {
			if !strings.Contains(v1, want) {
				t.Errorf("%s: missing %q", target, want)
			}
		}
		if strings.Contains(v1, "w.WriteData(uint64(0))") || strings.Contains(v1, "w.WriteData(int64(0))") || strings.Contains(v1, "w.WriteData(false)") {
			t.Errorf("%s: plain 64-bit zero written for an __int3264", target)
		}
	}
}

// TestTypedPrimitives: --target go-dcerpc writes primitives, enums, reserved fields and union
// switches through the typed ndr methods; go-msrpc keeps WriteData / ReadData / WriteEnum / ReadEnum.
func TestTypedPrimitives(t *testing.T) {
	files, err := GenFixture(t, emit.TargetGoDCERPC, "fx_prim")
	if err != nil {
		t.Fatal(err)
	}
	v1 := files["v1.go"]
	for _, want := range []string{
		"w.WriteBool(o.Bo)", "w.ReadBool(&o.Bo)", "w.WriteInt8(o.S8)", "w.WriteUint8(o.C)", "w.WriteUint16(o.Wc)",
		"w.WriteInt16(o.S16)", "w.WriteUint32(o.U32)", "w.ReadInt64(&o.S64)", "w.WriteFloat32(o.F32)", "w.ReadFloat64(&o.F64)",
		"w.WriteInt3264(o.P32)", "w.ReadUint3264(&o.Up32)", "w.WriteEnum16(uint16(o.E16))", "w.ReadEnum16((*uint16)(&o.E16))",
		"w.WriteEnum32(uint32(o.E32))", "w.ReadEnum32((*uint32)(&o.E32))",
		"// reserved Reserved\n\tif err := w.WriteInt32(0); err != nil {",
		"// reserved Reserved1\n\tif err := w.WriteEnum16(0); err != nil {",
		"// reserved Reserved2\n\tif err := w.WriteBool(false); err != nil {",
		"// reserved Reserved3\n\tif err := w.WriteUint3264(0); err != nil {",
		"w.WriteEnum16(uint16(o.Sw))", "w.ReadEnum16((*uint16)(&o.Sw))",
	} {
		if !strings.Contains(v1, want) {
			t.Errorf("go-dcerpc: missing %q", want)
		}
	}
	for _, not := range []string{"w.WriteData(", "w.ReadData(", "w.WriteEnum(", "w.ReadEnum("} {
		if strings.Contains(v1, not) {
			t.Errorf("go-dcerpc: untyped %q left", not)
		}
	}
	files, err = GenFixture(t, emit.TargetGoMSRPC, "fx_prim")
	if err != nil {
		t.Fatal(err)
	}
	for _, not := range []string{"w.WriteUint32(", "w.WriteEnum16(", "w.ReadBool("} {
		if strings.Contains(files["v1.go"], not) {
			t.Errorf("go-msrpc: typed %q emitted", not)
		}
	}
}

// TestZeroEnumWriteEnum: the zero fill of an enum array (fixed padding, conformant tail) goes
// through WriteEnum on both targets, so NDR64 writes 4 octets per element like Windows
// (EXP-MIDL-007); [v1_enum] stays a uint32 zero (4 octets in NDR20 and NDR64).
func TestZeroEnumWriteEnum(t *testing.T) {
	for _, tc := range []struct {
		target emit.Target
		want   []string
		not    []string
	}{
		{emit.TargetGoMSRPC, []string{"w.WriteEnum(uint16(0))", "w.WriteEnum(uint32(0))"}, []string{"w.WriteData(uint16(0))", "w.WriteData(uint32(0))"}},
		{emit.TargetGoDCERPC, []string{"w.WriteEnum16(0)", "w.WriteEnum32(0)"}, []string{"w.WriteData(uint16(0))", "w.WriteEnum(uint16(0))"}},
	} {
		files, err := GenFixture(t, tc.target, "fx_zeroenum")
		if err != nil {
			t.Fatalf("%s: %v", tc.target, err)
		}
		v1 := files["v1.go"]
		for _, want := range tc.want {
			if !strings.Contains(v1, want) {
				t.Errorf("%s: missing %q", tc.target, want)
			}
		}
		for _, not := range tc.not {
			if strings.Contains(v1, not) {
				t.Errorf("%s: unexpected %q", tc.target, not)
			}
		}
	}
}
