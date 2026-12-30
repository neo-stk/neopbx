package chat

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // image.DecodeConfig reads GIF
	_ "image/jpeg" // and JPEG
	_ "image/png"  // and PNG
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// FilesFolder is the folder of chat files inside the media folder.
const FilesFolder = "chat"

// fileKind is a type of file people may send: its extensions, its media
// type, and how its first bytes look.
type fileKind struct {
	exts      []string
	mediaType string
	// sniff checks the content: http.DetectContentType's answer or the
	// file's magic bytes.
	sniff func(data []byte) bool
}

func detected(want ...string) func([]byte) bool {
	return func(data []byte) bool {
		got := http.DetectContentType(data)
		for _, w := range want {
			if strings.HasPrefix(got, w) {
				return true
			}
		}
		return false
	}
}

var oleMagic = []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}

func ole(data []byte) bool { return bytes.HasPrefix(data, oleMagic) }

func plainText(data []byte) bool {
	return utf8.Valid(data) && !bytes.ContainsRune(data, 0) && strings.HasPrefix(http.DetectContentType(data), "text/plain")
}

// FileTypes is a set of files an upload may be: the team chat's, or the
// stricter set of website visitors.
type FileTypes []fileKind

// TeamFiles are the files the team chat takes (inventory CHAT-09): PDF,
// Office and OpenDocument files, plain text and CSV, and the common
// pictures. SVG and HTML are refused: a browser would run their scripts.
var TeamFiles = FileTypes{
	{[]string{".pdf"}, "application/pdf", detected("application/pdf")},
	{[]string{".png"}, "image/png", detected("image/png")},
	{[]string{".jpg", ".jpeg"}, "image/jpeg", detected("image/jpeg")},
	{[]string{".gif"}, "image/gif", detected("image/gif")},
	{[]string{".webp"}, "image/webp", detected("image/webp")},
	{[]string{".txt", ".log"}, "text/plain; charset=utf-8", plainText},
	{[]string{".csv"}, "text/csv; charset=utf-8", plainText},
	{[]string{".docx"}, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", detected("application/zip")},
	{[]string{".xlsx"}, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", detected("application/zip")},
	{[]string{".pptx"}, "application/vnd.openxmlformats-officedocument.presentationml.presentation", detected("application/zip")},
	{[]string{".odt"}, "application/vnd.oasis.opendocument.text", detected("application/zip")},
	{[]string{".ods"}, "application/vnd.oasis.opendocument.spreadsheet", detected("application/zip")},
	{[]string{".odp"}, "application/vnd.oasis.opendocument.presentation", detected("application/zip")},
	{[]string{".doc"}, "application/msword", ole},
	{[]string{".xls"}, "application/vnd.ms-excel", ole},
	{[]string{".ppt"}, "application/vnd.ms-powerpoint", ole},
}

// VisitorFiles are the files a website visitor of the live chat may send:
// pictures, PDF, plain text and CSV, and the Office and OpenDocument
// formats without macros. The older Office formats (.doc, .xls, .ppt),
// which carry macros, are the team chat's only; the macro-enabled formats
// (.docm, .xlsm and the like), archives, programs, scripts, HTML and SVG
// are no one's.
var VisitorFiles = FileTypes{
	{[]string{".pdf"}, "application/pdf", detected("application/pdf")},
	{[]string{".png"}, "image/png", detected("image/png")},
	{[]string{".jpg", ".jpeg"}, "image/jpeg", detected("image/jpeg")},
	{[]string{".gif"}, "image/gif", detected("image/gif")},
	{[]string{".webp"}, "image/webp", detected("image/webp")},
	{[]string{".txt"}, "text/plain; charset=utf-8", plainText},
	{[]string{".csv"}, "text/csv; charset=utf-8", plainText},
	{[]string{".docx"}, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", detected("application/zip")},
	{[]string{".xlsx"}, "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", detected("application/zip")},
	{[]string{".pptx"}, "application/vnd.openxmlformats-officedocument.presentationml.presentation", detected("application/zip")},
	{[]string{".odt"}, "application/vnd.oasis.opendocument.text", detected("application/zip")},
	{[]string{".ods"}, "application/vnd.oasis.opendocument.spreadsheet", detected("application/zip")},
	{[]string{".odp"}, "application/vnd.oasis.opendocument.presentation", detected("application/zip")},
}

// Extensions lists the file extensions of the set.
func (t FileTypes) Extensions() []string {
	var out []string
	for _, k := range t {
		out = append(out, k.exts...)
	}
	return out
}

// AllowedExtensions lists the file extensions the team chat takes.
func AllowedExtensions() []string { return TeamFiles.Extensions() }

// TypeOf decides the media type of a file of the team chat by its name and
// checks that its content is of that type. It answers ErrFileType for
// anything else.
func TypeOf(name string, data []byte) (string, error) { return TeamFiles.TypeOf(name, data) }

// TypeOf is TypeOf for the files of the set.
func (t FileTypes) TypeOf(name string, data []byte) (string, error) {
	ext := strings.ToLower(filepath.Ext(name))
	for _, k := range t {
		for _, e := range k.exts {
			if e == ext {
				if len(data) == 0 || !k.sniff(data) {
					return "", ErrFileType
				}
				return k.mediaType, nil
			}
		}
	}
	return "", ErrFileType
}

// IsImage reports a media type the browsers show inline.
func IsImage(mediaType string) bool { return strings.HasPrefix(mediaType, "image/") }

// cleanName keeps a file name people can read and no path: valid UTF-8
// without control characters and without format characters, so a
// direction override cannot show "photo<U+202E>gnp.doc" as a picture.
func cleanName(name string) string {
	name = strings.ToValidUTF8(name, "")
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '"' || r == '/' {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." {
		name = "file"
	}
	return shortName(name)
}

// How long a file's name may be, and what stays of a longer one's stem and
// ending. Counted in UTF-16 units, as the apps and Windows count a name.
const (
	maxNameUnits    = 120
	keptStemUnits   = 100
	keptEndingUnits = 20
)

// shortName shortens a long name in front of its ending.
func shortName(name string) string {
	if len(utf16.Encode([]rune(name))) <= maxNameUnits {
		return name
	}
	ext := filepath.Ext(name)
	return firstUnits(strings.TrimSuffix(name, ext), keptStemUnits) + firstUnits(ext, keptEndingUnits)
}

// firstUnits is as much of s as fits in n UTF-16 units, in whole characters.
func firstUnits(s string, n int) string {
	for i, r := range s {
		if n -= utf16.RuneLen(r); n < 0 {
			return s[:i]
		}
	}
	return s
}

// dimensions reads a picture's size, nil when it cannot.
func dimensions(mediaType string, data []byte) (*int, *int) {
	if mediaType == "image/webp" {
		return webpSize(data)
	}
	if !IsImage(mediaType) {
		return nil, nil
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, nil
	}
	return &cfg.Width, &cfg.Height
}

// webpSize reads the canvas size of a WebP file (VP8X, VP8 or VP8L).
func webpSize(b []byte) (*int, *int) {
	if len(b) < 30 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return nil, nil
	}
	var w, h int
	switch string(b[12:16]) {
	case "VP8X":
		w = 1 + (int(b[24]) | int(b[25])<<8 | int(b[26])<<16)
		h = 1 + (int(b[27]) | int(b[28])<<8 | int(b[29])<<16)
	case "VP8L":
		bits := binary.LittleEndian.Uint32(b[21:25])
		w = int(bits&0x3FFF) + 1
		h = int((bits>>14)&0x3FFF) + 1
	case "VP8 ":
		w = int(binary.LittleEndian.Uint16(b[26:28]) & 0x3FFF)
		h = int(binary.LittleEndian.Uint16(b[28:30]) & 0x3FFF)
	default:
		return nil, nil
	}
	return &w, &h
}

// Scanner checks an upload for malware before the chat keeps it.
type Scanner interface {
	// Scan answers whether data carries malware, with the scanner's name
	// for it. An error means the file could not be checked.
	Scan(ctx context.Context, data []byte) (infected bool, signature string, err error)
}

// Clamd checks files with a running clamd over its INSTREAM command, at a
// TCP address ("host:port") or a Unix socket (a path).
type Clamd struct {
	Address string
	Timeout time.Duration
	// NotSockets are the sockets of other programs on this server, which
	// are never a clamd.
	NotSockets []string
}

// clamdNetworks are where a clamd runs besides public addresses: this
// server and its own networks. ssrfguard refuses the rest of what is not
// public (link-local, multicast) and the cloud metadata addresses always.
var clamdNetworks = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("fc00::/7"),
}

// dial connects to the address, checked where the connection goes.
func (c Clamd) dial(ctx context.Context, address string) (net.Conn, error) {
	if !strings.HasPrefix(address, "/") {
		return ssrfguard.Policy{Allowed: clamdNetworks}.Dialer(5*time.Second).DialContext(ctx, "tcp", address)
	}
	at, err := os.Stat(address)
	if err != nil {
		return nil, err
	}
	for _, p := range c.NotSockets {
		if other, err := os.Stat(p); err == nil && os.SameFile(at, other) {
			return nil, fmt.Errorf("%s is not clamd's socket", address)
		}
	}
	d := net.Dialer{Timeout: 5 * time.Second}
	return d.DialContext(ctx, "unix", address)
}

// ping asks whether a clamd answers at the address, and says where it
// answered.
func (c Clamd) ping(ctx context.Context, deadline time.Time) (string, error) {
	conn, err := c.dial(ctx, c.Address)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	_ = conn.SetDeadline(deadline)
	if _, err := conn.Write([]byte("zPING\x00")); err != nil {
		return "", err
	}
	reply, err := bufio.NewReader(io.LimitReader(conn, 64)).ReadString(0)
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	if strings.TrimRight(reply, "\x00\n ") != "PONG" {
		return "", errors.New("no clamd answers there")
	}
	if strings.HasPrefix(c.Address, "/") {
		return c.Address, nil
	}
	return conn.RemoteAddr().String(), nil
}

// Scan sends data to clamd.
func (c Clamd) Scan(ctx context.Context, data []byte) (bool, string, error) {
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	deadline := time.Now().Add(timeout)
	at, err := c.ping(ctx, deadline)
	if err != nil {
		return false, "", err
	}
	conn, err := c.dial(ctx, at)
	if err != nil {
		return false, "", err
	}
	defer conn.Close()
	_ = conn.SetDeadline(deadline)
	if _, err := conn.Write([]byte("zINSTREAM\x00")); err != nil {
		return false, "", err
	}
	const chunk = 64 << 10
	size := make([]byte, 4)
	for off := 0; off < len(data); off += chunk {
		end := min(off+chunk, len(data))
		binary.BigEndian.PutUint32(size, uint32(end-off))
		if _, err := conn.Write(size); err != nil {
			return false, "", err
		}
		if _, err := conn.Write(data[off:end]); err != nil {
			return false, "", err
		}
	}
	if _, err := conn.Write([]byte{0, 0, 0, 0}); err != nil {
		return false, "", err
	}
	reply, err := io.ReadAll(io.LimitReader(conn, 4096))
	if err != nil {
		return false, "", err
	}
	text := strings.TrimRight(string(reply), "\x00\n ")
	text = strings.TrimPrefix(text, "stream: ")
	switch {
	case text == "OK":
		return false, "", nil
	case strings.HasSuffix(text, " FOUND"):
		return true, strings.TrimSuffix(text, " FOUND"), nil
	}
	return false, "", fmt.Errorf("clamd answered %q", text)
}

func (s *Service) scanner(st Settings) Scanner {
	if s.o.Scanner != nil {
		return s.o.Scanner
	}
	if st.ClamdAddress != "" {
		return Clamd{Address: st.ClamdAddress, NotSockets: s.o.OwnSockets}
	}
	return nil
}

func randomToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Upload keeps a file the viewer will send: checked for its type, its
// size and, with a scanner, for malware. A message takes it within a day,
// or it is swept.
func (s *Service) Upload(ctx context.Context, v Viewer, act auditlog.Actor, name string, data []byte) (File, error) {
	return s.upload(ctx, act, fileOwner{account: v.AccountID}, TeamFiles, name, data)
}

// UploadWeb keeps a file a website visitor will send in the live chat,
// with the checks of Upload for the VisitorFiles. The file belongs to the visitor session: no
// account uploaded it, so before a message of the session takes it
// (ReceiveWeb) nobody opens it. departmentID is the widget's, for the
// audit entry.
func (s *Service) UploadWeb(ctx context.Context, sessionID, departmentID int64, name string, data []byte) (File, error) {
	if sessionID <= 0 {
		return File{}, ErrUploadMissing
	}
	return s.upload(ctx, webActor(sessionID), fileOwner{session: sessionID, department: departmentID}, VisitorFiles, name, data)
}

// webActor is who writes the audit entries of a website visitor: the
// server for the visitor session, named by its contact address.
func webActor(sessionID int64) auditlog.Actor {
	return auditlog.Actor{Via: auditlog.ViaSystem, Name: webAddress(sessionID)}
}

// fileOwner is who an upload belongs to until a message takes it: an
// account of the team chat, or a website visitor's session.
type fileOwner struct {
	account    int64
	session    int64
	department int64
}

// CheckForeign checks a file somebody sends outside the chat, as in a
// meeting, as one of a website visitor is checked: its kind, and with a scanner
// for malware. It gives the name and the media type to keep it by.
func (s *Service) CheckForeign(ctx context.Context, name string, data []byte) (keptName, mediaType string, err error) {
	st, err := ReadSettings(ctx, s.o.DB)
	if err != nil {
		return "", "", err
	}
	name = cleanName(name)
	if mediaType, err = VisitorFiles.TypeOf(name, data); err != nil {
		return "", "", err
	}
	_, err = s.scan(ctx, st, auditlog.Actor{Via: auditlog.ViaSystem}, 0, name, data)
	return name, mediaType, err
}

// scan checks a file for malware with the scanner the settings name: "clean",
// or "skipped" without one.
func (s *Service) scan(ctx context.Context, st Settings, act auditlog.Actor, department int64, name string, data []byte) (string, error) {
	sc := s.scanner(st)
	if sc == nil {
		return "skipped", nil
	}
	infected, sig, err := sc.Scan(ctx, data)
	if err != nil {
		logging.Logf("chat", "ERROR: the malware check of an upload: %v", err)
		s.CheckScannerSoon()
		return "", ErrScanFailed
	}
	if infected {
		_ = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
			return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.file_refused", TargetType: "chat_file",
				DepartmentID: department, Details: map[string]any{"name": name, "signature": sig}})
		})
		return "", ErrFileInfected
	}
	return "clean", nil
}

// upload is Upload and UploadWeb: every upload passes the same checks,
// for the file types the sender may send, and is kept the same way.
func (s *Service) upload(ctx context.Context, act auditlog.Actor, owner fileOwner, types FileTypes, name string, data []byte) (File, error) {
	st, err := ReadSettings(ctx, s.o.DB)
	if err != nil {
		return File{}, err
	}
	if int64(len(data)) > st.MaxFileBytes {
		return File{}, ErrFileTooLarge
	}
	if len(data) == 0 {
		return File{}, ErrUploadMissing
	}
	name = cleanName(name)
	mediaType, err := types.TypeOf(name, data)
	if err != nil {
		return File{}, err
	}
	// Whoever sends it is there to hear that it did not work
	if here, err := filesHere(ctx, s.o.DB, s.o.FilesDir, true, s.now()); err != nil {
		return File{}, err
	} else if !here {
		return File{}, ErrFilesAway
	}
	scan, err := s.scan(ctx, st, act, owner.department, name, data)
	if err != nil {
		return File{}, err
	}
	if s.o.FilesDir == "" {
		return File{}, errors.New("chat: no files folder")
	}
	token, err := randomToken()
	if err != nil {
		return File{}, err
	}
	path := s.filePath(token)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return File{}, err
	}
	if err := writeFile(path, data); err != nil {
		return File{}, err
	}
	var uploader, session any
	if owner.account > 0 {
		uploader = owner.account
	}
	if owner.session > 0 {
		session = owner.session
	}
	w, h := dimensions(mediaType, data)
	var id int64
	err = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		var err error
		id, err = tx.Insert(ctx, `INSERT INTO chat_files (token, uploader_id, widget_session_id, name, media_type, size_bytes, width, height, scan, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, token, uploader, session, name, mediaType, len(data), w, h, scan, store.TimeValue(s.now()))
		if err != nil {
			return err
		}
		return auditlog.Write(ctx, tx, act, auditlog.Entry{Action: "chat.file_uploaded", TargetType: "chat_file", TargetID: idText(id),
			DepartmentID: owner.department, Details: map[string]any{"name": name, "media_type": mediaType, "size_bytes": len(data), "scan": scan}})
	})
	if err != nil {
		_ = os.Remove(path)
		return File{}, err
	}
	return File{ID: idText(id), Name: name, MediaType: mediaType, SizeBytes: int64(len(data)), Width: w, Height: h, URL: fileURL(id)}, nil
}

// The free space the disk of the chat's files keeps from visitors: their
// uploads stop while it has less than VisitorFloorPercent of its size or
// VisitorFloorBytes, whichever is smaller (a small disk keeps its tenth, a
// large one 5 GB). Recordings, voicemail and, on
// SQLite, the database share that disk.
const (
	VisitorFloorPercent = 10
	VisitorFloorBytes   = 5 << 30
)

// fullLogEvery is how often the server log repeats that visitors' files
// are refused for want of disk space.
const fullLogEvery = time.Hour

// SetDiskSpace replaces how the disk of the chat's files is measured; the
// console's tests give their server a roomy disk. Call it before the
// server serves.
func (s *Service) SetDiskSpace(fn func(path string) (total, free int64, err error)) {
	s.o.DiskSpace = fn
}

// VisitorRoom reports whether the disk of the chat's files has room for a
// website visitor's upload: more free space than the floor. A disk that
// cannot be measured has room; the team chat's uploads never wait for it.
func (s *Service) VisitorRoom() bool {
	dir := s.o.FilesDir
	for dir != "" && filepath.Dir(dir) != dir {
		if _, err := os.Stat(dir); err == nil {
			break
		}
		dir = filepath.Dir(dir)
	}
	if dir == "" {
		return true
	}
	total, free, err := s.o.DiskSpace(dir)
	if err != nil || total <= 0 {
		return true
	}
	floor := min(total/100*VisitorFloorPercent, VisitorFloorBytes)
	if free >= floor {
		return true
	}
	now := s.now()
	s.mu.Lock()
	logIt := s.fullLogged.IsZero() || now.Sub(s.fullLogged) >= fullLogEvery
	if logIt {
		s.fullLogged = now
	}
	s.mu.Unlock()
	if logIt {
		logging.Logf("chat", "WARN: the disk of the chat's files has %d MB free, under the floor of %d MB; files from website visitors are refused",
			free>>20, floor>>20)
	}
	return false
}

func writeFile(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (s *Service) filePath(token string) string {
	return filepath.Join(s.o.FilesDir, token[:2], token)
}

func fileURL(id int64) string { return "/api/chat/files/" + idText(id) }

func filesOf(ctx context.Context, q store.Querier, message int64) ([]File, error) {
	rows, err := q.Query(ctx, `SELECT id, name, media_type, size_bytes, width, height FROM chat_files WHERE message_id = ? ORDER BY id`, message)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []File{}
	for rows.Next() {
		var f File
		var id int64
		var w, h sql.NullInt64
		if err := rows.Scan(&id, &f.Name, &f.MediaType, &f.SizeBytes, &w, &h); err != nil {
			return nil, err
		}
		f.ID, f.Name, f.URL = idText(id), shortName(f.Name), fileURL(id)
		if w.Valid && h.Valid {
			wi, hi := int(w.Int64), int(h.Int64)
			f.Width, f.Height = &wi, &hi
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// OpenFile is a file to answer: its name, type and content.
type OpenFile struct {
	Name      string
	MediaType string
	Data      []byte
}

// ReadFile reads a file the viewer may see: one in a message of a
// conversation it reads, or its own upload a message has not taken yet.
func (s *Service) ReadFile(ctx context.Context, v Viewer, id int64) (OpenFile, error) {
	var token, name, mediaType string
	var uploader, message sql.NullInt64
	err := s.o.DB.QueryRow(ctx, `SELECT token, name, media_type, uploader_id, message_id FROM chat_files WHERE id = ?`, id).
		Scan(&token, &name, &mediaType, &uploader, &message)
	if errors.Is(err, sql.ErrNoRows) {
		return OpenFile{}, ErrFileNotFound
	}
	if err != nil {
		return OpenFile{}, err
	}
	if message.Valid {
		if _, _, _, err := s.messageInConversation(ctx, s.o.DB, v, message.Int64); err != nil {
			if errors.Is(err, ErrMessageNotFound) {
				return OpenFile{}, ErrFileNotFound
			}
			return OpenFile{}, err
		}
	} else if !uploader.Valid || uploader.Int64 != v.AccountID || !v.OwnChats() {
		return OpenFile{}, ErrFileNotFound
	}
	data, err := os.ReadFile(s.filePath(token))
	if errors.Is(err, os.ErrNotExist) {
		return OpenFile{}, ErrFileNotFound
	}
	if err != nil {
		return OpenFile{}, err
	}
	return OpenFile{Name: shortName(name), MediaType: mediaType, Data: data}, nil
}

func fileTokens(ctx context.Context, q store.Querier, query string, args ...any) ([]string, error) {
	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// removeFiles removes files whose rows are gone.
func (s *Service) removeFiles(tokens []string) {
	for _, t := range tokens {
		if len(t) < 3 || s.o.FilesDir == "" {
			continue
		}
		if err := os.Remove(s.filePath(t)); err != nil && !errors.Is(err, os.ErrNotExist) {
			logging.Logf("chat", "WARN: remove a chat file: %v", err)
		}
	}
}

// UnusedFileAge is how long an upload of the team chat waits for a
// message.
const UnusedFileAge = 24 * time.Hour

// UnusedVisitorFileAge is how long a website visitor's upload waits for a
// message. A file without an uploader account is a visitor's.
const UnusedVisitorFileAge = 30 * time.Minute

// unusedFiles are the uploads SweepFiles removes.
const unusedFiles = `message_id IS NULL AND (created_at < ? OR (uploader_id IS NULL AND created_at < ?))`

// SweepFiles removes uploads no message took within UnusedFileAge, or
// UnusedVisitorFileAge for a visitor's, and the files of messages that
// are gone (retention deletes messages and leaves their files without a
// message). It answers how many went.
func (s *Service) SweepFiles(ctx context.Context) (int, error) {
	now := s.now()
	day, visitor := store.TimeValue(now.Add(-UnusedFileAge)), store.TimeValue(now.Add(-UnusedVisitorFileAge))
	tokens, err := fileTokens(ctx, s.o.DB, `SELECT token FROM chat_files WHERE `+unusedFiles, day, visitor)
	if err != nil {
		return 0, err
	}
	if len(tokens) == 0 {
		return 0, nil
	}
	if _, err := s.o.DB.Exec(ctx, `DELETE FROM chat_files WHERE `+unusedFiles, day, visitor); err != nil {
		return 0, err
	}
	s.removeFiles(tokens)
	return len(tokens), nil
}
