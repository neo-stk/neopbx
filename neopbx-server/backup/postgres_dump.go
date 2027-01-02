package backup

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

type postgresData struct {
	tables    map[string]copyBlock
	sequences map[string]sequencePosition
	skipped   map[string]int
	adjusted  []string
	// types are the types of the tables' columns and owners the tables whose
	// columns the sequences count up, as the dump says (moveToSQLite).
	types  map[string]map[string]string
	owners map[string]string
}

type copyBlock struct {
	columns     string
	start, size int64
	rows        int
}

type sequencePosition struct {
	value  int64
	called bool
}

var sequenceLine = regexp.MustCompile(`^SELECT pg_catalog\.setval\('(.+)', ([0-9]+), (true|false)\);$`)
var restrictLine = regexp.MustCompile(`^\\(un)?restrict [A-Za-z0-9]+$`)

// columnLine is a column in the CREATE TABLE of a dump, with its type.
var columnLine = regexp.MustCompile(`^    ("?[a-z0-9_]+"?) (text|integer|bigint|bytea|timestamp with time zone|[a-z][a-z0-9_ (),\[\]]*?)( DEFAULT .*| NOT NULL.*)?,?$`)

// ownerLine and identityLine say which table's column a sequence counts up,
// the second in the lines after it.
var (
	ownerLine    = regexp.MustCompile(`^ALTER SEQUENCE (\S+) OWNED BY (\S+)\.[^.]+;$`)
	identityLine = regexp.MustCompile(`^ALTER TABLE (\S+) ALTER COLUMN \S+ ADD GENERATED .* AS IDENTITY \($`)
)

// describes takes what a definition says of the tables, and answers which
// table the next lines go on about.
func (data *postgresData) describes(text, schema, creating, counting string) (string, string) {
	if name, ok := strings.CutPrefix(text, "CREATE TABLE "); ok {
		if name, ok = dumpObject(strings.TrimSuffix(name, " ("), schema); ok && len(data.types) < 4096 {
			data.types[name] = make(map[string]string)
			return name, ""
		}
		return "", ""
	}
	if m := identityLine.FindStringSubmatch(text); m != nil {
		name, _ := dumpObject(m[1], schema)
		return "", name
	}
	if m := ownerLine.FindStringSubmatch(text); m != nil {
		sequence, known := dumpObject(m[1], schema)
		if table, ok := dumpObject(m[2], schema); ok && known && len(data.owners) < 4096 {
			data.owners[sequence] = table
		}
	}
	if text == ");" {
		return "", ""
	}
	return creating, counting
}

func dumpObject(name, schema string) (string, bool) {
	base, ok := strings.CutPrefix(name, pgx.Identifier{schema}.Sanitize()+".")
	if !ok {
		base, ok = strings.CutPrefix(name, schema+".")
	}
	if len(base) >= 2 && base[0] == '"' && base[len(base)-1] == '"' {
		base = strings.ReplaceAll(base[1:len(base)-1], `""`, `"`)
	}
	return base, ok && base != ""
}

func invalidDump(reason string) error {
	return fmt.Errorf("%w: PostgreSQL backup: %s; restore a complete backup made by NeoPBX", ErrCorrupt, reason)
}

func readPostgresData(ctx context.Context, file *os.File, schema string) (*postgresData, error) {
	data := &postgresData{tables: make(map[string]copyBlock), sequences: make(map[string]sequencePosition), skipped: make(map[string]int),
		types: make(map[string]map[string]string), owners: make(map[string]string)}
	reader := bufio.NewReaderSize(file, 64*1024)
	var offset int64
	var table string
	var block copyBlock
	var complete bool
	// The table whose columns, or whose column's sequence, the next lines tell
	var creating, counting string
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		start := offset
		line, err := reader.ReadSlice('\n')
		offset += int64(len(line))
		if errors.Is(err, bufio.ErrBufferFull) {
			var prefix []byte
			if table == "" {
				if bytes.HasPrefix(line, []byte("COPY ")) || bytes.HasPrefix(line, []byte("SELECT pg_catalog.setval(")) || line[0] == '\\' {
					return nil, invalidDump("oversized data header")
				}
				prefix = bytes.Clone(line[:32])
			}
			for errors.Is(err, bufio.ErrBufferFull) {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				line, err = reader.ReadSlice('\n')
				offset += int64(len(line))
			}
			if err != nil {
				return nil, invalidDump("incomplete record")
			}
			if table != "" {
				block.rows++
				continue
			}
			line = prefix
		}
		if errors.Is(err, io.EOF) && len(line) == 0 {
			break
		}
		if err != nil {
			return nil, invalidDump("incomplete record")
		}
		line = bytes.TrimRight(line, "\r\n")
		if table != "" {
			if bytes.Equal(line, []byte(`\.`)) {
				block.size = start - block.start
				data.tables[table] = block
				table = ""
			} else {
				block.rows++
			}
			continue
		}
		text := string(line)
		switch {
		case text == "-- PostgreSQL database dump complete":
			complete = true
		case text == "", strings.HasPrefix(text, "--"), restrictLine.MatchString(text):
			continue
		case strings.HasPrefix(text, `\`), strings.Contains(text, `\!`):
			return nil, invalidDump("unexpected client command")
		case strings.HasPrefix(text, "COPY ") && strings.HasSuffix(text, ") FROM stdin;"):
			name, columns, ok := strings.Cut(strings.TrimSuffix(text[5:], ") FROM stdin;"), " (")
			object, matches := dumpObject(name, schema)
			if _, duplicate := data.tables[object]; !ok || !matches || duplicate || len(data.tables) >= 4096 {
				return nil, invalidDump("invalid or duplicate table data")
			}
			table = object
			block = copyBlock{columns: strings.ReplaceAll(columns, `"`, ""), start: offset}
		case strings.HasPrefix(text, "SELECT pg_catalog.setval("):
			parts := sequenceLine.FindStringSubmatch(text)
			if parts == nil {
				return nil, invalidDump("unreadable sequence position")
			}
			name, ok := dumpObject(strings.ReplaceAll(parts[1], "''", "'"), schema)
			value, err := strconv.ParseInt(parts[2], 10, 64)
			if _, duplicate := data.sequences[name]; !ok || duplicate || err != nil || len(data.sequences) >= 4096 {
				return nil, invalidDump("invalid or duplicate sequence position")
			}
			data.sequences[name] = sequencePosition{value, parts[3] == "true"}
		default:
			if creating != "" {
				if column := columnLine.FindStringSubmatch(text); column != nil && len(data.types[creating]) < 4096 {
					data.types[creating][strings.ReplaceAll(column[1], `"`, "")] = column[2]
				}
			}
			if name, ok := strings.CutPrefix(text, "    SEQUENCE NAME "); ok && counting != "" {
				if name, ok = dumpObject(name, schema); ok {
					data.owners[name] = counting
				}
			}
			creating, counting = data.describes(text, schema, creating, counting)
			kind, _, _ := strings.Cut(text, " ")
			switch kind {
			case "CREATE", "ALTER", "COMMENT", "SET", "SELECT", "GRANT", "REVOKE", "INSERT", "UPDATE", "DELETE", "DROP", "DO", "CALL", "TRUNCATE", "COPY":
				data.skipped[kind]++
			default:
				data.skipped["other_lines"]++
			}
		}
	}
	if !complete || table != "" || len(data.tables) == 0 {
		return nil, invalidDump("incomplete table data")
	}
	return data, nil
}
