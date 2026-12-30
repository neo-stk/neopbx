package widget

import (
	"bytes"
	"embed"
	"io/fs"
	"path"
	"strings"
)

// Assets are the widget's files the server hands to websites: the script
// (assets/widget.js), the call script it loads when a visitor calls
// (assets/call.js) and its own texts per language (assets/lang). They are
// plain JavaScript without a build step and without dependencies;
// docs/live-chat.md describes them.
//
//go:embed assets
var Assets embed.FS

// Asset is a file of Assets as a website gets it: a script without the
// lines that are only a comment and without indentation, which is a sixth
// of its size on the way; anything else as it is.
func Asset(name string) ([]byte, error) {
	b, err := fs.ReadFile(Assets, path.Join("assets", name))
	if err != nil || !strings.HasSuffix(name, ".js") {
		return b, err
	}
	return compact(b), nil
}

// compact takes whole lines out and keeps every line break between the
// others, so nothing moves onto the line before it. The scripts hold no
// text over several lines (TestTheWidgetScriptsCanBeCompacted).
func compact(src []byte) []byte {
	out := make([]byte, 0, len(src))
	for line := range bytes.Lines(src) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 || bytes.HasPrefix(line, []byte("//")) {
			continue
		}
		out = append(append(out, line...), '\n')
	}
	return out
}
