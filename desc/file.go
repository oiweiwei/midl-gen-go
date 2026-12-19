package desc

import "github.com/oiweiwei/midl-gen-go/midl"

// File is an IDL file.
type File struct {
	// Path is the path of the file as the session resolved it.
	Path string
	// Imports are the files the file imports, in order.
	Imports []*File
	// Interfaces are the interfaces declared in the file.
	Interfaces []*Interface
	// Types are the structs, unions and enumerations declared at the level of the
	// file; those declared in an interface are the Types of the Interface.
	Types []*Type
	// Consts are the constants declared at the level of the file.
	Consts []*Const
	// Registry is the registry the file belongs to.
	Registry *Registry
	// Midl is the file in the syntax tree.
	Midl *midl.File
}

// Const is a named constant.
type Const struct {
	// Name is the IDL name of the constant.
	Name string
	// Value is its value.
	Value midl.Expr
	// Kind is its declared type.
	Kind midl.Kind
	// Interface is the interface it is declared in; nil at the level of the file.
	Interface *Interface
}

// AllTypes returns the types declared in the file: at its level, then in its interfaces.
func (f *File) AllTypes() []*Type {
	out := append([]*Type(nil), f.Types...)
	for _, i := range f.Interfaces {
		out = append(out, i.Types...)
	}
	return out
}
