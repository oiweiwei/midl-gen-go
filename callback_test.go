package main

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/oiweiwei/midl-gen-go/codegen/golang"
	"github.com/oiweiwei/midl-gen-go/midl"
)

func TestCallbackEmission(t *testing.T) {
	dir, err := filepath.Abs("testdata/callback")
	if err != nil {
		t.Fatal(err)
	}
	opNum := regexp.MustCompile(`(?s)func \(o \*(\w+)Request\) OpNum\(\) int \{ return (\d+) \}`)

	for name, iface := range map[string]string{"cbtest": "Cbtest", "cbtest2": "Cbtest2"} {
		p, err := golang.New(golang.Options{Session: midl.NewSession(midl.WithInclude(dir)), ImportsPath: "x/", Format: true})
		if err != nil {
			t.Fatal(err)
		}
		files, err := p.Gen(context.Background(), filepath.Join(dir, name+".idl"))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var types, server, client string
		for _, f := range files {
			switch filepath.Base(f.Name) {
			case "server.go":
				server = string(f.Content)
			case "v1.go":
				types = string(f.Content)
			case "client.go":
				client = string(f.Content)
			}
		}

		nums := map[string]string{}
		for _, m := range opNum.FindAllStringSubmatch(types, -1) {
			nums[m[1]] = m[2]
		}
		if nums["Normal"] != "0" || nums["Notify"] != "0" {
			t.Errorf("%s: normal and callback opnums are separate sequences from 0, got %v", name, nums)
		}

		for _, want := range []string{
			"type " + iface + "CallbackServer interface",
			"func Register" + iface + "CallbackServer(",
			"func New" + iface + "CallbackServerHandle(",
			"type Unimplemented" + iface + "CallbackServer struct",
			"Notify(context.Context, *NotifyRequest) (*NotifyResponse, error)",
		} {
			if !strings.Contains(server, want) {
				t.Errorf("%s: server.go misses %q", name, want)
			}
		}
		if i := strings.Index(server, "type "+iface+"Server interface"); i < 0 || strings.Contains(server[i:i+strings.Index(server[i:], "}")], "Notify(") {
			t.Errorf("%s: the callback must not be on the normal server interface", name)
		}
		if strings.Contains(client, "Notify(") {
			t.Errorf("%s: the callback must not be on the client", name)
		}
		if strings.Contains(server, "CallbackClient") {
			t.Errorf("%s: the go-msrpc target has no callback client", name)
		}
	}
}

// On the go-dcerpc target the server side gets a callback client over call.CallbackOperation.
func TestCallbackClientGoDCERPC(t *testing.T) {
	dir, err := filepath.Abs("testdata/callback")
	if err != nil {
		t.Fatal(err)
	}
	p, err := golang.New(golang.Options{Session: midl.NewSession(midl.WithInclude(dir)), ImportsPath: "x/", Format: true, Target: "go-dcerpc"})
	if err != nil {
		t.Fatal(err)
	}
	files, err := p.Gen(context.Background(), filepath.Join(dir, "cbtest.idl"))
	if err != nil {
		t.Fatal(err)
	}
	var server string
	for _, f := range files {
		if filepath.Base(f.Name) == "server.go" {
			server = string(f.Content)
		}
	}
	for _, want := range []string{
		"type CbtestCallbackClient interface",
		"func NewCbtestCallbackClient(sc *call.ServerCall) CbtestCallbackClient",
		"call.CallbackOperation(ctx, o.sc, op)",
		"Notify(ctx context.Context, in *NotifyRequest) (*NotifyResponse, error)",
	} {
		if !strings.Contains(server, want) {
			t.Errorf("server.go misses %q", want)
		}
	}
}
