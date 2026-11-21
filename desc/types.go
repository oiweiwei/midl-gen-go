package desc

import (
	"sync"

	"github.com/oiweiwei/midl-gen-go/midl"
)

// The descriptors of this file and of file.go, interface.go and registry.go
// describe an IDL file the way protoreflect describes a .proto file: what is
// declared, with every reference resolved. They are built once by a Registry and
// never modified: treat every field and slice as read-only. They are safe for
// concurrent use.

// TypeKind says what a named Type is.
type TypeKind uint8

const (
	// KindStruct is a structure.
	KindStruct TypeKind = iota + 1
	// KindUnion is a union, encapsulated or not.
	KindUnion
	// KindEnum is an enumeration.
	KindEnum
)

func (k TypeKind) String() string {
	switch k {
	case KindStruct:
		return "struct"
	case KindUnion:
		return "union"
	case KindEnum:
		return "enum"
	}
	return "invalid"
}

// Type is a struct, union or enumeration. Other types (primitives, pointers,
// arrays, aliases such as BOOL) are not named types: they are the nodes of the
// Chain of a field.
type Type struct {
	// Name is the name of the type: the name of its typedef or, if it has none, its tag.
	// It is empty for a type that is declared inline in a field.
	Name string
	// Tag is the tag of the struct, union or enum (typedef struct tag {...} NAME).
	Tag string
	// Kind says which of Fields, Cases and Elements is set.
	Kind TypeKind
	// File is the file the type is declared in.
	File *File
	// Interface is the interface the type is declared in; nil for a type declared at
	// the level of the file. Its pointer_default applies to the pointers in the type.
	Interface *Interface

	// Fields are the fields of a struct.
	Fields []*Field
	// Cases are the cases of a union.
	Cases []*UnionCase
	// Switch is the switch of an encapsulated union (union switch (type name) {...});
	// nil for a non-encapsulated one, whose switch is the switch_is attribute of the
	// field that refers to it.
	Switch *UnionSwitch
	// Elements are the elements of an enumeration.
	Elements []*Element
	// Is32 is true for an enumeration that does not fit 16 bits.
	Is32 bool

	// Midl is the type in the syntax tree, with its typedef attributes.
	Midl *midl.Type

	body any // *midl.Struct, *midl.Union or *midl.Enum: the identity of the type.
	// nameIsTag is true while Name is the tag because no typedef names the type yet.
	nameIsTag bool
}

// FullName is the name of the type qualified with the file: "file.idl:Name".
func (t *Type) FullName() string {
	if t.File == nil {
		return t.Name
	}
	return t.File.Path + ":" + t.Name
}

// Field returns the field of a struct by its IDL name.
func (t *Type) Field(name string) (*Field, bool) {
	for _, f := range t.Fields {
		if f.Name == name {
			return f, true
		}
	}
	return nil, false
}

// UnionSwitch is the discriminant of an encapsulated union.
type UnionSwitch struct {
	// Name is the name of the discriminant.
	Name string
	// Type is the type of the discriminant.
	Type *midl.Type
}

// UnionCase is a case of a union: the labels that select it and the arms
// (fields) that are present then.
type UnionCase struct {
	// Labels are the constants that select the case.
	Labels []midl.Expr
	// Arms are the fields of the case; there is at most one in a non-encapsulated union.
	Arms []*Field
	// Default is true for the default case.
	Default bool
}

// Element is an element of an enumeration.
type Element struct {
	// Name is the IDL name of the element.
	Name string
	// Value is its value.
	Value int
}

// Field is a field of a struct, an arm of a union or a parameter of an
// operation as it appears in a Message.
type Field struct {
	// Name is the IDL name. A field without a name is called Field<position>.
	Name string
	// Position is the position of the field in its owner, from 0.
	Position int
	// Midl is the field in the syntax tree, with its attributes.
	Midl *midl.Field

	// Owner is the struct or union the field belongs to; nil for a message field.
	Owner *Type
	// Message is the message the field belongs to; nil for a struct or union field.
	Message *Message
	// Param is the parameter a message field stands for; nil for a struct or union field.
	Param *Param

	chain *Chain
	once  sync.Once
}

// Chain returns the resolved type of the field: its pointers, arrays,
// dimensions and base type, see Resolve.
func (f *Field) Chain() *Chain {
	f.once.Do(func() { f.chain = Resolve(f.Midl) })
	return f.chain
}

// Cursor returns a cursor at the start of the chain of the field.
func (f *Field) Cursor() *Cursor { return NewCursor(f.Chain()) }

// Site returns the use site of the field: where the field is determines what an
// unannotated pointer in it is.
func (f *Field) Site() Site {
	var s Site
	switch {
	case f.Message != nil:
		s.Operation = true
		if f.Message.Operation != nil && f.Message.Operation.Interface != nil {
			s.PointerDefault = f.Message.Operation.Interface.PointerDefault
		}
	case f.Owner != nil && f.Owner.Interface != nil:
		s.PointerDefault = f.Owner.Interface.PointerDefault
	}
	return s
}
