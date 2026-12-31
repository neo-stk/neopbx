// Command winversion writes a Windows program's version details as a .syso file, which the Go linker
// takes from the program's folder: who made it, what it is and its version, as Windows shows them in
// the file's properties and in the Task Manager.
//
//	winversion -version 1.2.3-rc.1 -description "NeoPBX Fax" -name neopbx-fax-printer.exe -arch amd64 -out DIR/version_windows_amd64.syso
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"unicode/utf16"
)

func main() {
	version := flag.String("version", "", "X.Y.Z, or X.Y.Z-rc.N")
	description := flag.String("description", "", "what the program is")
	name := flag.String("name", "", "the program's file name")
	arch := flag.String("arch", "amd64", "the program's processor: amd64 or arm64")
	out := flag.String("out", "", "the .syso file")
	flag.Parse()
	numbers, err := parseVersion(*version)
	if err != nil || *description == "" || *name == "" || *out == "" || machines[*arch] == [2]uint16{} {
		flag.Usage()
		os.Exit(2)
	}
	resource := versionInfo(numbers, [][2]string{
		{"CompanyName", "NeoPBX"},
		{"FileDescription", *description},
		{"FileVersion", *version},
		{"InternalName", *name},
		{"LegalCopyright", "NeoPBX contributors, AGPL-3.0-or-later"},
		{"OriginalFilename", *name},
		{"ProductName", "NeoPBX"},
		{"ProductVersion", *version},
	})
	if err := os.WriteFile(*out, object(*arch, resource), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "winversion:", err)
		os.Exit(1)
	}
}

var versionRE = regexp.MustCompile(`^(\d+)\.(\d+)\.(\d+)(?:-[0-9A-Za-z.-]+)?$`)

// parseVersion is the version's three numbers and a fourth, 0: Windows takes nothing else.
func parseVersion(v string) ([4]uint16, error) {
	var out [4]uint16
	m := versionRE.FindStringSubmatch(v)
	if m == nil {
		return out, fmt.Errorf("not a version: %q", v)
	}
	for i := range 3 {
		n, err := strconv.ParseUint(m[i+1], 10, 16)
		if err != nil {
			return out, err
		}
		out[i] = uint16(n)
	}
	return out, nil
}

func text(s string) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.LittleEndian, append(utf16.Encode([]rune(s)), 0))
	return b.Bytes()
}

func pad(b []byte) []byte {
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

// block is one node of a version resource: its length, its value's length (in characters for text),
// whether that is text, its name, the value and the nodes in it, each at a multiple of four bytes.
func block(name string, value []byte, isText bool, children ...[]byte) []byte {
	b := append(make([]byte, 6), text(name)...)
	n := len(value)
	if isText {
		n /= 2
	}
	b = pad(b)
	if len(value) > 0 {
		b = append(b, value...)
	}
	for _, c := range children {
		b = append(pad(b), c...)
	}
	binary.LittleEndian.PutUint16(b, uint16(len(b)))
	binary.LittleEndian.PutUint16(b[2:], uint16(n))
	if isText {
		binary.LittleEndian.PutUint16(b[4:], 1)
	}
	return b
}

// versionInfo is a VS_VERSIONINFO resource in American English and Unicode.
func versionInfo(v [4]uint16, values [][2]string) []byte {
	high, low := uint32(v[0])<<16|uint32(v[1]), uint32(v[2])<<16|uint32(v[3])
	var fixed bytes.Buffer
	_ = binary.Write(&fixed, binary.LittleEndian, []uint32{
		0xFEEF04BD, 0x10000, high, low, high, low,
		0x3F, 0, // no flags
		0x40004, 1, 0, // Windows NT, a program
		0, 0,
	})
	var table [][]byte
	for _, kv := range values {
		table = append(table, block(kv[0], text(kv[1]), true))
	}
	return block("VS_VERSION_INFO", fixed.Bytes(), false,
		block("StringFileInfo", nil, true, block("040904B0", nil, true, table...)),
		block("VarFileInfo", nil, true, block("Translation", []byte{0x09, 0x04, 0xB0, 0x04}, false)))
}

// machines are the processors an object can be for: the file header's machine and the relocation that is
// an address without the image's base (IMAGE_REL_AMD64_ADDR32NB, IMAGE_REL_ARM64_ADDR32NB).
var machines = map[string][2]uint16{"amd64": {0x8664, 3}, "arm64": {0xAA64, 2}}

// object is a COFF object for the processor arch with one section, .rsrc, that holds the version resource
// (type 16, name 1, language 1033) and one relocation: the resource's address, which the linker fills in.
func object(arch string, resource []byte) []byte {
	const (
		headerSize  = 20 + 40
		treeSize    = 3*(16+8) + 16
		entryOffset = 3 * (16 + 8)
	)
	le := binary.LittleEndian
	directory := func(id, target uint32) []byte {
		b := make([]byte, 24)
		le.PutUint16(b[14:], 1) // one entry, by number
		le.PutUint32(b[16:], id)
		le.PutUint32(b[20:], target)
		return b
	}
	const deeper = 1 << 31
	data := append(directory(16, 24|deeper), directory(1, 48|deeper)...)
	data = append(data, directory(1033, entryOffset)...)
	leaf := make([]byte, 16)
	le.PutUint32(leaf, treeSize)
	le.PutUint32(leaf[4:], uint32(len(resource)))
	data = append(append(data, leaf...), resource...)
	data = pad(data)

	var b bytes.Buffer
	relocations := uint32(headerSize + len(data))
	symbols := relocations + 10
	write := func(v ...any) {
		for _, x := range v {
			_ = binary.Write(&b, le, x)
		}
	}
	// The file: one section, one symbol
	write(machines[arch][0], uint16(1), uint32(0), symbols, uint32(1), uint16(0), uint16(0))
	// The section: initialized data, readable
	write([8]byte{'.', 'r', 's', 'r', 'c'}, uint32(0), uint32(0), uint32(len(data)), uint32(headerSize), relocations,
		uint32(0), uint16(1), uint16(0), uint32(0x40000040))
	b.Write(data)
	// The address, against the section's symbol
	write(uint32(entryOffset), uint32(0), machines[arch][1])
	write([8]byte{'.', 'r', 's', 'r', 'c'}, uint32(0), int16(1), uint16(0), uint8(3), uint8(0))
	write(uint32(4)) // an empty string table
	return b.Bytes()
}
