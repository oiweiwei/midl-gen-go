package ndrdesc_test

import (
	"bytes"
	"errors"
	"reflect"
	"testing"

	"github.com/oiweiwei/go-msrpc/ndr"
	ndrreflect "github.com/oiweiwei/go-msrpc/ndr/reflect"
	"github.com/oiweiwei/midl-gen-go/dyn/ndrdesc"
)

// toStruct converts the map-shaped dynamic value of the cases to ndr/reflect values.
func toValue(t *ndrreflect.TypeDesc, v any) any {
	switch t.Kind {
	case ndrreflect.KindStruct:
		m, _ := v.(Struct)
		s := ndrreflect.NewStruct(t)
		for k, x := range m {
			i := t.FieldIndex(k)
			if err := s.Set(i, toValue(t.Fields[i].Type, x)); err != nil {
				panic(err)
			}
		}
		return s
	case ndrreflect.KindArray:
		a, _ := v.([]any)
		out := make([]any, len(a))
		for i := range a {
			out[i] = toValue(t.Elem, a[i])
		}
		return out
	case ndrreflect.KindUnion:
		d, _ := v.(dunion)
		u := ndrreflect.NewUnion(t)
		var arm any
		if c := t.CaseFor(mustInt64(d.sw)); c != nil && c.Type != nil {
			arm = toValue(c.Type, d.val)
		}
		if err := u.Select(d.sw, arm); err != nil {
			panic(err)
		}
		return u
	case ndrreflect.KindPointer:
		p, _ := v.(*any)
		if p == nil {
			return nil
		}
		return toValue(t.Elem, *p)
	}
	return v
}

// The same cases as TestDifferential, through the runtime's descriptors: the bytes written
// are the bytes of generated code, and generated code reads them.
func TestDifferentialReflect(t *testing.T) {
	for _, tc := range cases() {
		t.Run(tc.name, func(t *testing.T) {
			reg := registry(t, tc.idl)
			typ, _ := reg.FindType(tc.idlType)
			d, err := ndrdesc.NewBuilder(reg).Describe(typ)
			if err != nil {
				var ue *ndrdesc.UnsupportedError
				if asUnsupported(err, &ue) {
					t.Skip(err)
				}
				t.Fatal(err)
			}
			if err := d.Validate(); err != nil {
				t.Fatal(err)
			}

			want, err := ndr.Marshal(tc.static)
			if err != nil {
				t.Fatal(err)
			}
			val := toValue(d, tc.dynamic).(*ndrreflect.Struct)
			got, err := ndr.Marshal(val)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("different bytes\n got  %x\n want %x", got, want)
			}

			back := ndrreflect.NewStruct(d)
			if err := ndr.Unmarshal(want, back); err != nil {
				t.Fatal(err)
			}
			wantBack := val
			if tc.decoded != nil {
				wantBack = toValue(d, tc.decoded).(*ndrreflect.Struct)
			}
			if !reflect.DeepEqual(back, wantBack) {
				t.Errorf("read another value\n got  %#v\n want %#v", back, wantBack)
			}

			fresh := tc.fresh()
			if err := ndr.Unmarshal(got, fresh); err != nil {
				t.Fatalf("generated code cannot read it: %v", err)
			}
			if again, err := ndr.Marshal(fresh); err != nil || !bytes.Equal(again, want) {
				t.Errorf("static round trip: %x %v", again, err)
			}
		})
	}
}

func asUnsupported(err error, target **ndrdesc.UnsupportedError) bool {
	return errors.As(err, target)
}

func mustInt64(v any) int64 {
	n, err := ndrreflect.Int64Of(v)
	if err != nil {
		panic(err)
	}
	return n
}

// Struct is the dynamic value of a struct in the tables of the tests: the members by name.
type Struct = map[string]any
