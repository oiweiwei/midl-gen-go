package ndrbin

import (
	"fmt"
	"strings"
)

// Shape is the wire shape of a type, independent of where it comes from: the NDR format string of a binary or the
// IDL file. It keeps what changes the bytes (sizes, the kind of pointer, whether an array is flat, conformant or
// varying, a string or an array of characters) and drops what does not (signedness, names, padding, memory sizes).
type Shape struct {
	// Kind is one of prim, ptr, struct, array, string, union, iface, ctx, rec, unknown.
	Kind string
	// Size is the wire size of a primitive, the size of the switch of a union.
	Size int
	// Ptr is ref, unique or full.
	Ptr string
	// Elem is the target of a pointer, the element of an array.
	Elem *Shape
	// Members are the members of a structure, in order.
	Members []*Shape
	// Conf and Var say that an array is conformant or varying.
	Conf, Var bool
	// N is the fixed number of elements (the maximum of a varying array); 0 if conformant or not known.
	N int
	// Wide is true for a string of wide characters.
	Wide bool
	// Arms are the arms of a union by case; Default is true for the default arm.
	Arms []ShapeArm
	// Why says what is unknown.
	Why string
}

// ShapeArm is the arm of a union.
type ShapeArm struct {
	Case    uint32
	Default bool
	Shape   *Shape
}

// Unknown reports whether the shape, or anything inside it, is not known: such a shape can give no evidence.
func (s *Shape) Unknown() bool {
	if s == nil {
		return false
	}
	if s.Kind == "unknown" {
		return true
	}
	if s.Elem.Unknown() {
		return true
	}
	for _, m := range s.Members {
		if m.Unknown() {
			return true
		}
	}
	for _, a := range s.Arms {
		if a.Shape.Unknown() {
			return true
		}
	}
	return false
}

func (s *Shape) String() string {
	var sb strings.Builder
	s.write(&sb)
	return sb.String()
}

func (s *Shape) write(sb *strings.Builder) {
	if s == nil {
		sb.WriteString("-")
		return
	}
	switch s.Kind {
	case "prim":
		fmt.Fprintf(sb, "w%d", s.Size)
	case "ptr":
		sb.WriteString(s.Ptr + "*")
		s.Elem.write(sb)
	case "struct":
		sb.WriteString("{")
		for i, m := range s.Members {
			if i > 0 {
				sb.WriteString(",")
			}
			m.write(sb)
		}
		sb.WriteString("}")
	case "array":
		sb.WriteString("[")
		s.Elem.write(sb)
		sb.WriteString(s.dims() + "]")
	case "string":
		w := "char"
		if s.Wide {
			w = "wchar"
		}
		fmt.Fprintf(sb, "string(%s%s)", w, s.dims())
	case "union":
		fmt.Fprintf(sb, "union(w%d){", s.Size)
		for i, a := range s.Arms {
			if i > 0 {
				sb.WriteString(";")
			}
			if a.Default {
				sb.WriteString("default:")
			} else {
				fmt.Fprintf(sb, "%d:", a.Case)
			}
			a.Shape.write(sb)
		}
		sb.WriteString("}")
	case "unknown":
		sb.WriteString("?(" + s.Why + ")")
	default:
		sb.WriteString(s.Kind)
	}
}

func (s *Shape) dims() string {
	var d []string
	if s.N > 0 {
		d = append(d, fmt.Sprintf("x%d", s.N))
	}
	if s.Conf {
		d = append(d, "conf")
	}
	if s.Var {
		d = append(d, "var")
	}
	if len(d) == 0 {
		return ""
	}
	return " " + strings.Join(d, " ")
}

// Diff lists the differences between the shape a (the binary) and the shape b (the IDL), each with the path of the
// member it is found at. No difference means the wire shapes are equal.
func Diff(a, b *Shape, path string) []string {
	if a == nil || b == nil {
		if a == b {
			return nil
		}
		return []string{fmt.Sprintf("%s: %s vs %s", path, a, b)}
	}
	if a.Kind != b.Kind {
		return []string{fmt.Sprintf("%s: %s vs %s", path, a, b)}
	}
	var out []string
	switch a.Kind {
	case "prim":
		if a.Size != b.Size {
			out = append(out, fmt.Sprintf("%s: %s vs %s", path, a, b))
		}
	case "ptr":
		if a.Ptr != b.Ptr {
			out = append(out, fmt.Sprintf("%s: %s pointer vs %s pointer", path, a.Ptr, b.Ptr))
		}
		out = append(out, Diff(a.Elem, b.Elem, path+"*")...)
	case "struct":
		if len(a.Members) != len(b.Members) {
			return []string{fmt.Sprintf("%s: %d members vs %d: %s vs %s", path, len(a.Members), len(b.Members), a, b)}
		}
		for i := range a.Members {
			out = append(out, Diff(a.Members[i], b.Members[i], fmt.Sprintf("%s.%d", path, i))...)
		}
	case "array", "string":
		if a.Conf != b.Conf || a.Var != b.Var || a.Wide != b.Wide || (a.N != 0 && b.N != 0 && a.N != b.N) {
			out = append(out, fmt.Sprintf("%s: %s vs %s", path, a, b))
		}
		if a.Kind == "array" {
			out = append(out, Diff(a.Elem, b.Elem, path+"[]")...)
		}
	case "union":
		if a.Size != b.Size || len(a.Arms) != len(b.Arms) {
			return []string{fmt.Sprintf("%s: %s vs %s", path, a, b)}
		}
		for i := range a.Arms {
			if a.Arms[i].Case != b.Arms[i].Case || a.Arms[i].Default != b.Arms[i].Default {
				return []string{fmt.Sprintf("%s: %s vs %s", path, a, b)}
			}
			out = append(out, Diff(a.Arms[i].Shape, b.Arms[i].Shape, fmt.Sprintf("%s.case%d", path, a.Arms[i].Case))...)
		}
	}
	return out
}

// Shape returns the wire shape of the node. A recursive type is cut where it repeats.
func (n *Node) Shape() *Shape { return n.shape(map[*Node]bool{}) }

func (n *Node) shape(open map[*Node]bool) *Shape {
	if n == nil {
		return nil
	}
	if open[n] {
		return &Shape{Kind: "rec"}
	}
	switch n.Kind {
	case KBase:
		return &Shape{Kind: "prim", Size: BaseSize(n.FC)}
	case KPointer:
		open[n] = true
		defer delete(open, n)
		return &Shape{Kind: "ptr", Ptr: map[FC]string{FC_RP: "ref", FC_UP: "unique", FC_OP: "unique", FC_FP: "full"}[n.FC], Elem: n.Elem.shape(open)}
	case KStruct:
		open[n] = true
		defer delete(open, n)
		s := &Shape{Kind: "struct"}
		for _, m := range n.Members {
			if m.Node == nil {
				s.Members = append(s.Members, &Shape{Kind: "unknown", Why: "pointer member without description"})
				continue
			}
			s.Members = append(s.Members, m.Node.shape(open))
		}
		if n.ConfArray != nil {
			s.Members = append(s.Members, n.ConfArray.shape(open))
		}
		return s
	case KArray:
		open[n] = true
		defer delete(open, n)
		s := &Shape{Kind: "array", Elem: n.Elem.shape(open)}
		conf := n.FC == FC_CARRAY || n.FC == FC_CVARRAY || (n.FC == FC_BOGUS_ARRAY && n.Conf != nil && !n.Conf.IsNone())
		vary := n.FC == FC_CVARRAY || n.FC == FC_SMVARRAY || n.FC == FC_LGVARRAY || (n.FC == FC_BOGUS_ARRAY && n.Var != nil && !n.Var.IsNone())
		s.Conf, s.Var = conf, vary
		if !conf {
			s.N = n.Elems
		}
		return s
	case KString:
		return &Shape{Kind: "string", Wide: n.Wide, Conf: n.FC == FC_C_CSTRING || n.FC == FC_C_WSTRING || n.FC == FC_C_BSTRING || n.FC == FC_C_SSTRING || n.Conf != nil, N: n.Elems}
	case KUnion:
		s := &Shape{Kind: "union", Size: BaseSize(n.Switch)}
		for _, a := range n.Arms {
			s.Arms = append(s.Arms, ShapeArm{Case: a.Case, Default: a.Default, Shape: a.Node.shape(open)})
		}
		return s
	case KInterface:
		return &Shape{Kind: "iface"}
	case KContext:
		return &Shape{Kind: "ctx"}
	case KUserMarshal:
		return &Shape{Kind: "unknown", Why: "user_marshal"}
	}
	return &Shape{Kind: "unknown", Why: n.Why}
}

// IsNone reports whether the descriptor says there is no correlation (an array that is not conformant or varying).
func (c *Corr) IsNone() bool {
	if c == nil || len(c.Raw) == 0 {
		return true
	}
	for _, b := range c.Raw {
		if b != 0xff {
			return false
		}
	}
	return true
}
