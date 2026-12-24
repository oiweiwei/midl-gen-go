package main

import (
	"strings"
	"testing"

	"github.com/oiweiwei/midl-gen-go/codegen/golang/emit"
)

// TestRangeOnUnmarshal: a received [range] value is checked like the one sent (prepare
// payload), for struct members and operation parameters.
func TestRangeOnUnmarshal(t *testing.T) {
	for _, target := range emit.Targets {
		files, err := GenFixture(t, target, "fx_fix")
		if err != nil {
			t.Fatalf("%s: %v", target, err)
		}
		v1 := files["v1.go"]
		for _, want := range []string{
			"if o.N < int32(1) || o.N > int32(16) {\n\t\treturn fmt.Errorf(\"N is out of range\")",
			"if o.U > uint32(100) {",
			"if o.Count < uint32(1) || o.Count > uint32(500) {\n\t\treturn fmt.Errorf(\"Count is out of range\")\n\t}\n\treturn nil\n}",
		} {
			if !strings.Contains(v1, want) {
				t.Errorf("%s: missing %q", target, want)
			}
		}
		for _, f := range []string{"N", "U", "Count"} {
			if n := strings.Count(v1, `"`+f+` is out of range"`); n != 2 {
				t.Errorf("%s: %s range checks %d, want 2 (prepare, unmarshal)", target, f, n)
			}
		}
	}
}
