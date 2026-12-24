package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/oiweiwei/midl-gen-go/codegen/golang"
	"github.com/oiweiwei/midl-gen-go/codegen/golang/emit"
	"github.com/oiweiwei/midl-gen-go/midl"
)

// GenFixture generates one interface of testdata/fixes and returns the files by base name.
func GenFixture(t *testing.T, target emit.Target, name string) (map[string]string, error) {
	t.Helper()
	dir, err := filepath.Abs("testdata/fixes")
	if err != nil {
		t.Fatal(err)
	}
	p, err := golang.New(golang.Options{Session: midl.NewSession(midl.WithInclude(dir)), ImportsPath: "x/", Format: true, Target: target})
	if err != nil {
		t.Fatal(err)
	}
	files, err := p.Gen(context.Background(), filepath.Join(dir, name+".idl"))
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, f := range files {
		out[filepath.Base(f.Name)] += string(f.Content)
	}
	return out, nil
}
