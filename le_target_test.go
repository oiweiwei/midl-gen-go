package main

import (
	"strings"
	"testing"

	"github.com/oiweiwei/midl-gen-go/codegen/golang/emit"
)

// format(little_endian) (U3): the marked struct and union code themselves little-endian on the
// go-dcerpc target; the go-msrpc target output does not change.
func TestFormatLittleEndian(t *testing.T) {
	const scope = "defer w.SetDataRepresentation(w.SetDataRepresentation(ndr.DefaultDataRepresentation))"
	files, err := GenFixture(t, emit.TargetGoDCERPC, "fx_le")
	if err != nil {
		t.Fatal(err)
	}
	v1 := files["v1.go"]
	for _, tc := range []struct {
		method string
		want   bool
	}{
		{"func (o *LeBound) MarshalNDR(", true},
		{"func (o *LeBound) UnmarshalNDR(", true},
		{"func (o *LeUnion) MarshalUnionNDR(", true},
		{"func (o *LeUnion) UnmarshalUnionNDR(", true},
		{"func (o *Mixed) MarshalNDR(", false},
		{"func (o *Mixed) UnmarshalNDR(", false},
	} {
		i := strings.Index(v1, tc.method)
		if i < 0 {
			t.Fatalf("missing %s", tc.method)
		}
		body := v1[i:]
		body = body[:strings.Index(body, "\n}\n")]
		if got := strings.Contains(body, scope); got != tc.want {
			t.Errorf("%s: scope %v, want %v", tc.method, got, tc.want)
		}
	}
	ms, err := GenFixture(t, emit.TargetGoMSRPC, "fx_le")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ms["v1.go"], "SetDataRepresentation") {
		t.Error("go-msrpc target emits SetDataRepresentation (its ndr has none)")
	}
}

// TestLittleEndianFieldScope: format(little_endian) on a member wraps only that member (and its
// deferred referent) in a little-endian scope, on a union arm the arm and its referent id; go-msrpc
// output carries no scope. A type-level mark is not copied onto the members of that type
// (bound, u of MIXED): it stays one scope in the type's own methods.
func TestLittleEndianFieldScope(t *testing.T) {
	files, err := GenFixture(t, emit.TargetGoDCERPC, "fx_le")
	if err != nil {
		t.Fatal(err)
	}
	v1 := files["v1.go"]
	for _, want := range []string{
		"// format(little_endian) clSize: little-endian whatever the data representation of the PDU.\n\tif err := func() error {\n\t\tdefer w.SetDataRepresentation(w.SetDataRepresentation(ndr.DefaultDataRepresentation))\n\t\tif err := w.WriteUint32(o.ClSize); err != nil {",
		"\t\t\t\t// format(little_endian) pTail: little-endian whatever the data representation of the PDU.\n\t\t\t\tdefer w.SetDataRepresentation(",
		"func (o *VarUnion_Le) MarshalNDR(ctx context.Context, w ndr.Writer) error {\n\t// format(little_endian) le:",
		"func (o *VarUnion_Le) UnmarshalNDR(ctx context.Context, w ndr.Reader) error {\n\t// format(little_endian) le:",
	} {
		if !strings.Contains(v1, want) {
			t.Errorf("go-dcerpc: missing %q", want)
		}
	}
	for _, not := range []string{"format(little_endian) varUnion", "format(little_endian) beTail", "format(little_endian) be:", "format(little_endian) bound", "format(little_endian) u:"} {
		if strings.Contains(v1, not) {
			t.Errorf("go-dcerpc: unmarked member scoped: %q", not)
		}
	}
	files, err = GenFixture(t, emit.TargetGoMSRPC, "fx_le")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(files["v1.go"], "SetDataRepresentation") {
		t.Error("go-msrpc: SetDataRepresentation emitted")
	}
}
