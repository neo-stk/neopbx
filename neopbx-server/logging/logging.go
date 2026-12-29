// Package logging gives the server's log its form.
//
// Everything the server logs goes through the standard library's log
// package: log.Printf, Logf with the name of the part that speaks, and
// log/slog's default logger. Setup puts a writer behind it that adds the
// time, leaves out what is below the level, and writes text or JSON to the
// standard error output. Before Setup, in tests and in commands that never
// call it, the lines come out as package log writes them.
//
// The level of a line is the word it starts with: DEBUG, INFO, WARN, ERROR
// or FATAL. A line without one is info.
package logging

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"strings"
	"time"
)

// Logf writes a line of one part of the server, named by component. A line
// that is more or less than information starts with its level: "WARN: ...".
func Logf(component, format string, args ...any) {
	log.Print("[" + component + "] " + fmt.Sprintf(format, args...))
}

// Setup sets the form ("text" or "json") and the lowest level ("debug",
// "info", "warn" or "error") of every line from now on. It may be called
// again while the server runs. The settings are checked by package config;
// an unknown word here means text and info.
func Setup(format, level string) {
	setup(os.Stderr, format, level)
}

func setup(out io.Writer, format, level string) {
	lowest, ok := levels[strings.ToUpper(level)]
	if !ok {
		lowest = slog.LevelInfo
	}
	// slog's default logger hands its lines to package log as "WARN text
	// key=value", and drops what is below this level before it formats it
	slog.SetLogLoggerLevel(lowest)
	log.SetFlags(0)
	log.SetPrefix("")
	log.SetOutput(&writer{out: out, json: format == "json", lowest: lowest, now: time.Now})
}

const levelFatal = slog.LevelError + 4

// levels are the words a line may start with.
var levels = map[string]slog.Level{
	"DEBUG":   slog.LevelDebug,
	"INFO":    slog.LevelInfo,
	"WARN":    slog.LevelWarn,
	"WARNING": slog.LevelWarn,
	"ERROR":   slog.LevelError,
	"FATAL":   levelFatal,
}

// names are the levels as the JSON form writes them.
var names = map[slog.Level]string{
	slog.LevelDebug: "debug",
	slog.LevelInfo:  "info",
	slog.LevelWarn:  "warn",
	slog.LevelError: "error",
	levelFatal:      "fatal",
}

// writer is the output of package log, which calls Write once per line and
// never twice at the same time.
type writer struct {
	out    io.Writer
	json   bool
	lowest slog.Level
	now    func() time.Time
}

// entry is a line in the JSON form.
type entry struct {
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"`
	Component string `json:"component,omitempty"`
	Message   string `json:"message"`
}

func (w *writer) Write(p []byte) (int, error) {
	line := strings.TrimSuffix(string(p), "\n")
	component, message := splitComponent(line)
	level := levelOf(message)
	if level < w.lowest {
		return len(p), nil
	}
	// UTC with milliseconds, as every time in the API
	at := w.now().UTC().Format("2006-01-02T15:04:05.000Z")
	var b bytes.Buffer
	if w.json {
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(entry{at, names[level], component, message}); err != nil {
			return 0, err
		}
	} else {
		b.WriteString(at + " " + oneEntry.Replace(line) + "\n")
	}
	if _, err := w.out.Write(b.Bytes()); err != nil {
		return 0, err
	}
	return len(p), nil
}

// oneEntry keeps a message with line breaks recognizable as one entry in
// the text form: what a caller or a peer sent cannot pass for a line of its
// own, nor move the cursor of the terminal the log is read on.
var oneEntry = strings.NewReplacer("\n", "\n  ", "\r", `\r`, "\x1b", `\x1b`)

// splitComponent takes the "[component] " off a line.
func splitComponent(line string) (component, message string) {
	if rest, ok := strings.CutPrefix(line, "["); ok {
		if name, message, ok := strings.Cut(rest, "] "); ok && name != "" && !strings.ContainsAny(name, " \n") {
			return name, message
		}
	}
	return "", line
}

// levelOf reads the word a message starts with: "WARN: ..." of Logf and
// log.Printf, "WARN ..." of slog.
func levelOf(message string) slog.Level {
	if end := strings.IndexAny(message, ": "); end > 0 {
		if level, ok := levels[message[:end]]; ok {
			return level
		}
	}
	return slog.LevelInfo
}
