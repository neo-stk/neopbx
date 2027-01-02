// Package static holds the console's own files, which ship with every
// release and are built into the binary. files/ has
//
//	lang/       the language files (<code>.json, package i18n)
//	themes/     the built-in theme presets
//
// Other parts own those folders and may not have filled them yet; an
// empty or missing folder is fine. The files are embedded where they are,
// so the source tree and the binary hold the same bytes. cmd/embed-webui
// records their modification times before go build (embedfs.Stamp), so
// the server answers for them with the same Last-Modified and ETag as for
// the files on disk. NEOPBX_STATIC_DIR reads a tree of the same shape from
// disk instead, for development.
//
// What the server writes never goes here: it stays in NEOPBX_DATA_DIR.
package static

import (
	"embed"
	"errors"
	"io/fs"
	"os"
	"sync"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/console/embedfs"
)

// files holds at least files/.gitkeep, so the folder embeds while lang/
// and themes/ are still empty.
//
//go:embed all:files
var files embed.FS

// Embedded is the tree in the binary, with the times cmd/embed-webui
// recorded; a file it recorded no time for has 1970-01-01.
var Embedded = sync.OnceValues(func() (fs.FS, error) {
	return embedfs.New(files, "files", time.Unix(0, 0))
})

// Files is the console's own files: the folder dir on disk when it is not
// empty (NEOPBX_STATIC_DIR), else the tree in the binary.
func Files(dir string) (fs.FS, error) {
	if dir != "" {
		info, err := os.Stat(dir)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, errors.New(dir + " is no folder")
		}
		return os.DirFS(dir), nil
	}
	return Embedded()
}

// Sub is the folder name of tree (lang, themes), or an empty tree when
// it does not exist.
func Sub(tree fs.FS, name string) fs.FS {
	if _, err := fs.Stat(tree, name); err != nil {
		return emptyFS{}
	}
	sub, err := fs.Sub(tree, name)
	if err != nil {
		return emptyFS{}
	}
	return sub
}

type emptyFS struct{}

func (emptyFS) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}
