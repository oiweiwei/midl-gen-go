package desc_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/oiweiwei/midl-gen-go/desc"
	"github.com/oiweiwei/midl-gen-go/midl"
	"github.com/oiweiwei/midl-gen-go/midl/uuid"
)

const commonIDL = `
[uuid(11111111-1111-1111-1111-111111111111), version(1.0)]
interface common
{
    typedef enum { RED = 0, GREEN = 5 } COLOR;
    typedef struct _POINT { long x; long y; } POINT;
    typedef struct _Q { long z; } Q, *PQ;
}
`

const svcIDL = `
import "common.idl";

[uuid(22222222-2222-2222-2222-222222222222), version(2.3), pointer_default(ptr)]
interface svc
{
    typedef [switch_type(long)] union { [case(1)] long a; [case(2)] COLOR c; [default] ; } U;

    typedef struct {
        long n;
        [size_is(n)] long *data;
        POINT p;
        [string] wchar_t *name;
        struct { long a; long b; } inner;
        long sw;
        [switch_is(sw)] U u;
        long *plain;
    } REC;

    long Op1([in] handle_t h, [in] long a, [in, out] POINT *p, [out] long *r);
    void Op2([in] REC *rec);
}
`

func load(t *testing.T) (*desc.Registry, *desc.File) {
	t.Helper()
	dir := t.TempDir()
	for name, src := range map[string]string{"common.idl": commonIDL, "svc.idl": svcIDL} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r, f, err := desc.LoadIDL("svc.idl", midl.WithoutBuiltins(), midl.WithInclude(dir))
	if err != nil {
		t.Fatal(err)
	}
	return r, f
}

func fieldNames(fs []*desc.Field) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Name)
	}
	return out
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestFilesAndImports(t *testing.T) {
	r, f := load(t)

	files := r.Files()
	if len(files) != 2 || filepath.Base(files[0].Path) != "common.idl" || files[1] != f {
		t.Fatalf("an imported file must come first: %v", files)
	}
	if len(f.Imports) != 1 || f.Imports[0] != files[0] {
		t.Errorf("imports: %v", f.Imports)
	}
	if again, err := r.Load("svc.idl"); err != nil || again != f {
		t.Errorf("loading a file again must return its descriptor: %v %v", again, err)
	}
}

func TestInterface(t *testing.T) {
	r, f := load(t)

	if len(f.Interfaces) != 1 {
		t.Fatalf("interfaces: %d", len(f.Interfaces))
	}
	i := f.Interfaces[0]
	if i.Name != "svc" || !i.HasUUID || i.Version != (desc.Version{Major: 2, Minor: 3}) || i.PointerDefault != midl.PointerTypePtr {
		t.Errorf("interface: %+v", i)
	}
	if i.UUID.String() != "22222222-2222-2222-2222-222222222222" {
		t.Errorf("uuid %s", i.UUID.String())
	}
	if i.IsObject {
		t.Error("not a COM interface")
	}

	id := *uuid.MustParse("22222222-2222-2222-2222-222222222222")
	if got, ok := r.FindInterface(id, 2, 3); !ok || got != i {
		t.Errorf("FindInterface: %v %v", got, ok)
	}
	if _, ok := r.FindInterface(id, 2, 4); ok {
		t.Error("another version is another interface")
	}
	if got := r.FindInterfaceByName("svc"); len(got) != 1 || got[0] != i {
		t.Errorf("FindInterfaceByName: %v", got)
	}

	if len(i.Operations) != 2 || i.Operations[0].Name != "Op1" || i.Operations[0].Num != 0 || i.Operations[1].Num != 1 {
		t.Fatalf("operations: %+v", i.Operations)
	}
	if op, ok := i.OperationByNum(1); !ok || op.Name != "Op2" {
		t.Errorf("OperationByNum: %v", op)
	}
}

func TestMessages(t *testing.T) {
	_, f := load(t)
	op1, _ := f.Interfaces[0].Operation("Op1")
	op2, _ := f.Interfaces[0].Operation("Op2")

	// all parameters as declared, the binding handle flagged.
	if len(op1.Params) != 4 || !op1.Params[0].IsHandle || op1.Params[1].IsHandle {
		t.Fatalf("params: %+v", op1.Params)
	}
	if op1.Return == nil || op1.Return.Name != desc.ReturnName || !op1.Return.Out || op1.Return.In {
		t.Errorf("return: %+v", op1.Return)
	}
	if op2.Return != nil {
		t.Error("void has no return value")
	}

	// the request has the in parameters, the response the out ones and the return value;
	// the binding handle is on the wire in neither.
	if got := fieldNames(op1.Request().Fields); !eq(got, []string{"a", "p"}) {
		t.Errorf("request: %v", got)
	}
	if got := fieldNames(op1.Response().Fields); !eq(got, []string{"p", "r", "Return"}) {
		t.Errorf("response: %v", got)
	}
	if got := fieldNames(op2.Response().Fields); len(got) != 0 {
		t.Errorf("a void operation with no out parameters has an empty response: %v", got)
	}
	if op1.Request().Operation != op1 || !op1.Response().Response || op1.Request().Response {
		t.Error("message back references")
	}

	p, ok := op1.Request().Field("p")
	if !ok || p.Message != op1.Request() || p.Param != op1.Params[2] || p.Position != 1 {
		t.Errorf("field p: %+v", p)
	}
}

func TestTypes(t *testing.T) {
	r, f := load(t)

	point, ok := r.FindType("POINT")
	if !ok || point.Kind != desc.KindStruct || !eq(fieldNames(point.Fields), []string{"x", "y"}) {
		t.Fatalf("POINT: %+v", point)
	}
	if point.Tag != "_POINT" || point.File == f {
		t.Errorf("POINT is declared in common.idl with the tag _POINT: %+v", point)
	}

	// the typedef names the type; the tag finds it too; a typedef of a pointer to it does not.
	if point.Name != "POINT" {
		t.Errorf("the name of the type is its typedef, got %q", point.Name)
	}
	if byTag, ok := r.FindType("_POINT"); !ok || byTag != point {
		t.Errorf("FindType by tag: %v", byTag)
	}
	q, ok := r.FindType("Q")
	if !ok || q.Name != "Q" || q.Tag != "_Q" {
		t.Errorf("Q: %+v", q)
	}
	if pq, ok := r.FindType("PQ"); ok {
		t.Errorf("PQ is a pointer to Q, not Q: %+v", pq)
	}

	color, ok := r.FindType("COLOR")
	if !ok || color.Kind != desc.KindEnum || len(color.Elements) != 2 || color.Elements[1].Name != "GREEN" || color.Elements[1].Value != 5 {
		t.Fatalf("COLOR: %+v", color)
	}

	u, ok := r.FindType("U")
	if !ok || u.Kind != desc.KindUnion || u.Switch != nil || len(u.Cases) != 3 {
		t.Fatalf("U: %+v", u)
	}
	if !u.Cases[2].Default || len(u.Cases[0].Labels) != 1 || u.Cases[0].Arms[0].Name != "a" {
		t.Errorf("union cases: %+v", u.Cases)
	}

	// REC is anonymous in the IDL apart from its typedef.
	rec, ok := r.FindType("REC")
	if !ok || rec.Interface != f.Interfaces[0] {
		t.Fatalf("REC: %+v", rec)
	}
	if got, _ := rec.Field("n"); got == nil || got.Owner != rec {
		t.Errorf("field n: %+v", got)
	}
}

func TestChainsAndTypeOf(t *testing.T) {
	r, _ := load(t)
	rec, _ := r.FindType("REC")

	kind := func(name string) []midl.Kind {
		f, ok := rec.Field(name)
		if !ok {
			t.Fatalf("no field %s", name)
		}
		var ks []midl.Kind
		for c := f.Cursor(); c != nil; c = c.Next() {
			ks = append(ks, c.Kind())
		}
		return ks
	}

	// a pointer with size_is is an array behind the pointer.
	if got := kind("data"); len(got) != 3 || got[0] != midl.TypePointer || got[1] != midl.TypeArray {
		t.Errorf("data: %v", got)
	}
	// a [string] wchar_t * is a pointer to an array of characters.
	if got := kind("name"); len(got) != 3 || got[0] != midl.TypePointer || got[1] != midl.TypeArray || got[2] != midl.TypeWChar {
		t.Errorf("name: %v", got)
	}

	// a node of the chain leads to the named type.
	p, _ := rec.Field("p")
	point, _ := r.FindType("POINT")
	if got := r.TypeOf(p.Cursor().Type()); got != point {
		t.Errorf("TypeOf(p) = %v, want POINT", got)
	}
	u, _ := rec.Field("u")
	if got := r.TypeOf(u.Cursor().Type()); got == nil || got.Name != "U" {
		t.Errorf("TypeOf(u) = %v", got)
	}
	if got := r.TypeOf(&midl.Type{Kind: midl.TypeInt32}); got != nil {
		t.Errorf("a primitive has no named type: %v", got)
	}

	// the struct declared inline in a field is registered, nameless, in the scope of REC.
	inner, _ := rec.Field("inner")
	it := r.TypeOf(inner.Cursor().Type())
	if it == nil || it.Name != "" || it.Kind != desc.KindStruct || !eq(fieldNames(it.Fields), []string{"a", "b"}) || it.Interface != rec.Interface {
		t.Errorf("inline struct: %+v", it)
	}
}

func TestSites(t *testing.T) {
	r, f := load(t)
	rec, _ := r.FindType("REC")
	op1, _ := f.Interfaces[0].Operation("Op1")

	// the pointer_default of the interface applies to the members of its types ...
	plain, _ := rec.Field("plain")
	s := plain.Site()
	if s.Operation || s.PointerDefault != midl.PointerTypePtr {
		t.Errorf("struct field site: %+v", s)
	}
	if !s.IsFullPointer(plain.Cursor()) {
		t.Error("an unannotated pointer in an interface with pointer_default(ptr) is a full pointer")
	}

	// ... and the outermost pointer of a parameter is a [ref] pointer.
	a, _ := op1.Request().Field("p")
	if s := a.Site(); !s.Operation || s.EffectivePointer(a.Cursor()) != midl.PointerTypeRef {
		t.Errorf("parameter site: %+v", s)
	}
}

func TestMissingImportIsAnError(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.idl"), []byte(`[uuid(33333333-3333-3333-3333-333333333333), version(1.0)] interface x { void F(void); }`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := desc.LoadIDL("nope.idl", midl.WithoutBuiltins(), midl.WithInclude(dir)); err == nil {
		t.Error("a file that cannot be found must be an error")
	}
}

// TestCorpus loads every IDL file of a directory (MIDLGEN_CORPUS, with the include
// directory MIDLGEN_CORPUS/h) and checks what holds for any of them: the files load, the
// types of every message resolve, every named type found in a chain has a descriptor.
func TestCorpus(t *testing.T) {
	dir := os.Getenv("MIDLGEN_CORPUS")
	if dir == "" {
		t.Skip("set MIDLGEN_CORPUS to a directory of IDL files to run")
	}

	files, _ := filepath.Glob(filepath.Join(dir, "*.idl"))
	if len(files) == 0 {
		t.Fatalf("no IDL files in %s", dir)
	}

	var ifaces, ops, fields int
	for _, path := range files {
		r, f, err := desc.LoadIDL(filepath.Base(path), midl.WithInclude(dir, filepath.Join(dir, "h")))
		if err != nil {
			t.Errorf("%s: %v", filepath.Base(path), err)
			continue
		}

		check := func(where string, fl *desc.Field) {
			fields++
			c := fl.Chain()
			if len(c.Layers) == 0 {
				t.Errorf("%s %s: empty chain", where, fl.Name)
				return
			}
			for cur := fl.Cursor(); cur != nil; cur = cur.Next() {
				switch cur.Kind() {
				case midl.TypeStruct, midl.TypeUnion, midl.TypeCUnion, midl.TypeEnum:
					if r.TypeOf(cur.Type()) == nil {
						t.Errorf("%s %s: no descriptor for the %v of the field", where, fl.Name, cur.Kind())
					}
				}
			}
		}

		for _, ff := range r.Files() {
			for _, ty := range ff.AllTypes() {
				for _, fl := range ty.Fields {
					check(ty.Name, fl)
				}
				for _, c := range ty.Cases {
					for _, fl := range c.Arms {
						check(ty.Name, fl)
					}
				}
			}
		}
		for _, i := range f.Interfaces {
			ifaces++
			for _, op := range i.Operations {
				ops++
				for _, m := range []*desc.Message{op.Request(), op.Response()} {
					for _, fl := range m.Fields {
						check(i.Name+"."+op.Name, fl)
					}
				}
			}
		}
	}
	t.Logf("%d files, %d interfaces, %d operations, %d fields checked", len(files), ifaces, ops, fields)
}
