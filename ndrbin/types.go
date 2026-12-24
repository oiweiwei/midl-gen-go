package ndrbin

import (
	"encoding/binary"
	"fmt"
)

// Kind classifies a decoded type.
type Kind uint8

const (
	// KBase is a base type (FC_LONG, FC_WCHAR, ...), also FC_RANGE and the enums.
	KBase Kind = iota + 1
	// KPointer is a pointer (FC_RP, FC_UP, FC_OP, FC_FP).
	KPointer
	// KStruct is any structure (FC_STRUCT ... FC_BOGUS_STRUCT).
	KStruct
	// KArray is any array (FC_SMFARRAY ... FC_BOGUS_ARRAY).
	KArray
	// KString is a string (FC_CSTRING, FC_WSTRING, FC_C_*STRING).
	KString
	// KUnion is an encapsulated or non-encapsulated union.
	KUnion
	// KInterface is an interface pointer (FC_IP).
	KInterface
	// KContext is a context handle (FC_BIND_CONTEXT).
	KContext
	// KUserMarshal is FC_USER_MARSHAL: the wire type is Elem.
	KUserMarshal
	// KUnsupported is a construct the decoder does not know: the result for it is NO-EVIDENCE, never a pass.
	KUnsupported
)

// Corr is a correlation descriptor: how the conformance or the variance of an array or string is found.
type Corr struct {
	// Raw are the bytes of the descriptor.
	Raw []byte
	// Type is the high nibble of the first byte: 0 normal, 0x10 pointer, 0x20 top level, 0x40 constant.
	Type byte
	// Base is the low nibble: the format character of the correlated field.
	Base FC
	// Op is the operator.
	Op FC
	// Offset is the offset of the field (or the parameter) the size comes from.
	Offset int16
	// Const is the size for a constant conformance.
	Const int
}

// IsConstant reports whether the size is a constant.
func (c *Corr) IsConstant() bool { return c != nil && c.Type&0x40 != 0 }

// Member is a member of a structure.
type Member struct {
	// Node is the type of the member; for padding it is nil.
	Node *Node
	// Pointer is true for a pointer slot (FC_POINTER) whose description is Node.
	Pointer bool
	// Off is the offset of the member in memory.
	Off int
}

// Arm is an arm of a union.
type Arm struct {
	// Case is the case value.
	Case uint32
	// Node is the type of the arm; nil for an empty arm.
	Node *Node
	// Default is true for the default arm.
	Default bool
}

// Node is a decoded type of the type format string.
type Node struct {
	// Off is the offset in the type format string, -1 for a type that is encoded inline.
	Off  int
	FC   FC
	Kind Kind
	// Align is the alignment of the type, Size its memory size (0 if it has a conformant part).
	Align, Size int
	// Elem is the target of a pointer, the element of an array, the wire type of a user-marshaled type.
	Elem *Node
	// Elems is the number of elements of a fixed or varying array or string, ElemSize the size of an element.
	Elems, ElemSize int
	// Conf and Var are the conformance and variance descriptors.
	Conf, Var *Corr
	// Members are the members of a structure.
	Members []*Member
	// ConfArray is the conformant array of a conformant structure.
	ConfArray *Node
	// PtrFlags are the flags of a pointer: 0x01 alloced on stack, 0x10 deref, 0x08 simple.
	PtrFlags byte
	// Switch is the switch type of a union; Arms its arms.
	Switch FC
	Arms   []*Arm
	// IID is the interface of FC_IP, if constant.
	IID []byte
	// Why says what is not supported.
	Why string
	// Wide is true for a string of wchar_t.
	Wide bool
}

// Decoder decodes the type format string of an interface.
type Decoder struct {
	Fmt []byte
	// CorrSize is the size of a correlation descriptor: 4, or 6 for /robust.
	CorrSize int
	// PtrSize is the size of a pointer in memory (4 or 8): the memory offsets of the members depend on it.
	PtrSize int
	memo    map[int]*Node
}

// NewDecoder returns the decoder of the type format string.
func NewDecoder(format []byte, robust bool) *Decoder {
	d := &Decoder{Fmt: format, CorrSize: 4, PtrSize: 4, memo: map[int]*Node{}}
	if robust {
		d.CorrSize = 6
	}
	return d
}

func (d *Decoder) u8(o int) (byte, error) {
	if o < 0 || o >= len(d.Fmt) {
		return 0, fmt.Errorf("type format string offset %d out of range", o)
	}
	return d.Fmt[o], nil
}

func (d *Decoder) u16(o int) (int, error) {
	if o < 0 || o+2 > len(d.Fmt) {
		return 0, fmt.Errorf("type format string offset %d out of range", o)
	}
	return int(binary.LittleEndian.Uint16(d.Fmt[o:])), nil
}

func (d *Decoder) i16(o int) (int, error) {
	v, err := d.u16(o)
	return int(int16(v)), err
}

func (d *Decoder) u32(o int) (int, error) {
	if o < 0 || o+4 > len(d.Fmt) {
		return 0, fmt.Errorf("type format string offset %d out of range", o)
	}
	return int(binary.LittleEndian.Uint32(d.Fmt[o:])), nil
}

// IsBase reports whether fc is a base type.
func IsBase(fc FC) bool {
	return (fc >= FC_BYTE && fc <= FC_ERROR_STATUS_T) || fc == FC_INT3264 || fc == FC_UINT3264
}

// BaseSize is the wire size of a base type.
func BaseSize(fc FC) int {
	switch fc {
	case FC_BYTE, FC_CHAR, FC_SMALL, FC_USMALL:
		return 1
	case FC_WCHAR, FC_SHORT, FC_USHORT, FC_ENUM16:
		return 2
	case FC_LONG, FC_ULONG, FC_FLOAT, FC_ENUM32, FC_ERROR_STATUS_T, FC_INT3264, FC_UINT3264:
		return 4
	case FC_HYPER, FC_DOUBLE:
		return 8
	}
	return 0
}

// Base returns the node of a base type that is encoded inline.
func Base(fc FC) *Node {
	return &Node{Off: -1, FC: fc, Kind: KBase, Align: BaseSize(fc), Size: BaseSize(fc)}
}

func unsupported(off int, fc FC, why string) *Node {
	return &Node{Off: off, FC: fc, Kind: KUnsupported, Why: why}
}

// Type decodes the type at the offset of the type format string.
func (d *Decoder) Type(off int) (*Node, error) {
	if n, ok := d.memo[off]; ok {
		return n, nil
	}
	b, err := d.u8(off)
	if err != nil {
		return nil, err
	}
	fc := FC(b)
	n := &Node{Off: off, FC: fc}
	// register before the children are decoded: the types can be recursive.
	d.memo[off] = n
	if err := d.decode(n); err != nil {
		return nil, fmt.Errorf("%s at %d: %w", fcNames[fc], off, err)
	}
	return n, nil
}

func (d *Decoder) decode(n *Node) error {
	off, fc := n.Off, n.FC
	switch {
	case IsBase(fc):
		n.Kind, n.Align, n.Size = KBase, BaseSize(fc), BaseSize(fc)
		return nil
	}
	switch fc {
	case FC_RP, FC_UP, FC_OP, FC_FP:
		return d.pointer(n, off)
	case FC_STRUCT, FC_PSTRUCT, FC_CSTRUCT, FC_CPSTRUCT, FC_CVSTRUCT, FC_BOGUS_STRUCT:
		return d.structure(n)
	case FC_SMFARRAY, FC_LGFARRAY, FC_CARRAY, FC_CVARRAY, FC_SMVARRAY, FC_LGVARRAY, FC_BOGUS_ARRAY:
		return d.array(n)
	case FC_CSTRING, FC_WSTRING, FC_C_CSTRING, FC_C_WSTRING, FC_C_BSTRING, FC_C_SSTRING, FC_BSTRING, FC_SSTRING:
		return d.str(n)
	case FC_ENCAPSULATED_UNION, FC_NON_ENCAPSULATED_UNION:
		return d.union(n)
	case FC_IP:
		n.Kind = KInterface
		if x, _ := d.u8(off + 1); FC(x) == FC_CONSTANT_IID {
			if off+18 <= len(d.Fmt) {
				n.IID = d.Fmt[off+2 : off+18]
			}
		}
		return nil
	case FC_BIND_CONTEXT:
		n.Kind = KContext
		return nil
	case FC_USER_MARSHAL:
		n.Kind = KUserMarshal
		rel, err := d.i16(off + 8)
		if err != nil {
			return err
		}
		e, err := d.Type(off + 8 + rel)
		if err != nil {
			return err
		}
		n.Elem = e
		n.Size, _ = d.u16(off + 4)
		return nil
	case FC_RANGE:
		// FC_RANGE flags(base type) low(4) high(4)
		x, err := d.u8(off + 1)
		if err != nil {
			return err
		}
		n.Kind, n.FC = KBase, FC(x&0x0f)
		n.Align, n.Size = BaseSize(n.FC), BaseSize(n.FC)
		return nil
	}
	n.Kind, n.Why = KUnsupported, "format character "+fcNames[fc]
	return nil
}

func (d *Decoder) pointer(n *Node, off int) error {
	n.Kind = KPointer
	flags, err := d.u8(off + 1)
	if err != nil {
		return err
	}
	n.PtrFlags = flags
	if flags&0x08 != 0 { // FC_SIMPLE_POINTER: base type, FC_PAD
		x, err := d.u8(off + 2)
		if err != nil {
			return err
		}
		n.Elem = Base(FC(x))
		return nil
	}
	rel, err := d.i16(off + 2)
	if err != nil {
		return err
	}
	e, err := d.Type(off + 2 + rel)
	if err != nil {
		return err
	}
	n.Elem = e
	return nil
}

// ptrInstance reads a pointer description of 4 bytes at o: the pointer node.
func (d *Decoder) ptrInstance(o int) (*Node, error) {
	b, err := d.u8(o)
	if err != nil {
		return nil, err
	}
	n := &Node{Off: o, FC: FC(b)}
	if err := d.pointer(n, o); err != nil {
		return nil, err
	}
	return n, nil
}

// ptrInst is a pointer of a pointer layout and the offset of its slot in memory.
type ptrInst struct {
	Mem  int
	Node *Node
}

// pointerLayout decodes the pointer layout at o (FC_PP) and returns the pointers in the order of the
// description and the offset after the layout.
func (d *Decoder) pointerLayout(o int) ([]ptrInst, int, error) {
	if b, _ := d.u8(o); FC(b) != FC_PP {
		return nil, o, nil
	}
	var ptrs []ptrInst
	q := o + 2
	for {
		b, err := d.u8(q)
		if err != nil {
			return nil, 0, err
		}
		switch FC(b) {
		case FC_END:
			return ptrs, q + 1, nil
		case FC_NO_REPEAT: // FC_NO_REPEAT FC_PAD mem(2) buf(2) pointer(4)
			mem, err := d.u16(q + 2)
			if err != nil {
				return nil, 0, err
			}
			p, err := d.ptrInstance(q + 6)
			if err != nil {
				return nil, 0, err
			}
			ptrs = append(ptrs, ptrInst{mem, p})
			q += 10
		case FC_FIXED_REPEAT: // type pad iterations(2) increment(2) offset_to_array(2) number(2) { mem(2) buf(2) pointer(4) }
			cnt, err := d.u16(q + 8)
			if err != nil {
				return nil, 0, err
			}
			q += 10
			for k := 0; k < cnt; k++ {
				mem, err := d.u16(q)
				if err != nil {
					return nil, 0, err
				}
				p, err := d.ptrInstance(q + 4)
				if err != nil {
					return nil, 0, err
				}
				ptrs = append(ptrs, ptrInst{mem, p})
				q += 8
			}
		case FC_VARIABLE_REPEAT: // type flag increment(2) offset_to_array(2) number(2) { ... }
			cnt, err := d.u16(q + 6)
			if err != nil {
				return nil, 0, err
			}
			q += 8
			for k := 0; k < cnt; k++ {
				mem, err := d.u16(q)
				if err != nil {
					return nil, 0, err
				}
				p, err := d.ptrInstance(q + 4)
				if err != nil {
					return nil, 0, err
				}
				ptrs = append(ptrs, ptrInst{mem, p})
				q += 8
			}
		default:
			return nil, 0, fmt.Errorf("unknown pointer layout element %s", fcNames[FC(b)])
		}
	}
}

// members decodes a member layout up to FC_END; the memory offsets are counted from start.
func (d *Decoder) members(o int, ptrs []ptrInst, bogus int) ([]*Member, int, error) {
	var ms []*Member
	mem := 0
	nextPtr := 0
	for {
		b, err := d.u8(o)
		if err != nil {
			return nil, 0, err
		}
		fc := FC(b)
		switch {
		case fc == FC_END:
			return ms, o + 1, nil
		case IsBase(fc):
			m := &Member{Node: Base(fc), Off: mem}
			// a pointer slot of a pointer struct is a base type in the member layout: the pointer layout
			// tells by the offset.
			for _, pi := range ptrs {
				if pi.Mem == mem {
					m = &Member{Pointer: true, Node: pi.Node, Off: mem}
					break
				}
			}
			mem += BaseSize(fc)
			ms = append(ms, m)
			o++
		case fc == FC_POINTER:
			m := &Member{Pointer: true, Off: mem}
			for _, pi := range ptrs {
				if pi.Mem == mem {
					m.Node = pi.Node
					break
				}
			}
			if m.Node == nil && nextPtr < len(ptrs) {
				m.Node = ptrs[nextPtr].Node
			}
			if m.Node == nil && bogus > 0 {
				// the pointer layout of a bogus structure is the run of the pointer descriptions.
				pn, err := d.ptrInstance(bogus + 4*nextPtr)
				if err != nil {
					return nil, 0, err
				}
				m.Node = pn
			}
			nextPtr++
			mem += d.PtrSize
			ms = append(ms, m)
			o++
		case fc == FC_EMBEDDED_COMPLEX:
			rel, err := d.i16(o + 2)
			if err != nil {
				return nil, 0, err
			}
			t, err := d.Type(o + 2 + rel)
			if err != nil {
				return nil, 0, err
			}
			ms = append(ms, &Member{Node: t, Off: mem})
			mem += t.Size
			o += 4
		case fc >= FC_STRUCTPAD1 && fc <= FC_STRUCTPAD7:
			mem += int(fc-FC_STRUCTPAD1) + 1
			o++
		case fc == FC_ALIGNM2 || fc == FC_ALIGNM4 || fc == FC_ALIGNM8 || fc == FC_PAD:
			o++
		default:
			return nil, 0, fmt.Errorf("unknown member layout element %s", fcNames[fc])
		}
	}
}

func (d *Decoder) structure(n *Node) error {
	n.Kind = KStruct
	off := n.Off
	align, err := d.u8(off + 1)
	if err != nil {
		return err
	}
	size, err := d.u16(off + 2)
	if err != nil {
		return err
	}
	n.Align, n.Size = int(align)+1, size
	p := off + 4
	var ptrs []ptrInst
	bogusPtrs := 0
	switch n.FC {
	case FC_STRUCT:
	case FC_PSTRUCT:
		if ptrs, p, err = d.pointerLayout(p); err != nil {
			return err
		}
	case FC_CSTRUCT, FC_CPSTRUCT, FC_CVSTRUCT:
		rel, err := d.i16(p)
		if err != nil {
			return err
		}
		if rel != 0 {
			if n.ConfArray, err = d.Type(p + rel); err != nil {
				return err
			}
		}
		p += 2
		if ptrs, p, err = d.pointerLayout(p); err != nil {
			return err
		}
	case FC_BOGUS_STRUCT:
		rel, err := d.i16(p)
		if err != nil {
			return err
		}
		if rel != 0 {
			if n.ConfArray, err = d.Type(p + rel); err != nil {
				return err
			}
		}
		prel, err := d.i16(p + 2)
		if err != nil {
			return err
		}
		if prel != 0 {
			bogusPtrs = p + 2 + prel
		}
		p += 4
	}
	n.Members, _, err = d.members(p, ptrs, bogusPtrs)
	return err
}

func (d *Decoder) corr(o int) (*Corr, error) {
	if o < 0 || o+d.CorrSize > len(d.Fmt) {
		return nil, fmt.Errorf("correlation descriptor out of range")
	}
	raw := d.Fmt[o : o+d.CorrSize]
	c := &Corr{Raw: raw, Type: raw[0] & 0xf0, Base: FC(raw[0] & 0x0f), Op: FC(raw[1]), Offset: int16(binary.LittleEndian.Uint16(raw[2:]))}
	if c.IsConstant() {
		c.Const = int(raw[1])<<16 | int(binary.LittleEndian.Uint16(raw[2:]))
	}
	return c, nil
}

func (d *Decoder) array(n *Node) error {
	n.Kind = KArray
	off := n.Off
	align, err := d.u8(off + 1)
	if err != nil {
		return err
	}
	n.Align = int(align) + 1
	var p int
	switch n.FC {
	case FC_SMFARRAY:
		if n.Size, err = d.u16(off + 2); err != nil {
			return err
		}
		p = off + 4
	case FC_LGFARRAY:
		if n.Size, err = d.u32(off + 2); err != nil {
			return err
		}
		p = off + 6
	case FC_CARRAY:
		if n.ElemSize, err = d.u16(off + 2); err != nil {
			return err
		}
		if n.Conf, err = d.corr(off + 4); err != nil {
			return err
		}
		p = off + 4 + d.CorrSize
	case FC_CVARRAY:
		if n.ElemSize, err = d.u16(off + 2); err != nil {
			return err
		}
		if n.Conf, err = d.corr(off + 4); err != nil {
			return err
		}
		if n.Var, err = d.corr(off + 4 + d.CorrSize); err != nil {
			return err
		}
		p = off + 4 + 2*d.CorrSize
	case FC_SMVARRAY:
		if n.Size, err = d.u16(off + 2); err != nil {
			return err
		}
		// MIDL writes number_of_elements as a short here (not the long of the documentation).
		if n.Elems, err = d.u16(off + 4); err != nil {
			return err
		}
		if n.ElemSize, err = d.u16(off + 6); err != nil {
			return err
		}
		if n.Var, err = d.corr(off + 8); err != nil {
			return err
		}
		p = off + 8 + d.CorrSize
	case FC_LGVARRAY:
		if n.Size, err = d.u32(off + 2); err != nil {
			return err
		}
		if n.Elems, err = d.u32(off + 6); err != nil {
			return err
		}
		if n.ElemSize, err = d.u16(off + 10); err != nil {
			return err
		}
		if n.Var, err = d.corr(off + 12); err != nil {
			return err
		}
		p = off + 12 + d.CorrSize
	case FC_BOGUS_ARRAY:
		if n.Elems, err = d.u16(off + 2); err != nil {
			return err
		}
		if n.Conf, err = d.corr(off + 4); err != nil {
			return err
		}
		if n.Var, err = d.corr(off + 4 + d.CorrSize); err != nil {
			return err
		}
		p = off + 4 + 2*d.CorrSize
	}
	var ptrs []ptrInst
	if n.FC != FC_BOGUS_ARRAY {
		if ptrs, p, err = d.pointerLayout(p); err != nil {
			return err
		}
	}
	var ms []*Member
	if n.FC == FC_BOGUS_ARRAY {
		ms, err = d.bogusElement(p)
	} else {
		ms, _, err = d.members(p, ptrs, 0)
	}
	if err != nil {
		return err
	}
	if len(ms) == 1 && ms[0].Node != nil {
		n.Elem = ms[0].Node
	} else if len(ms) > 0 {
		n.Elem = &Node{Off: p, Kind: KStruct, Members: ms}
	}
	if n.ElemSize == 0 && n.Elem != nil {
		n.ElemSize = n.Elem.Size
	}
	if (n.FC == FC_SMFARRAY || n.FC == FC_LGFARRAY) && n.Elem != nil && n.Elem.Size > 0 {
		n.Elems = n.Size / n.Elem.Size
	}
	return nil
}

// bogusElement decodes the element of an FC_BOGUS_ARRAY: one type, then FC_END.
func (d *Decoder) bogusElement(o int) ([]*Member, error) {
	b, err := d.u8(o)
	if err != nil {
		return nil, err
	}
	fc := FC(b)
	switch {
	case IsBase(fc):
		return []*Member{{Node: Base(fc)}}, nil
	case fc == FC_POINTER:
		return []*Member{{Pointer: true, Node: &Node{Off: o, Kind: KPointer}}}, nil
	case fc == FC_EMBEDDED_COMPLEX:
		rel, err := d.i16(o + 2)
		if err != nil {
			return nil, err
		}
		t, err := d.Type(o + 2 + rel)
		if err != nil {
			return nil, err
		}
		return []*Member{{Node: t}}, nil
	}
	return []*Member{{Node: unsupported(o, fc, "bogus array element "+fcNames[fc])}}, nil
}

func (d *Decoder) str(n *Node) error {
	n.Kind = KString
	off := n.Off
	switch n.FC {
	case FC_WSTRING, FC_C_WSTRING:
		n.Wide = true
	}
	n.Align = 1
	if n.Wide {
		n.Align = 2
	}
	switch n.FC {
	case FC_CSTRING, FC_WSTRING, FC_BSTRING, FC_SSTRING:
		x, err := d.u8(off + 1)
		if err != nil {
			return err
		}
		if FC(x) == FC_STRING_SIZED {
			c, err := d.corr(off + 2)
			if err != nil {
				return err
			}
			n.Conf = c
			return nil
		}
		sz, err := d.u16(off + 2)
		n.Elems = sz
		return err
	default: // C_*STRING
		x, err := d.u8(off + 1)
		if err != nil {
			return err
		}
		if FC(x) == FC_STRING_SIZED {
			c, err := d.corr(off + 2)
			n.Conf = c
			return err
		}
	}
	return nil
}

func (d *Decoder) union(n *Node) error {
	n.Kind = KUnion
	off := n.Off
	sw, err := d.u8(off + 1)
	if err != nil {
		return err
	}
	n.Switch = FC(sw & 0x0f)
	var desc int
	if n.FC == FC_ENCAPSULATED_UNION {
		n.Size, err = d.u16(off + 2)
		if err != nil {
			return err
		}
		desc = off + 4
	} else {
		if n.Conf, err = d.corr(off + 2); err != nil {
			return err
		}
		rel, err := d.i16(off + 2 + d.CorrSize)
		if err != nil {
			return err
		}
		desc = off + 2 + d.CorrSize + rel
		if n.Size, err = d.u16(desc); err != nil {
			return err
		}
		desc += 2
	}
	cnt, err := d.u16(desc)
	if err != nil {
		return err
	}
	cnt &= 0x0fff
	p := desc + 2
	for k := 0; k < cnt; k++ {
		c, err := d.u32(p)
		if err != nil {
			return err
		}
		a, err := d.arm(p + 4)
		if err != nil {
			return err
		}
		a.Case = uint32(c)
		n.Arms = append(n.Arms, a)
		p += 6
	}
	def, err := d.arm(p)
	if err != nil {
		return err
	}
	// 0xffff: no default arm; 0: an empty default arm.
	if v, _ := d.u16(p); v != 0xffff {
		def.Default = true
		n.Arms = append(n.Arms, def)
	}
	return nil
}

func (d *Decoder) arm(o int) (*Arm, error) {
	v, err := d.u16(o)
	if err != nil {
		return nil, err
	}
	a := &Arm{}
	switch {
	case v == 0 || v == 0xffff:
	case v&0xff00 == 0x8000:
		a.Node = Base(FC(v & 0xff))
	default:
		rel := int(int16(v))
		if a.Node, err = d.Type(o + rel); err != nil {
			return nil, err
		}
	}
	return a, nil
}
