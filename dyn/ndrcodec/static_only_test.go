package ndrcodec_test

import (
	"testing"

	"github.com/oiweiwei/go-msrpc/ndr"
	t2 "github.com/oiweiwei/midl-gen-go/dyn/ndrcodec/internal/gen/t2/t2/v1"
)

// Generated code alone: marshal an Outer (a struct that ends with a conformant struct) and read
// it back into a fresh value.
func TestStaticOuterRoundTrip(t *testing.T) {
	b, err := ndr.Marshal(&t2.Outer{X: 1, C: &t2.Confarr{N: 2, Data: []int32{5, 6}}})
	if err != nil {
		t.Fatal(err)
	}
	var out t2.Outer
	if err := ndr.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.X != 1 || out.C == nil || len(out.C.Data) != 2 || out.C.Data[1] != 6 {
		t.Errorf("%+v %+v", out, out.C)
	}
}
