package main

import (
	"context"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oiweiwei/midl-gen-go/codegen/golang"
	"github.com/oiweiwei/midl-gen-go/midl"
)

// A fixed [string] and a fixed array with length_is are varying: a varying string / array (C706, Varying Strings): its offset and count are written
// wherever the array is in the struct; they used to be written only if it was the last member.
func TestFixedStringWritesItsSizeWordsAnywhere(t *testing.T) {

	dir := t.TempDir()
	idl := `[uuid(aaaaaaaa-0000-0000-0000-0000000000f1), version(1.0)]
interface fs
{
    typedef struct { [string] wchar_t first[4]; short s; [string] char last[8]; } FS;
    typedef struct { long m; [length_is(m)] long data[4]; long tail; } FV;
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
	for _, want := range []string{
		"dimLength1 := ndr.UTF16NLen(o.First)",
		"dimLength1 := ndr.CharNLen(o.Last)",
		// a fixed array with length_is is varying: the length is cut at the size, offset and length are written.
		"dimLength1 := uint64(o.M)\n\tif dimLength1 > 4 {",
	} {
		if !strings.Contains(src.String(), want) {
			t.Errorf("missing %q:\n%s", want, src.String())
		}
	}
}

// Several fixed [string] members in one struct (rsmp.idl: szSerialNumber, szRevision, szDeviceName, as the Windows MIDL
// compiles it: one FC_BOGUS_STRUCT with an FC_WSTRING embedded complex per member) are emitted into one MarshalNDR
// and UnmarshalNDR body: each member must declare its size information (sizeInfo, dimLength1) in its own scope.
func TestSeveralFixedStringsDeclareInOwnScope(t *testing.T) {

	dir := t.TempDir()
	idl := `[uuid(aaaaaaaa-0000-0000-0000-0000000000f2), version(1.0)]
interface fs2
{
    typedef struct { long id; [string] wchar_t a[32]; [string] wchar_t b[32]; [string] char c[64]; long tail; } FS2;
    typedef struct { [string] wchar_t only[8]; long tail; } FS1;
    void Ping([in] handle_t h, [in] FS2 *p, [in] FS1 *q);
}
`
	if err := os.WriteFile(filepath.Join(dir, "fs2.idl"), []byte(idl), 0o644); err != nil {
		t.Fatal(err)
	}
	g, err := golang.New(golang.Options{Session: midl.NewSession(midl.WithInclude(dir)), ImportsPath: "x/", Format: true})
	if err != nil {
		t.Fatal(err)
	}
	files, err := g.Gen(context.Background(), filepath.Join(dir, "fs2.idl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if !strings.HasSuffix(f.Path(), ".go") {
			continue
		}
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, f.Path(), f.Content, 0)
		if err != nil {
			t.Fatalf("%s: %v", f.Path(), err)
		}
		// the imports are not resolved: only the redeclarations are of interest.
		conf := types.Config{
			Importer: importer.Default(),
			Error: func(err error) {
				msg := err.Error()
				if strings.Contains(msg, "no new variables") || strings.Contains(msg, "redeclared") {
					t.Errorf("%s: %s", f.Path(), msg)
				}
			},
		}
		_, _ = conf.Check("v1", fset, []*ast.File{file}, nil)
	}
}
