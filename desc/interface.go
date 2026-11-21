package desc

import (
	"fmt"

	"github.com/oiweiwei/midl-gen-go/midl"
	"github.com/oiweiwei/midl-gen-go/midl/uuid"
)

// Version is the version of an interface.
type Version struct {
	Major, Minor uint16
}

func (v Version) String() string { return fmt.Sprintf("%d.%d", v.Major, v.Minor) }

// Interface is an RPC or COM interface.
type Interface struct {
	// Name is the IDL name of the interface.
	Name string
	// UUID identifies the interface; the zero UUID if the declaration has none
	// (see HasUUID).
	UUID uuid.UUID
	// HasUUID is false for a declaration without a uuid attribute: it has no operations
	// that can be called.
	HasUUID bool
	// Version is the version of the interface.
	Version Version
	// IsObject is true for a COM interface: a base interface or the object attribute.
	IsObject bool
	// Base is the base interface of a COM interface; nil if there is none or it is
	// not loaded.
	Base *Interface
	// BaseName is the name of the base interface.
	BaseName string
	// PointerDefault is the pointer_default attribute; PointerTypeNone if there is none.
	PointerDefault midl.PointerType
	// MSUnion is true if the unions of the interface use the ms_union alignment.
	MSUnion bool
	// Operations are the operations in the order of their numbers.
	Operations []*Operation
	// Types are the structs, unions and enumerations declared in the interface.
	Types []*Type
	// File is the file the interface is declared in.
	File *File
	// Midl is the interface in the syntax tree.
	Midl *midl.Interface
}

// Site returns the use site of the parameters of the operations (operation =
// true) or of the types (false) of the interface.
func (i *Interface) Site(operation bool) Site {
	return Site{Operation: operation, PointerDefault: i.PointerDefault}
}

// Operation returns the operation by its IDL name.
func (i *Interface) Operation(name string) (*Operation, bool) {
	for _, op := range i.Operations {
		if op.Name == name {
			return op, true
		}
	}
	return nil, false
}

// OperationByNum returns the operation by its number.
func (i *Interface) OperationByNum(num int) (*Operation, bool) {
	for _, op := range i.Operations {
		if op.Num == num {
			return op, true
		}
	}
	return nil, false
}

// Operation is a remote procedure of an interface.
type Operation struct {
	// Name is the IDL name of the operation.
	Name string
	// Num is the operation number (opnum).
	Num int
	// Params are the parameters as declared, in order.
	Params []*Param
	// Return is the return value; nil for a void operation. It is out only.
	Return *Param
	// Interface is the interface the operation belongs to.
	Interface *Interface
	// Midl is the operation in the syntax tree.
	Midl *midl.Operation

	request, response *Message
}

// ReturnName is the name of the field that holds the return value in a response.
const ReturnName = "Return"

// Site returns the use site of the parameters of the operation.
func (o *Operation) Site() Site { return o.Interface.Site(true) }

// Request is the message sent to call the operation: the parameters that are in
// (and in,out), in declaration order. For a COM interface it starts with the "This"
// parameter that carries the call context.
func (o *Operation) Request() *Message { return o.request }

// Response is the message the call returns: the parameters that are out (and
// in,out), in declaration order, followed by the return value ("Return"). For a COM
// interface it starts with the "That" parameter.
func (o *Operation) Response() *Message { return o.response }

// Param is a parameter of an operation.
type Param struct {
	// Name is the IDL name of the parameter.
	Name string
	// In and Out are the direction of the parameter; both for in,out.
	In, Out bool
	// IsHandle is true for an explicit binding handle (handle_t): it selects the
	// server and is not marshaled, so it is in no message.
	IsHandle bool
	// Midl is the parameter in the syntax tree. For the return value and the COM
	// parameters it is a synthesized one.
	Midl *midl.Param
	// Operation is the operation the parameter belongs to.
	Operation *Operation
}

// Message is the request or the response of an operation: the parameters that
// travel in one direction, as the fields of a struct. It is what is marshaled.
type Message struct {
	// Name is the name of the message: the operation name and Request or Response.
	Name string
	// Response is true for a response, false for a request.
	Response bool
	// Fields are the fields in the order they are marshaled.
	Fields []*Field
	// Operation is the operation the message belongs to.
	Operation *Operation
}

// Field returns the field of the message by its IDL name.
func (m *Message) Field(name string) (*Field, bool) {
	for _, f := range m.Fields {
		if f.Name == name {
			return f, true
		}
	}
	return nil, false
}
