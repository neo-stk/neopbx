package main

import (
	"bytes"
	"debug/pe"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A program linked with the .syso says who made it and what it is.
func TestTheLinkedProgramCarriesItsVersionDetails(t *testing.T) {
	dir := t.TempDir()
	numbers, err := parseVersion("1.2.3-rc.4")
	if err != nil || numbers != [4]uint16{1, 2, 3, 0} {
		t.Fatalf("%v %v", numbers, err)
	}
	info := versionInfo(numbers, [][2]string{{"CompanyName", "NeoPBX"}, {"ProductVersion", "1.2.3-rc.4"}})
	for name, content := range map[string][]byte{
		"go.mod":                     []byte("module x\n\ngo 1.24\n"),
		"main.go":                    []byte("package main\n\nfunc main() {}\n"),
		"version_windows_amd64.syso": object(info),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	build := exec.Command("go", "build", "-o", "x.exe", ".")
	build.Dir = dir
	build.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0", "GOFLAGS=")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	f, err := pe.Open(filepath.Join(dir, "x.exe"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	section := f.Section(".rsrc")
	if section == nil {
		t.Fatal("no resources in the program")
	}
	b, err := section.Data()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"VS_VERSION_INFO", "NeoPBX", "1.2.3-rc.4"} {
		if !bytes.Contains(b, text(want)) {
			t.Errorf("%q is missing", want)
		}
	}
	if o, ok := f.OptionalHeader.(*pe.OptionalHeader64); !ok || o.DataDirectory[pe.IMAGE_DIRECTORY_ENTRY_RESOURCE].VirtualAddress != section.VirtualAddress {
		t.Error("the program's header does not name the resources")
	}
}
