// Command clidocs writes the reference of the neopbx command line as
// Markdown, from the same command table the command line runs on
// (pbxcli/commands.json):
//
//	go run ./cmd/clidocs -out /tmp/clidocs -version 0.1.0
//
// It writes index.md (usage, sign-in, the groups, the flags every command
// has, the environment, the exit statuses), one <group>.md per group with
// every command, excluded.md with the routes the command line leaves out
// and why, and commands.json, what `neopbx describe` prints. The website's
// cli-reference.ts runs it and takes the pages from there; the repository
// keeps no copy. -out removes the .md and .json files it does not write,
// so a group that is gone loses its page.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/neo-stk/neopbx/neopbx-server/pbxcli"
)

func main() {
	out := flag.String("out", "", "the folder to write the pages to")
	version := flag.String("version", "", "the version to name in commands.json")
	flag.Parse()
	if *out == "" || flag.NArg() > 0 {
		fmt.Fprintln(os.Stderr, "usage: go run ./cmd/clidocs -out DIR [-version VERSION]")
		os.Exit(2)
	}
	if err := write(*out, *version); err != nil {
		fmt.Fprintln(os.Stderr, "clidocs:", err)
		os.Exit(1)
	}
}

func write(dir, version string) error {
	t, err := pbxcli.Load()
	if err != nil {
		return err
	}
	files, err := t.Reference(version)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	old, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range old {
		name := e.Name()
		if _, keep := files[name]; !keep && !e.IsDir() && (strings.HasSuffix(name, ".md") || strings.HasSuffix(name, ".json")) {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				return err
			}
		}
	}
	for _, name := range pbxcli.ReferenceNames(files) {
		if err := os.WriteFile(filepath.Join(dir, name), files[name], 0o644); err != nil {
			return err
		}
	}
	d := t.Describe(version)
	fmt.Printf("wrote %d files to %s: %d commands in %d groups, %d routes left out\n",
		len(files), dir, d.Counts["commands"], d.Counts["groups"], d.Counts["excluded"])
	return nil
}
