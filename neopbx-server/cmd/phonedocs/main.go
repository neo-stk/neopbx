// Command phonedocs writes the tables of supported phone models, one file
// per vendor in docs/provisioning/<vendor>.md, from the catalog
// (provisioning/vendors):
//
//	go run ./cmd/phonedocs
//
// It removes a generated file whose vendor is gone and leaves every other
// file alone. A test in package provisioning fails when a file is not what
// the catalog says.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/neo-stk/neopbx/neopbx-server/provisioning"
)

func main() {
	dir := flag.String("dir", filepath.Join("..", provisioning.ModelsDocDir), "the folder of the tables")
	flag.Parse()
	if err := write(*dir); err != nil {
		fmt.Fprintln(os.Stderr, "phonedocs:", err)
		os.Exit(1)
	}
}

func write(dir string) error {
	c, err := provisioning.LoadCatalog()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	files := provisioning.ModelsDocs(c)
	old, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range old {
		if _, keep := files[e.Name()]; keep || e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		raw, err := os.ReadFile(path)
		if err == nil && strings.HasPrefix(string(raw), provisioning.ModelsDocMarker) {
			if err := os.Remove(path); err != nil {
				return err
			}
		}
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			return err
		}
	}
	return nil
}
