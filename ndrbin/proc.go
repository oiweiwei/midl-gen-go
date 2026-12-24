package ndrbin

import (
	"encoding/binary"
	"fmt"
	"strings"
)

// Param attributes of an Oif parameter (PARAM_ATTRIBUTES).
const (
	attrMustSize   = 1 << 0
	attrMustFree   = 1 << 1
	attrIsPipe     = 1 << 2
	attrIsIn       = 1 << 3
	attrIsOut      = 1 << 4
	attrIsReturn   = 1 << 5
	attrIsBasetype = 1 << 6
	attrByValue    = 1 << 7
	attrSimpleRef  = 1 << 8
)

// Param is a parameter of a procedure.
type Param struct {
	Attr     uint16
	StackOff int
	// Type is the wire type of the parameter as the procedure declares it: for a [ref] pointer parameter
	// (IsSimpleRef or by-reference) it is the pointed-to type, for others the type itself.
	Type *Node
}

// Dir is "in", "out", "in,out" or "ret".
func (p *Param) Dir() string {
	switch {
	case p.Return():
		return "ret"
	case p.In() && p.Out():
		return "in,out"
	case p.Out():
		return "out"
	}
	return "in"
}

func (p *Param) In() bool     { return p.Attr&attrIsIn != 0 }
func (p *Param) Out() bool    { return p.Attr&attrIsOut != 0 }
func (p *Param) Return() bool { return p.Attr&attrIsReturn != 0 }

// Proc is a procedure of an interface.
type Proc struct {
	Opnum int
	// Offset is the offset in the procedure format string.
	Offset int
	// Object is true for a procedure of a COM interface.
	Object bool
	// HandleType is the handle type byte: 0 for an explicit handle.
	HandleType byte
	// StackSize is the size of the stack frame.
	StackSize int
	// NewCorr is true if the procedure has the new correlation descriptors (/robust).
	NewCorr bool
	Params  []*Param
	// Err is set if the procedure could not be fully decoded.
	Err error
}

// Proc decodes the procedure with the opnum.
func (i *Interface) Proc(opnum int) (*Proc, error) {
	off, ok := i.ProcOffset(opnum)
	if !ok || off >= len(i.ProcFmt) {
		return nil, fmt.Errorf("opnum %d: no procedure offset", opnum)
	}
	b := i.ProcFmt[off:]
	need := func(n int) error {
		if len(b) < n {
			return fmt.Errorf("opnum %d: procedure format string truncated", opnum)
		}
		return nil
	}
	if err := need(8); err != nil {
		return nil, err
	}
	pr := &Proc{Opnum: opnum, Offset: off, HandleType: b[0]}
	flags := b[1]
	pr.Object = flags&0x04 != 0
	p := 2
	if flags&0x08 != 0 {
		p += 4
	}
	pr.StackSize = int(binary.LittleEndian.Uint16(b[p+2:]))
	p += 4
	if !pr.Object && pr.HandleType == 0 {
		// explicit handle description.
		if err := need(p + 1); err != nil {
			return nil, err
		}
		switch FC(b[p]) {
		case FC_BIND_PRIMITIVE:
			p += 4
		case FC_BIND_GENERIC:
			p += 6
		case FC_BIND_CONTEXT:
			p += 6
		default:
			return nil, fmt.Errorf("opnum %d: explicit handle %s", opnum, fcNames[FC(b[p])])
		}
	}
	if err := need(p + 6); err != nil {
		return nil, err
	}
	opt := b[p+4]
	nparams := int(b[p+5])
	p += 6
	if opt&0x40 != 0 { // extensions
		if err := need(p + 2); err != nil {
			return nil, err
		}
		size := int(b[p])
		pr.NewCorr = b[p+1]&0x01 != 0
		p += size
		if pr.NewCorr {
			i.Robust = true
		}
	}
	d := NewDecoder(i.TypeFmt, i.Robust)
	d.PtrSize = i.ptrSize()
	for k := 0; k < nparams; k++ {
		if err := need(p + 6); err != nil {
			return pr, err
		}
		attr := binary.LittleEndian.Uint16(b[p:])
		prm := &Param{Attr: attr, StackOff: int(binary.LittleEndian.Uint16(b[p+2:]))}
		if attr&attrIsBasetype != 0 {
			prm.Type = Base(FC(b[p+4]))
		} else {
			t, err := d.Type(int(binary.LittleEndian.Uint16(b[p+4:])))
			if err != nil {
				pr.Err = fmt.Errorf("param %d: %w", k, err)
				prm.Type = unsupported(-1, 0, err.Error())
			} else {
				prm.Type = t
			}
		}
		pr.Params = append(pr.Params, prm)
		p += 6
	}
	return pr, nil
}

// Text renders the type as a compact description for reports and golden files.
func (n *Node) Text() string {
	var sb strings.Builder
	n.write(&sb, map[*Node]bool{})
	return sb.String()
}

func (n *Node) write(sb *strings.Builder, seen map[*Node]bool) {
	if n == nil {
		sb.WriteString("<nil>")
		return
	}
	switch n.Kind {
	case KBase:
		sb.WriteString(strings.ToLower(strings.TrimPrefix(fcNames[n.FC], "FC_")))
	case KPointer:
		sb.WriteString(map[FC]string{FC_RP: "ref", FC_UP: "unique", FC_OP: "unique(oi)", FC_FP: "full"}[n.FC])
		sb.WriteString("*")
		n.Elem.write(sb, seen)
	case KStruct, KArray, KUnion, KString:
		if seen[n] {
			fmt.Fprintf(sb, "@%d", n.Off)
			return
		}
		seen[n] = true
		defer delete(seen, n)
		switch n.Kind {
		case KStruct:
			fmt.Fprintf(sb, "%s{", strings.ToLower(strings.TrimPrefix(fcNames[n.FC], "FC_")))
			for k, m := range n.Members {
				if k > 0 {
					sb.WriteString(",")
				}
				if m.Pointer && m.Node == nil {
					sb.WriteString("ptr?")
					continue
				}
				m.Node.write(sb, seen)
			}
			if n.ConfArray != nil {
				sb.WriteString(",")
				n.ConfArray.write(sb, seen)
			}
			sb.WriteString("}")
		case KArray:
			sb.WriteString(strings.ToLower(strings.TrimPrefix(fcNames[n.FC], "FC_")))
			sb.WriteString("[")
			n.Elem.write(sb, seen)
			switch n.FC {
			case FC_SMFARRAY, FC_LGFARRAY:
				fmt.Fprintf(sb, " x%d", n.Elems)
			case FC_SMVARRAY, FC_LGVARRAY:
				fmt.Fprintf(sb, " x%d var", n.Elems)
			case FC_CARRAY:
				sb.WriteString(" conf")
			case FC_CVARRAY, FC_BOGUS_ARRAY:
				sb.WriteString(" conf var")
			}
			sb.WriteString("]")
		case KString:
			w := "char"
			if n.Wide {
				w = "wchar"
			}
			fmt.Fprintf(sb, "string(%s", w)
			if n.Elems > 0 {
				fmt.Fprintf(sb, " x%d", n.Elems)
			}
			if n.FC == FC_C_CSTRING || n.FC == FC_C_WSTRING {
				sb.WriteString(" conf")
			}
			sb.WriteString(")")
		case KUnion:
			fmt.Fprintf(sb, "union(%s){", strings.ToLower(strings.TrimPrefix(fcNames[n.Switch], "FC_")))
			for k, a := range n.Arms {
				if k > 0 {
					sb.WriteString(";")
				}
				if a.Default {
					sb.WriteString("default:")
				} else {
					fmt.Fprintf(sb, "%d:", a.Case)
				}
				if a.Node == nil {
					sb.WriteString("-")
				} else {
					a.Node.write(sb, seen)
				}
			}
			sb.WriteString("}")
		}
	case KInterface:
		sb.WriteString("iface")
	case KContext:
		sb.WriteString("context")
	case KUserMarshal:
		sb.WriteString("usermarshal(")
		n.Elem.write(sb, seen)
		sb.WriteString(")")
	default:
		fmt.Fprintf(sb, "UNSUPPORTED(%s)", n.Why)
	}
}
