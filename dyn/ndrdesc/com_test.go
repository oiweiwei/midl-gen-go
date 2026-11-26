package ndrdesc_test

import (
	"bytes"
	"os"
	"reflect"
	"testing"

	"github.com/oiweiwei/go-msrpc/msrpc/dcom"
	"github.com/oiweiwei/go-msrpc/ndr"
	ndrreflect "github.com/oiweiwei/go-msrpc/ndr/reflect"
	"github.com/oiweiwei/midl-gen-go/desc"
	"github.com/oiweiwei/midl-gen-go/dyn/ndrdesc"
	ifoo "github.com/oiweiwei/midl-gen-go/dyn/ndrdesc/internal/gen/t6/ifoo/v0"
	"github.com/oiweiwei/midl-gen-go/midl"
)

// A COM operation: the registry adds the ORPCTHIS and ORPCTHAT parameters, which the dynamic call
// writes and reads as generated code does. The IDL of go-msrpc (dcom.idl) is needed.
func TestCOMOperation(t *testing.T) {

	idl := "../../../go-msrpc/idl"
	if _, err := os.Stat(idl + "/dcom.idl"); err != nil {
		t.Skip("no go-msrpc checkout next to this one: ", err)
	}

	reg, _, err := desc.LoadIDL("t6.idl", midl.WithInclude("testdata"), midl.WithInclude(idl), midl.WithInclude(idl+"/h"))
	if err != nil {
		t.Fatal(err)
	}
	ifaces := reg.FindInterfaceByName("IFoo")
	if len(ifaces) != 1 {
		t.Fatalf("interfaces IFoo: %d", len(ifaces))
	}
	op, _ := ifaces[0].Operation("Op")
	d, err := ndrdesc.NewBuilder(reg).DescribeOperation(op)
	if err != nil {
		t.Fatal(err)
	}

	if s := (&ifoo.OpRequest{}); d.Num != s.OpNum() || d.Name != s.OpName() {
		t.Errorf("operation %d %q, generated %d %q", d.Num, d.Name, s.OpNum(), s.OpName())
	}

	t.Run("request", func(t *testing.T) {
		want, err := ndr.Marshal(&ifoo.OpRequest{
			This: &dcom.ORPCThis{Version: &dcom.COMVersion{MajorVersion: 5, MinorVersion: 7}, Flags: 0, CID: &dcom.CID{}},
			X:    42,
		})
		if err != nil {
			t.Fatal(err)
		}
		req := toValue(d.Request, Struct{
			"This": Struct{"version": Struct{"MajorVersion": uint16(5), "MinorVersion": uint16(7)}},
			"x":    int32(42),
		}).(*ndrreflect.Struct)
		got, err := ndr.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("different bytes\n got  %x\n want %x", got, want)
		}

		var back ifoo.OpRequest
		if err := ndr.Unmarshal(got, &back); err != nil || back.X != 42 || back.This.Version.MinorVersion != 7 {
			t.Errorf("generated code cannot read it: %v %+v", err, back)
		}
		dyn := ndrreflect.NewCall(d)
		if err := ndr.Unmarshal(want, ndr.UnmarshalNDRFunc(dyn.UnmarshalNDRRequest)); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(dyn.Request(), req) {
			t.Errorf("read another value\n got  %#v\n want %#v", dyn.Request(), req)
		}
	})

	// the extensions of ORPCTHIS: a pointer to an array whose size is an expression over its
	// sibling ((size+1)&~1), of pointers to structs that end with a conformant array of bytes.
	t.Run("request with extensions", func(t *testing.T) {
		want, err := ndr.Marshal(&ifoo.OpRequest{
			This: &dcom.ORPCThis{
				Version: &dcom.COMVersion{MajorVersion: 5, MinorVersion: 7},
				Extensions: &dcom.ORPCExtentArray{Size: 1, Extent: []*dcom.ORPCExtent{
					{Size: 8, Data: []byte{1, 2, 3, 4, 5, 6, 7, 8}}, nil,
				}},
			},
			X: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		bytes8 := []any{uint8(1), uint8(2), uint8(3), uint8(4), uint8(5), uint8(6), uint8(7), uint8(8)}
		req := toValue(d.Request, Struct{
			"This": Struct{
				"version": Struct{"MajorVersion": uint16(5), "MinorVersion": uint16(7)},
				"extensions": ptr(Struct{"size": uint32(1), "extent": ptr([]any{
					ptr(Struct{"size": uint32(8), "data": bytes8}), nil,
				})}),
			},
			"x": int32(1),
		}).(*ndrreflect.Struct)
		got, err := ndr.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("different bytes\n got  %x\n want %x", got, want)
		}
		var back ifoo.OpRequest
		if err := ndr.Unmarshal(got, &back); err != nil || len(back.This.Extensions.Extent) != 2 || back.This.Extensions.Extent[0].Size != 8 {
			t.Errorf("generated code cannot read it: %v", err)
		}
		dyn := ndrreflect.NewCall(d)
		if err := ndr.Unmarshal(want, ndr.UnmarshalNDRFunc(dyn.UnmarshalNDRRequest)); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(dyn.Request(), req) {
			t.Errorf("read another value\n got  %#v\n want %#v", dyn.Request(), req)
		}
	})

	t.Run("response", func(t *testing.T) {
		want, err := ndr.Marshal(&ifoo.OpResponse{That: &dcom.ORPCThat{Flags: 1}, Y: 4, Return: -0x7fffbffb})
		if err != nil {
			t.Fatal(err)
		}
		resp := toValue(d.Response, Struct{
			"That": Struct{"flags": uint32(1)}, "y": int32(4), "Return": int32(-0x7fffbffb),
		}).(*ndrreflect.Struct)
		got, err := ndr.Marshal(resp)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("different bytes\n got  %x\n want %x", got, want)
		}
	})
}
