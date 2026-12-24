package main

import (
	"strings"
	"testing"

	"github.com/oiweiwei/midl-gen-go/codegen/golang"
	"github.com/oiweiwei/midl-gen-go/codegen/golang/emit"
)

func TestGoDCERPCTarget(t *testing.T) {
	files, err := GenFixture(t, emit.TargetGoDCERPC, "fx_fix")
	if err != nil {
		t.Fatal(err)
	}
	v1, server := files["v1.go"], files["server.go"]
	for _, tc := range []struct{ file, text, want string }{
		{"v1.go", v1, `"github.com/oiweiwei/go-dcerpc/ndr"`},
		{"v1.go", v1, `"github.com/oiweiwei/go-dcerpc/call"`},
		{"v1.go", v1, `FxFixSyntaxUUID = wire.MustParseUUID("11111111-0000-0000-0000-000000000010")`},
		{"v1.go", v1, "FxFixSyntaxV1_0 = wire.SyntaxID{IfUUID: FxFixSyntaxUUID, IfVersion: 1, IfVersionMinor: 0}"},
		{"v1.go", v1, "F1(context.Context, *F1Request, ...call.CallOption) (*F1Response, error)"},
		{"v1.go", v1, "Invoker() call.Invoker"},
		{"v1.go", v1, "func NewFxFixClient(ctx context.Context, cc call.Invoker, opts ...call.CallOption) (FxFixClient, error) {"},
		{"v1.go", v1, "c := &call.Call{Interface: FxFixSyntaxV1_0.IfUUID, InterfaceVersion: call.Version(1, 0), OpNum: uint16(op.OpNum())}"},
		{"v1.go", v1, "if err := call.InvokeOperation(ctx, o.cc, c, op); err != nil {"},
		{"v1.go", v1, "return out, &call.ReturnError{OpName: op.OpName(), Value: op.Return}"},
		{"server.go", server, "func NewFxFixServerHandle(o FxFixServer) call.ServerHandle {"},
		{"server.go", server, "func FxFixServerHandle(ctx context.Context, o FxFixServer, opNum int, r ndr.Reader) (ndr.Operation, error) {"},
		{"server.go", server, "return nil, call.ErrNotImplemented"},
	} {
		if !strings.Contains(tc.text, tc.want) {
			t.Errorf("%s: missing %q", tc.file, tc.want)
		}
	}
	for name, text := range files {
		for _, bad := range []string{"go-msrpc", "dcerpc.", "uuid.UUID", "func Register"} {
			if strings.Contains(text, bad) {
				t.Errorf("%s: go-dcerpc output contains %q", name, bad)
			}
		}
	}
	if _, err := GenFixture(t, emit.TargetGoDCERPC, "fx_obj"); err == nil || !strings.Contains(err.Error(), "not supported") {
		t.Errorf("object interface on the go-dcerpc target: %v, want a refusal", err)
	}
	if _, err := golang.New(golang.Options{Target: "nope"}); err == nil {
		t.Error("unknown target accepted")
	}
}
