// Package logging sets up the process log. It writes "text" (one line per
// entry, starting with its time) or "json" (one object per line with
// timestamp, level, component and message). Times are UTC, RFC 3339 with
// milliseconds, in both. The level of a line comes from its start
// ("WARN:", "ERROR:", "DEBUG:"), and lines below NEOPBX_LOG_LEVEL are
// dropped.
package logging

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"sync"
	"time"
)

// Format represents the log output format.
type Format string

const (
	FormatText Format = "text"
	FormatJSON Format = "json"
)

// JSONWriter is an io.Writer that converts log lines to JSON format.
// It implements io.Writer so it can be used as log.SetOutput target.
type JSONWriter struct {
	mu  sync.Mutex
	out io.Writer
}

// jsonEntry represents a single structured log entry.
type jsonEntry struct {
	Timestamp string `json:"timestamp"`
	Level     string `json:"level"`
	Component string `json:"component,omitempty"`
	Message   string `json:"message"`
}

// NewJSONWriter creates a new JSON log writer wrapping the given output.
func NewJSONWriter(out io.Writer) *JSONWriter {
	return &JSONWriter{out: out}
}

// Write implements io.Writer. Parses the log line and outputs JSON.
// Expected input format from log.Printf: "2026/02/22 10:30:45.123456 [component] message"
// The stdlib logger adds the timestamp prefix; we parse it and emit JSON.
func (w *JSONWriter) Write(p []byte) (n int, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	line := strings.TrimSpace(string(p))
	if line == "" {
		return len(p), nil
	}

	entry := jsonEntry{
		Timestamp: Timestamp(time.Now()),
		Level:     "info",
	}

	// Strip stdlib timestamp prefix if present (e.g., "2026/02/22 10:30:45.123456 ")
	msg := stripTimestamp(line)

	// The component stands in brackets at the start; an IPv6 address there
	// ("[::1]:5432") is none
	if rest, ok := strings.CutPrefix(msg, "["); ok {
		if name, after, ok := strings.Cut(rest, "]"); ok && !strings.Contains(name, ":") {
			entry.Component, msg = name, strings.TrimSpace(after)
		}
	}

	// Detect log level from message content
	entry.Level = detectLevel(msg)
	entry.Message = msg

	data, err := json.Marshal(entry)
	if err != nil {
		// Fallback: write raw line
		return w.out.Write(p)
	}
	data = append(data, '\n')
	_, err = w.out.Write(data)
	return len(p), err
}

// stripTimestamp removes the stdlib log timestamp prefix.
// Handles formats: "2006/01/02 15:04:05 " and "2006/01/02 15:04:05.000000 "
func stripTimestamp(s string) string {
	// Look for date pattern at start: YYYY/MM/DD HH:MM:SS
	if len(s) < 20 {
		return s
	}
	// Check if starts with a date-like pattern
	if s[4] == '/' && s[7] == '/' && s[10] == ' ' && s[13] == ':' && s[16] == ':' {
		// Find end of timestamp (after seconds or microseconds)
		idx := 19 // "2006/01/02 15:04:05"
		if idx < len(s) && s[idx] == '.' {
			// Skip microseconds
			for idx < len(s) && s[idx] != ' ' {
				idx++
			}
		}
		if idx < len(s) && s[idx] == ' ' {
			return s[idx+1:]
		}
	}
	return s
}

// detectLevel infers the log level from message keywords.
func detectLevel(msg string) string {
	upper := strings.ToUpper(msg)
	switch {
	case strings.HasPrefix(upper, "FATAL"):
		return "fatal"
	case strings.HasPrefix(upper, "ERROR"), strings.Contains(upper, " ERROR:"), strings.Contains(upper, " ERROR "):
		return "error"
	case strings.HasPrefix(upper, "WARN"), strings.Contains(upper, " WARN:"), strings.Contains(upper, " WARN "):
		return "warn"
	case strings.HasPrefix(upper, "DEBUG"), strings.Contains(upper, " DEBUG:"):
		return "debug"
	default:
		return "info"
	}
}

// Setup configures the global logger based on the format and minimum level strings.
// level: error | warn | info | debug (default info).
// Returns a cleanup function (currently a no-op, reserved for future use).
func Setup(format string, level string) func() {
	setupTo(os.Stderr, format, level)
	return func() {}
}

// setupTo is Setup with the log written to w. The level filter reads each
// line as the server wrote it, also in JSON, before it becomes JSON.
func setupTo(w io.Writer, format string, level string) {
	minLevel := ParseLevel(level)
	switch Format(strings.ToLower(format)) {
	case FormatJSON:
		log.SetOutput(&levelFilter{minLevel: minLevel, inner: NewJSONWriter(w)})
		log.SetFlags(0) // No stdlib prefix: JSONWriter writes the time
	default:
		// The standard logger's own prefix is the local time of the
		// process; the line gets a UTC time from stampWriter instead
		log.SetOutput(&levelFilter{minLevel: minLevel, inner: &stampWriter{out: w}})
		log.SetFlags(0)
	}
}

// TimestampLayout is the time of a log line: RFC 3339 in UTC with
// milliseconds, "2026-12-02T14:03:05.123Z", in text and JSON mode.
const TimestampLayout = "2006-01-02T15:04:05.000Z07:00"

// Timestamp is t as a log line writes it (TimestampLayout).
func Timestamp(t time.Time) string {
	return t.UTC().Format(TimestampLayout)
}

// stampWriter starts each line of the text log with its time.
type stampWriter struct {
	mu  sync.Mutex
	out io.Writer
}

func (w *stampWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	line := make([]byte, 0, len(TimestampLayout)+1+len(p))
	line = append(line, Timestamp(time.Now())...)
	line = append(line, ' ')
	line = append(line, p...)
	if _, err := w.out.Write(line); err != nil {
		return 0, err
	}
	return len(p), nil
}

// ParseLevel normalizes a log level string (error, warn, info, debug).
func ParseLevel(level string) string {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "error", "fatal":
		return "error"
	case "warn", "warning":
		return "warn"
	case "debug":
		return "debug"
	default:
		return "info"
	}
}

func levelRank(level string) int {
	switch strings.ToLower(level) {
	case "fatal", "error":
		return 0
	case "warn", "warning":
		return 1
	case "debug":
		return 3
	default:
		return 2
	}
}

func shouldEmit(msgLevel, minLevel string) bool {
	return levelRank(msgLevel) <= levelRank(minLevel)
}

// levelFilter drops log lines below the configured minimum level.
type levelFilter struct {
	minLevel string
	inner    io.Writer
}

func (f *levelFilter) Write(p []byte) (n int, err error) {
	line := strings.TrimSpace(string(p))
	if line == "" {
		return len(p), nil
	}
	msg := stripTimestamp(line)
	if !shouldEmit(detectLevel(msg), f.minLevel) {
		return len(p), nil
	}
	return f.inner.Write(p)
}

// Logf is a helper for structured logging with component prefix.
func Logf(component, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	log.Printf("[%s] %s", component, msg)
}
