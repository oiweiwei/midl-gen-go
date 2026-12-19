package desc

import (
	"fmt"
	"sync"

	"github.com/oiweiwei/midl-gen-go/midl"
	"github.com/oiweiwei/midl-gen-go/midl/uuid"
)

// Registry holds the descriptors of the IDL files loaded in a session, like
// protoregistry.Files does for .proto files. Load an IDL file at run time with
// Load, or use LoadIDL for a one-shot registry.
//
// A Registry is safe for concurrent use. The descriptors it returns are
// immutable.
type Registry struct {
	sess *midl.Session

	mu     sync.RWMutex
	files  map[*midl.File]*File
	order  []*File
	bodies map[any]*Type // *midl.Struct, *midl.Union, *midl.Enum -> the named type
	byName map[string]*Type
	ifaces map[ifaceKey]*Interface
	byIDL  map[*midl.Interface]*Interface
	names  map[string][]*Interface
}

type ifaceKey struct {
	id    uuid.UUID
	major uint16
	minor uint16
}

// NewRegistry returns an empty registry for the session. The session resolves the
// files that are loaded and their imports.
func NewRegistry(sess *midl.Session) *Registry {
	return &Registry{
		sess:   sess,
		files:  map[*midl.File]*File{},
		bodies: map[any]*Type{},
		byName: map[string]*Type{},
		ifaces: map[ifaceKey]*Interface{},
		byIDL:  map[*midl.Interface]*Interface{},
		names:  map[string][]*Interface{},
	}
}

// LoadIDL loads the IDL file with a new session (see midl.NewSession for the options,
// midl.WithInclude is the search path) and returns the registry and the descriptor of
// the file.
func LoadIDL(path string, opts ...midl.SessionOption) (*Registry, *File, error) {
	r := NewRegistry(midl.NewSession(opts...))
	f, err := r.Load(path)
	if err != nil {
		return nil, nil, err
	}
	return r, f, nil
}

// Session returns the session the registry loads files with.
func (r *Registry) Session() *midl.Session { return r.sess }

// Load finds, parses and registers the IDL file and the files it imports. Loading a
// file again returns its descriptor.
func (r *Registry) Load(path string) (*File, error) {
	mf, err := r.sess.Load(path)
	if err != nil {
		return nil, err
	}
	return r.Register(mf)
}

// Register builds the descriptors of an IDL file parsed in the registry's session, and
// of the files it imports.
//
// The parser resolves a type name against every file of the session, not only the
// imported ones (dcetypes.idl is always there: the types of context handles and
// uuid vectors come from it). The registry follows the same scope, so the other files
// of the session are registered too.
func (r *Registry) Register(mf *midl.File) (*File, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	f, err := r.build(mf)
	if err != nil {
		return nil, err
	}

	for _, sf := range r.sess.Files() {
		if _, err := r.build(sf); err != nil {
			return nil, err
		}
	}

	return f, nil
}

// Files returns the registered files in the order they were completed: a file after
// those it imports.
func (r *Registry) Files() []*File {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]*File(nil), r.order...)
}

// FindInterface returns the interface with the identifier and version.
func (r *Registry) FindInterface(id uuid.UUID, major, minor uint16) (*Interface, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	i, ok := r.ifaces[ifaceKey{id, major, minor}]
	return i, ok
}

// FindInterfaceByName returns the interfaces with the IDL name; names are not
// unique across versions.
func (r *Registry) FindInterfaceByName(name string) []*Interface {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]*Interface(nil), r.names[name]...)
}

// FindType returns the struct, union or enumeration with the IDL name (the name
// of its typedef, or its tag).
func (r *Registry) FindType(name string) (*Type, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.byName[name]
	return t, ok
}

// TypeOf returns the named type a type of the syntax tree stands for, e.g. the node
// of a Chain: the struct, union or enumeration it is or aliases. It is nil for any
// other type, and for a type that is not in the registry.
func (r *Registry) TypeOf(t *midl.Type) *Type {
	body := bodyOf(t)
	if body == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.bodies[identity(body)]
}

func identity(t *midl.Type) any {
	switch {
	case t.Struct != nil:
		return t.Struct
	case t.Union != nil:
		return t.Union
	case t.Enum != nil:
		return t.Enum
	}
	return nil
}

// bodyOf returns the type that has the body (struct, union, enum) of the chain of
// typedefs and attributes that starts at t.
func bodyOf(t *midl.Type) *midl.Type {
	for ; t != nil; t = t.Elem {
		if identity(t) != nil {
			return t
		}
	}
	return nil
}

// build creates the descriptors of the file; the registry is locked.
func (r *Registry) build(mf *midl.File) (*File, error) {

	if f, ok := r.files[mf]; ok {
		return f, nil
	}

	f := &File{Path: mf.Path, Registry: r, Midl: mf}
	if mf.FullPath != "" {
		f.Path = mf.FullPath
	}
	r.files[mf] = f

	for _, name := range mf.Imports {
		im, err := r.sess.Load(name)
		if err != nil {
			return nil, fmt.Errorf("desc: %s: import %q: %w", f.Path, name, err)
		}
		fi, err := r.build(im)
		if err != nil {
			return nil, err
		}
		f.Imports = append(f.Imports, fi)
	}

	for _, sym := range mf.Exports() {
		if sym.Const != nil {
			f.Consts = append(f.Consts, &Const{Name: sym.Const.Name, Value: sym.Const.Value, Kind: sym.Const.Type})
		}
		if sym.Type != nil {
			if t := r.addType(f, nil, sym.Name, sym.Type); t != nil {
				f.Types = append(f.Types, t)
			}
		}
	}

	for _, mi := range mf.Interfaces {
		if mi.ForwardDeclarator {
			continue
		}
		i, err := r.buildInterface(f, mi)
		if err != nil {
			return nil, err
		}
		f.Interfaces = append(f.Interfaces, i)
	}

	// types declared inline in a field have no export; with every named type known, so
	// that none of them is taken for an anonymous one, register them too.
	for _, t := range f.AllTypes() {
		r.addInline(f, t)
	}

	r.order = append(r.order, f)

	return f, nil
}

// addInline registers the struct, union and enumeration types that the fields of t
// declare inline, and those of theirs, in the scope of t.
func (r *Registry) addInline(f *File, t *Type) {

	var fields []*Field
	fields = append(fields, t.Fields...)
	for _, c := range t.Cases {
		fields = append(fields, c.Arms...)
	}

	for _, fld := range fields {
		body := bodyOf(fld.Midl.Type)
		if body == nil {
			continue
		}
		if _, ok := r.bodies[identity(body)]; ok {
			continue
		}
		inner := r.addType(f, t.Interface, "", fld.Midl.Type)
		if inner == nil {
			continue
		}
		if t.Interface != nil {
			t.Interface.Types = append(t.Interface.Types, inner)
		} else {
			f.Types = append(f.Types, inner)
		}
		r.addInline(f, inner)
	}
}

// namesBody reports whether the export names the struct, union or enumeration itself:
// the typedef is its name, as opposed to a typedef of a pointer to it.
func namesBody(mt *midl.Type) bool {
	for mt != nil && mt.Is(midl.TypeAttribute) {
		mt = mt.Elem
	}
	return mt != nil && identity(mt) != nil
}

// addType registers the struct, union or enumeration behind an export of the IDL; it
// returns the type the first time its body is seen, and nil after that (a second
// name for the same body) or if there is no such body (an alias of a primitive).
//
// The parser exports every typedef twice: the body under a synthesized name
// ("_struct_REC", whose tag is REC) and the typedef (REC). The name of the type is
// the typedef that names it, else the tag.
func (r *Registry) addType(f *File, iface *Interface, name string, mt *midl.Type) *Type {

	body := bodyOf(mt)
	if body == nil {
		return nil
	}

	key := identity(body)
	typedef := mt.Is(midl.TypeAttribute) && namesBody(mt)

	if t, ok := r.bodies[key]; ok {
		if typedef && name != "" {
			if t.nameIsTag {
				t.Name, t.nameIsTag = name, false
			}
			r.nameType(name, t)
		}
		return nil
	}

	t := &Type{Tag: body.Tag, File: f, Interface: iface, Midl: mt, body: key}
	if typedef && name != "" {
		t.Name = name
	} else {
		t.Name, t.nameIsTag = body.Tag, true
	}
	r.bodies[key] = t

	switch {
	case body.Struct != nil:
		t.Kind = KindStruct
		for _, fld := range body.Struct.Fields {
			t.Fields = append(t.Fields, newField(fld, t))
		}
	case body.Union != nil:
		t.Kind = KindUnion
		if sw := body.Union.Switch; sw != nil {
			t.Switch = &UnionSwitch{Name: sw.Name, Type: sw.Type}
		}
		for _, c := range body.Union.Body {
			uc := &UnionCase{Default: c.IsDefault}
			for _, l := range c.Labels {
				if e, ok := l.(midl.Expr); ok {
					uc.Labels = append(uc.Labels, e)
				}
			}
			for _, arm := range c.Arms {
				uc.Arms = append(uc.Arms, newField(arm, t))
			}
			t.Cases = append(t.Cases, uc)
		}
	case body.Enum != nil:
		t.Kind = KindEnum
		t.Is32 = body.Enum.Is32
		for _, e := range body.Enum.Elems {
			t.Elements = append(t.Elements, &Element{Name: e.Value, Value: e.ID})
		}
	}

	r.nameType(t.Name, t)
	r.nameType(t.Tag, t)

	return t
}

// nameType makes the type findable by the name; the first type with a name keeps it.
func (r *Registry) nameType(name string, t *Type) {
	if name == "" {
		return
	}
	if _, taken := r.byName[name]; !taken {
		r.byName[name] = t
	}
}

func newField(f *midl.Field, owner *Type) *Field {
	name := f.Name
	if name == "" {
		name = fmt.Sprintf("Field%d", f.Position)
	}
	return &Field{Name: name, Position: f.Position, Midl: f, Owner: owner}
}

func (r *Registry) buildInterface(f *File, mi *midl.Interface) (*Interface, error) {

	i := &Interface{
		Name:     mi.Name,
		BaseName: mi.BaseName,
		IsObject: mi.IsObject(),
		File:     f,
		Midl:     mi,
	}

	if a := mi.Attrs; a != nil {
		if a.UUID != nil {
			i.UUID, i.HasUUID = *a.UUID, true
		}
		if a.Version != nil {
			i.Version = Version{Major: a.Version.Major, Minor: a.Version.Minor}
		}
		i.PointerDefault = a.PointerDefault
		i.MSUnion = a.MSUnion
	}

	if mi.Base != nil {
		i.Base = r.byIDL[mi.Base]
	}

	r.byIDL[mi] = i

	for _, sym := range mi.Exports() {
		if sym.Const != nil {
			f.Consts = append(f.Consts, &Const{Name: sym.Const.Name, Value: sym.Const.Value, Kind: sym.Const.Type, Interface: i})
		}
		if sym.Type != nil {
			if t := r.addType(f, i, sym.Name, sym.Type); t != nil {
				i.Types = append(i.Types, t)
			}
		}
	}

	for _, mo := range mi.Body.Operations {
		op, err := r.buildOperation(i, mo)
		if err != nil {
			return nil, err
		}
		i.Operations = append(i.Operations, op)
	}

	if i.HasUUID {
		r.ifaces[ifaceKey{i.UUID, i.Version.Major, i.Version.Minor}] = i
	}
	r.names[i.Name] = append(r.names[i.Name], i)

	return i, nil
}

func (r *Registry) buildOperation(i *Interface, mo *midl.Operation) (*Operation, error) {

	op := &Operation{Name: mo.Name, Num: mo.OpNum, Interface: i, Midl: mo}

	for _, mp := range mo.Params {
		p := &Param{Name: mp.Name, Midl: mp, Operation: op, IsHandle: mp.IsHandle()}
		if mp.Attrs != nil {
			p.In, p.Out = mp.Attrs.Direction.In, mp.Attrs.Direction.Out
		}
		op.Params = append(op.Params, p)
	}

	if mo.Type != nil && !mo.Type.Is(midl.TypeVoid) {
		op.Return = &Param{
			Name: ReturnName, Out: true, Operation: op,
			Midl: &midl.Param{
				Name:  ReturnName,
				Type:  mo.Type,
				Attrs: &midl.ParamAttr{FieldAttr: &midl.FieldAttr{}, Direction: midl.Direction{Out: true}},
			},
		}
	}

	op.request = &Message{Name: mo.Name + "Request", Operation: op}
	op.response = &Message{Name: mo.Name + "Response", Response: true, Operation: op}

	// a COM call carries the context of the call in both directions.
	if i.IsObject {
		this, that := r.sess.LookupType("ORPCTHIS"), r.sess.LookupType("ORPCTHAT")
		if this == nil || that == nil {
			return nil, fmt.Errorf("desc: %s.%s: a COM interface needs the types ORPCTHIS and ORPCTHAT (import dcom.idl)", i.Name, mo.Name)
		}
		op.request.add(&Param{Name: "This", In: true, Operation: op, Midl: &midl.Param{
			Name: "This", Type: this, Attrs: &midl.ParamAttr{FieldAttr: &midl.FieldAttr{}, Direction: midl.Direction{In: true}},
		}})
		op.response.add(&Param{Name: "That", Out: true, Operation: op, Midl: &midl.Param{
			Name: "That", Type: that, Attrs: &midl.ParamAttr{FieldAttr: &midl.FieldAttr{}, Direction: midl.Direction{Out: true}},
		}})
	}

	for _, p := range op.Params {
		if p.IsHandle {
			continue
		}
		if p.In {
			op.request.add(p)
		}
		if p.Out {
			op.response.add(p)
		}
	}

	if op.Return != nil {
		op.response.add(op.Return)
	}

	return op, nil
}

// add appends a field for the parameter to the message.
func (m *Message) add(p *Param) {
	f := &Field{Name: p.Name, Position: len(m.Fields), Midl: p.Midl.Field(), Message: m, Param: p}
	m.Fields = append(m.Fields, f)
}
