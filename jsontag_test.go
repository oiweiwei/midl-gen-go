package main

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/oiweiwei/midl-gen-go/codegen/golang"
	"github.com/oiweiwei/midl-gen-go/codegen/golang/emit"
	"github.com/oiweiwei/midl-gen-go/midl"
)

// A field renamed to lower case words is unexported; go vet (structtag) rejects a json
// tag on it, so the go-dcerpc target leaves the tag out (go-msrpc output stays as it was).
func TestUnexportedFieldJSONTag(t *testing.T) {
	dir, err := filepath.Abs("testdata/jsontag")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		target emit.Target
		field  string
		want   string
	}{
		{emit.TargetGoMSRPC, "count", "Count int32 `idl:\"name:count\" json:\"count\"`"},
		{emit.TargetGoMSRPC, "reserved", "sdlength uint32 `idl:\"name:reserved\" json:\"sd_length\"`"},
		{emit.TargetGoDCERPC, "count", "Count int32 `idl:\"name:count\" json:\"count\"`"},
		{emit.TargetGoDCERPC, "reserved", "sdlength uint32 `idl:\"name:reserved\"`"},
	} {
		p, err := golang.New(golang.Options{Session: midl.NewSession(midl.WithInclude(dir)), ImportsPath: "x/", Format: true, Target: tc.target})
		if err != nil {
			t.Fatal(err)
		}
		files, err := p.Gen(context.Background(), filepath.Join(dir, "jt.idl"))
		if err != nil {
			t.Fatal(err)
		}
		re := regexp.MustCompile("(?m)^\\s+(\\w+\\s+\\w+\\s+`idl:\"name:" + tc.field + "\"[^`]*`)")
		var got []string
		for _, f := range files {
			for _, m := range re.FindAllStringSubmatch(string(f.Content), -1) {
				got = append(got, strings.Join(strings.Fields(m[1]), " "))
			}
		}
		if len(got) != 1 || got[0] != tc.want {
			t.Errorf("%s: %s: got %q, want %q", tc.target, tc.field, got, tc.want)
		}
	}
}
