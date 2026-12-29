package extkit

import (
	"embed"
	"io/fs"
)

//go:embed all:builtin/slate-cyan
var builtinSlateCyanFS embed.FS

// BuiltinThemeIDs lists the demo theme package IDs embedded in the binary.
var BuiltinThemeIDs = []string{"org.neopbx.theme.slate-cyan"}

// SlateCyanBundle returns the embedded Slate Cyan demo theme bundle and its
// deterministic .neopkg archive bytes.
func SlateCyanBundle() (*Bundle, []byte, error) {
	sub, err := fs.Sub(builtinSlateCyanFS, "builtin/slate-cyan")
	if err != nil {
		return nil, nil, err
	}
	raw, err := PackFS(sub)
	if err != nil {
		return nil, nil, err
	}
	b, err := OpenZip(raw)
	if err != nil {
		return nil, nil, err
	}
	return b, raw, nil
}
