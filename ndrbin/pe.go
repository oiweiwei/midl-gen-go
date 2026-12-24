// Package ndrbin reads the NDR format strings that MIDL compiled into a Windows binary (a server stub, or a
// proxy/stub DLL) and describes the wire shape of every operation parameter, so that it can be compared to
// what an IDL file and the code generated from it say.
package ndrbin

import (
	"debug/pe"
	"encoding/binary"
	"fmt"
	"os"
)

// Image is a PE file with the sections mapped by their relative virtual address.
type Image struct {
	Path string
	Data []byte
	// Base is the preferred image base; the pointers in the stub data are absolute addresses relative to it.
	Base uint64
	// Is64 is true for PE32+.
	Is64 bool
	secs []section
}

type section struct{ va, size, off uint32 }

// Open reads the PE file.
func Open(path string) (*Image, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(path, data)
}

// Parse parses the PE file in data.
func Parse(path string, data []byte) (*Image, error) {
	f, err := pe.NewFile(bytesReaderAt(data))
	if err != nil {
		return nil, fmt.Errorf("ndrbin: %s: %w", path, err)
	}
	img := &Image{Path: path, Data: data}
	switch oh := f.OptionalHeader.(type) {
	case *pe.OptionalHeader32:
		img.Base = uint64(oh.ImageBase)
	case *pe.OptionalHeader64:
		img.Base, img.Is64 = oh.ImageBase, true
	default:
		return nil, fmt.Errorf("ndrbin: %s: no optional header", path)
	}
	for _, s := range f.Sections {
		size := s.VirtualSize
		if s.Size > size {
			size = s.Size
		}
		img.secs = append(img.secs, section{s.VirtualAddress, size, s.Offset})
	}
	return img, nil
}

type bytesReaderAt []byte

func (b bytesReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(b)) {
		return 0, fmt.Errorf("EOF")
	}
	n := copy(p, b[off:])
	if n < len(p) {
		return n, fmt.Errorf("EOF")
	}
	return n, nil
}

// PtrSize is the size of a pointer in the image.
func (i *Image) PtrSize() int {
	if i.Is64 {
		return 8
	}
	return 4
}

// Offset returns the file offset of the absolute address va.
func (i *Image) Offset(va uint64) (int, bool) {
	if va < i.Base {
		return 0, false
	}
	rva := va - i.Base
	for _, s := range i.secs {
		if rva >= uint64(s.va) && rva < uint64(s.va)+uint64(s.size) {
			o := int(s.off) + int(rva-uint64(s.va))
			if o < len(i.Data) {
				return o, true
			}
		}
	}
	return 0, false
}

// VA returns the absolute address of the file offset off.
func (i *Image) VA(off int) (uint64, bool) {
	for _, s := range i.secs {
		if off >= int(s.off) && off < int(s.off)+int(s.size) {
			return i.Base + uint64(s.va) + uint64(off-int(s.off)), true
		}
	}
	return 0, false
}

// Bytes returns n bytes at the absolute address va.
func (i *Image) Bytes(va uint64, n int) ([]byte, bool) {
	o, ok := i.Offset(va)
	if !ok || o+n > len(i.Data) {
		return nil, false
	}
	return i.Data[o : o+n], true
}

// Ptr reads the pointer at the absolute address va.
func (i *Image) Ptr(va uint64) (uint64, bool) {
	b, ok := i.Bytes(va, i.PtrSize())
	if !ok {
		return 0, false
	}
	if i.Is64 {
		return binary.LittleEndian.Uint64(b), true
	}
	return uint64(binary.LittleEndian.Uint32(b)), true
}

// U32 reads the 32 bit value at the absolute address va.
func (i *Image) U32(va uint64) (uint32, bool) {
	b, ok := i.Bytes(va, 4)
	if !ok {
		return 0, false
	}
	return binary.LittleEndian.Uint32(b), true
}
