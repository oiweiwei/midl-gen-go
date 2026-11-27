package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oiweiwei/midl-gen-go/codegen/golang"
	"github.com/oiweiwei/midl-gen-go/midl"
)

// A fixed [string] is a varying string (C706, Varying Strings): its offset and count are written
// wherever the array is in the struct; they used to be written only if it was the last member.
func TestFixedStringWritesItsSizeWordsAnywhere(t *testing.T) {

	dir := t.TempDir()
	idl := `[uuid(aaaaaaaa-0000-0000-0000-0000000000f1), version(1.0)]
interface fs
{
    typedef struct { [string] wchar_t first[4]; short s; [string] char last[8]; } FS;
    void Ping([in] handle_t h, [in] long x);
}
`
	if err := os.WriteFile(filepath.Join(dir, "fs.idl"), []byte(idl), 0o644); err != nil {
		t.Fatal(err)
	}
	g, err := golang.New(golang.Options{Session: midl.NewSession(midl.WithInclude(dir)), ImportsPath: "x/", Format: true})
	if err != nil {
		t.Fatal(err)
	}
	files, err := g.Gen(context.Background(), filepath.Join(dir, "fs.idl"))
	if err != nil {
		t.Fatal(err)
	}
	var src strings.Builder
	for _, f := range files {
		src.Write(f.Content)
	}
	for _, want := range []string{"dimLength1 := ndr.UTF16NLen(o.First)", "dimLength1 := ndr.CharNLen(o.Last)"} {
		if !strings.Contains(src.String(), want) {
			t.Errorf("missing %q:\n%s", want, src.String())
		}
	}
}
