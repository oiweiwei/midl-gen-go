package ndrdesc

import (
	"fmt"
	"sync"

	ndrreflect "github.com/oiweiwei/go-msrpc/ndr/reflect"
	"github.com/oiweiwei/midl-gen-go/desc"
)

// UnsupportedError reports an IDL construct the builder cannot marshal (yet).
type UnsupportedError struct {
	// What is the construct, e.g. "union" or "[ref] pointer".
	What string
	// Where says where it was met, e.g. "Entry.annotation".
	Where string
}

func (e *UnsupportedError) Error() string {
	return fmt.Sprintf("ndrdesc: %s is not supported (at %s)", e.What, e.Where)
}

// Builder builds the runtime descriptors (package ndr/reflect of go-msrpc) of the types and
// operations of a registry. It caches the descriptor of every type, so types that refer to each
// other (a list node that points to the next one) work, and is safe for concurrent use.
type Builder struct {
	reg *desc.Registry

	mu    sync.Mutex
	descs map[*desc.Type]*ndrreflect.TypeDesc
}

// NewBuilder returns a builder for the types of the registry.
func NewBuilder(reg *desc.Registry) *Builder {
	return &Builder{reg: reg, descs: map[*desc.Type]*ndrreflect.TypeDesc{}}
}

func where(f *desc.Field) string {
	switch {
	case f.Owner != nil:
		return f.Owner.Name + "." + f.Name
	case f.Message != nil:
		return f.Message.Name + "." + f.Name
	}
	return f.Name
}

// isConformantArray reports whether the array at the cursor has a size known at run time
// only from a size_is (not a string, not varying).
func isConformantArray(c *desc.Cursor) bool {
	d := c.Dim()
	return !c.Array().IsFixed() && !d.IsString && !d.Size().Empty() && d.LengthIs.IsEmpty() && d.FirstIs.IsEmpty() && d.LastIs.IsEmpty()
}
