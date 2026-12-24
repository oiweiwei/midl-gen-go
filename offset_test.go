package main

import (
	"strings"
	"testing"

	"github.com/oiweiwei/midl-gen-go/codegen/golang/emit"
)

// TestVaryingOffset: C706 14.3.3.3, the offset of a varying array is read into its own
// variable, never into the actual-count slot, and a non-zero offset is refused.
func TestVaryingOffset(t *testing.T) {
	for _, target := range emit.Targets {
		files, err := GenFixture(t, target, "fx_fix")
		if err != nil {
			t.Fatalf("%s: %v", target, err)
		}
		v1 := files["v1.go"]
		for _, want := range []string{
			"var _offset uint64\n\t\t\tif err := w.ReadSize(&_offset); err != nil {",
			"if _offset != 0 {\n\t\t\t\treturn fmt.Errorf(\"varying array: non-zero offset %d is not supported\", _offset)",
		} {
			if !strings.Contains(v1, want) {
				t.Errorf("%s: missing %q", target, want)
			}
		}
		if n := strings.Count(v1, "ReadSize(&sizeInfo[sz1]); err != nil {\n\t\t\t\treturn err\n\t\t\t}\n\t\t\tif err := w.ReadSize(&sizeInfo[sz1])"); n != 0 {
			t.Errorf("%s: %d varying arrays still read offset and count into one slot", target, n)
		}
	}
}
