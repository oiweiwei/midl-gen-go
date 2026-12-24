package ndrbin

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/oiweiwei/midl-gen-go/midl/uuid"
)

var ndr20 = uuid.MustParse("8a885d04-1ceb-11c9-9fe8-08002b104860")

func uuidKey(u *uuid.UUID) []byte { return u.EncodeBinary() }

// Interface is an RPC server interface found in an image together with the format strings its stub uses.
type Interface struct {
	Image *Image
	// ID is the interface UUID, Major and Minor its version.
	ID           uuid.UUID
	Major, Minor uint16
	// TypeFmt is the type format string, ProcFmt the procedure format string; both run to the end of the image
	// section: they are read at the offsets the procedures refer to, never scanned.
	TypeFmt, ProcFmt []byte
	// procOffsetsVA is the FmtStringOffset table: the offset of the procedure of an opnum in ProcFmt.
	// Its length is not recorded in the image, use Count to bound it.
	procOffsetsVA uint64
	// offsets is the offset table of an interface that was not read from an image (tests).
	offsets []int
	// Robust is true if the procedures carry the new correlation descriptors (the /robust switch):
	// they are 6 bytes, not 4.
	Robust bool
	// Object is true for the procedures of a COM interface (Oi_OBJECT_PROC).
	Object bool
	// X64 is true for a 64 bit image (or a fixture of one).
	X64 bool
	// VA is the address of the RPC_SERVER_INTERFACE, for the reports.
	VA uint64
}

func (i *Interface) String() string {
	return fmt.Sprintf("%s v%d.%d", i.ID.String(), i.Major, i.Minor)
}

// FindInterfaces returns the RPC server interfaces of the image: every RPC_SERVER_INTERFACE whose
// transfer syntax is NDR20 and that has interpreter information (a MIDL generated, interpreted stub).
func FindInterfaces(img *Image) []*Interface {
	var out []*Interface
	key := append(uuidKey(ndr20), 2, 0, 0, 0)
	length := uint32(0x44)
	interp := 0x3c
	if img.Is64 {
		length, interp = 0x60, 0x50
	}
	for off := 0; ; {
		k := bytes.Index(img.Data[off:], key)
		if k < 0 {
			break
		}
		at := off + k
		off = at + 1
		start := at - 24
		if start < 0 || binary.LittleEndian.Uint32(img.Data[start:]) != length {
			continue
		}
		va, ok := img.VA(start)
		if !ok {
			continue
		}
		ip, ok := img.Ptr(va + uint64(interp))
		if !ok || ip == 0 {
			continue // client interface or no interpreter info.
		}
		i := &Interface{Image: img, VA: va, X64: img.Is64}
		if err := i.ID.DecodeBinary(img.Data[start+4 : start+20]); err != nil {
			continue
		}
		i.Major = binary.LittleEndian.Uint16(img.Data[start+20:])
		i.Minor = binary.LittleEndian.Uint16(img.Data[start+22:])
		if err := i.load(ip); err != nil {
			continue
		}
		out = append(out, i)
	}
	return out
}

// load reads the MIDL_SERVER_INFO at address si.
func (i *Interface) load(si uint64) error {
	img := i.Image
	ps := uint64(img.PtrSize())
	field := func(n int) uint64 { v, _ := img.Ptr(si + uint64(n)*ps); return v }
	stub, procs, offs := field(0), field(2), field(3)
	nCount, _ := img.U32(si + 6*ps)
	syn := field(7)
	var fmtVA uint64
	if nCount > 0 && syn != 0 {
		// several transfer syntaxes: take NDR20.
		entry := 20 + 7*img.PtrSize()
		if img.Is64 {
			entry = 24 + 7*8
		}
		found := false
		for n := 0; n < int(nCount); n++ {
			e := syn + uint64(n*entry)
			b, ok := img.Bytes(e, 20)
			if !ok {
				return fmt.Errorf("syntax info out of image")
			}
			if bytes.Equal(b[:16], uuidKey(ndr20)) && binary.LittleEndian.Uint16(b[16:]) == 2 {
				base := e + 20
				if img.Is64 {
					base = e + 24
				}
				rd := func(k int) uint64 { v, _ := img.Ptr(base + uint64(k)*ps); return v }
				procs, offs, fmtVA = rd(1), rd(2), rd(3)
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("no NDR20 syntax info")
		}
	}
	if fmtVA == 0 {
		var ok bool
		fmtVA, ok = img.Ptr(stub + 8*ps)
		if !ok {
			return fmt.Errorf("stub descriptor out of image")
		}
	}
	var ok bool
	if i.TypeFmt, ok = i.tail(fmtVA); !ok {
		return fmt.Errorf("type format string out of image")
	}
	if i.ProcFmt, ok = i.tail(procs); !ok {
		return fmt.Errorf("procedure format string out of image")
	}
	i.procOffsetsVA = offs
	return nil
}

// tail returns the bytes from va to the end of its section.
func (i *Interface) tail(va uint64) ([]byte, bool) {
	o, ok := i.Image.Offset(va)
	if !ok {
		return nil, false
	}
	end := len(i.Image.Data)
	for _, s := range i.Image.secs {
		if o >= int(s.off) && o < int(s.off)+int(s.size) && int(s.off)+int(s.size) < end {
			end = int(s.off) + int(s.size)
		}
	}
	return i.Image.Data[o:end], true
}

// ProcOffset returns the offset in Proc of the procedure with the opnum.
func (i *Interface) ProcOffset(opnum int) (int, bool) {
	if i.offsets != nil {
		if opnum < len(i.offsets) {
			return i.offsets[opnum], true
		}
		return 0, false
	}
	b, ok := i.Image.Bytes(i.procOffsetsVA+uint64(opnum)*2, 2)
	if !ok {
		return 0, false
	}
	return int(binary.LittleEndian.Uint16(b)), true
}

// Describe is a one line description for listings.
func (i *Interface) Describe() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s (rpc_server_interface at %#x, type string %d bytes in section)", i, i.VA, len(i.TypeFmt))
	return sb.String()
}

func (i *Interface) ptrSize() int {
	if i.X64 {
		return 8
	}
	return 4
}
