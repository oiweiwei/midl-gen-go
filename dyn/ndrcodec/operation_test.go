package ndrcodec_test

import (
	"bytes"
	"reflect"
	"testing"

	"github.com/oiweiwei/go-msrpc/ndr"
	ndrreflect "github.com/oiweiwei/go-msrpc/ndr/reflect"
	"github.com/oiweiwei/midl-gen-go/dyn/ndrcodec"
	t5 "github.com/oiweiwei/midl-gen-go/dyn/ndrcodec/internal/gen/t5/t5/v1"
)

// An operation: the request and the response messages of the dynamic call are written as the
// generated ones, and generated code reads them.
func TestOperation(t *testing.T) {

	reg := registry(t, "t5.idl")
	ifaces := reg.FindInterfaceByName("t5")
	if len(ifaces) != 1 {
		t.Fatalf("interfaces t5: %d", len(ifaces))
	}
	op, ok := ifaces[0].Operation("Op")
	if !ok {
		t.Fatal("no operation Op")
	}
	d, err := ndrcodec.NewBuilder(reg).DescribeOperation(op)
	if err != nil {
		t.Fatal(err)
	}
	if d.Num != 0 {
		t.Errorf("opnum %d", d.Num)
	}

	call := ndrreflect.NewCall(d)
	var _ ndr.Operation = call

	t.Run("request", func(t *testing.T) {

		static := &t5.OpRequest{X: 1, Name: "hi", L: &t5.Leaf{V: 2}, N: 2, Data: []int32{5, 6}}
		want, err := ndr.Marshal(static)
		if err != nil {
			t.Fatal(err)
		}

		req := toValue(d.Request, ndrcodec.Struct{
			"x": int32(1), "name": "hi", "l": ndrcodec.Struct{"v": int32(2)},
			"n": int32(0), "data": []any{int32(5), int32(6)}, // n is prepared from the length
		}).(*ndrreflect.Struct)
		got, err := ndr.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("different bytes\n got  %x\n want %x", got, want)
		}

		// read by the call, as a server does.
		if err := ndr.Unmarshal(want, ndr.UnmarshalNDRFunc(call.UnmarshalNDRRequest)); err != nil {
			t.Fatal(err)
		}
		if n, _ := ndrreflect.Get[int32](call.Request(), "n"); n != 2 {
			t.Errorf("n = %d", n)
		}
		if data, _ := ndrreflect.Get[[]any](call.Request(), "data"); !reflect.DeepEqual(data, []any{int32(5), int32(6)}) {
			t.Errorf("data = %v", data)
		}

		// and generated code reads what the call writes.
		var back t5.OpRequest
		if err := ndr.Unmarshal(got, &back); err != nil || back.Name != "hi" || back.N != 2 || len(back.Data) != 2 {
			t.Errorf("%v %+v", err, back)
		}
	})

	t.Run("response", func(t *testing.T) {

		static := &t5.OpResponse{Y: 3, L: &t5.Leaf{V: 4}, Out: &t5.Leaf{V: 5}, Return: 9}
		want, err := ndr.Marshal(static)
		if err != nil {
			t.Fatal(err)
		}

		resp := toValue(d.Response, ndrcodec.Struct{
			"y": int32(3), "l": ndrcodec.Struct{"v": int32(4)}, "out": ptr(ndrcodec.Struct{"v": int32(5)}), "Return": int32(9),
		}).(*ndrreflect.Struct)
		got, err := ndr.Marshal(resp)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, want) {
			t.Fatalf("different bytes\n got  %x\n want %x", got, want)
		}

		back := ndrreflect.NewCall(d)
		if err := ndr.Unmarshal(want, ndr.UnmarshalNDRFunc(back.UnmarshalNDRResponse)); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(back.Response(), resp) {
			t.Errorf("read another value\n got  %#v\n want %#v", back.Response(), resp)
		}
	})
}
