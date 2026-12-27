package security

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/ssrfguard"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/internal/cleantext"
)

// A feed is a list of addresses to block that the server fetches from an
// address the admin names: one address, network or range per line,
// comments after # or ;. It is NeoPBX's form of 3CX's shared blacklist,
// which is 3CX's own service.
const (
	// MaxFeedBytes is the largest list a feed may send.
	MaxFeedBytes = 8 << 20
	// MaxFeedEntries is the most networks one feed adds.
	MaxFeedEntries = 100000
	// MaxFeeds is the most feeds a server keeps.
	MaxFeeds = 20
	// The refresh interval's range and default.
	MinFeedRefreshSeconds     = 900
	MaxFeedRefreshSeconds     = 7 * 86400
	DefaultFeedRefreshSeconds = 6 * 3600
	maxFeedName               = 100
	maxFeedURL                = 2000
)

// The errors of the feed functions.
var (
	ErrFeedNotFound = errors.New("security: no such feed")
	ErrFeedURL      = errors.New("security: the feed's address is not an https address")
	ErrFeedName     = errors.New("security: the feed's name is empty or too long")
	ErrFeedRefresh  = errors.New("security: the refresh interval is out of range")
	ErrFeedCount    = errors.New("security: too many feeds")
	ErrFeedEmpty    = errors.New("security: the feed holds no address")
	ErrFeedLine     = errors.New("security: the feed has a line that is too long")
)

// Feed is a feed as the API answers it.
type Feed struct {
	ID             string      `json:"id"`
	Name           string      `json:"name"`
	URL            string      `json:"url"`
	Enabled        bool        `json:"enabled"`
	RefreshSeconds int         `json:"refresh_seconds"`
	FetchedAt      *httpx.Time `json:"fetched_at"`
	LastError      string      `json:"last_error"`
	EntryCount     int         `json:"entry_count"`
	CreatedAt      httpx.Time  `json:"created_at"`
	UpdatedAt      httpx.Time  `json:"updated_at"`
}

// FeedFields are what a create or an update changes; nil keeps a value.
type FeedFields struct {
	Name           *string
	URL            *string
	Enabled        *bool
	RefreshSeconds *int
}

// Fetcher fetches the body of a feed.
type Fetcher func(ctx context.Context, url string) ([]byte, error)

// DefaultFetcher fetches over HTTPS with a client that refuses private,
// local and metadata addresses, at most MaxFeedBytes.
func DefaultFetcher(ctx context.Context, url string) ([]byte, error) {
	if _, err := ssrfguard.CheckURL(url, false); err != nil {
		return nil, ErrFeedURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "NeoPBX")
	resp, err := ssrfguard.Policy{}.HTTPClient(30 * time.Second).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the feed answered %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxFeedBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > MaxFeedBytes {
		return nil, fmt.Errorf("the feed is larger than %d bytes", MaxFeedBytes)
	}
	return body, nil
}

// ParseFeed reads a feed's body: the networks in canonical form without
// duplicates, at most MaxFeedEntries, and how many lines it skipped
// (neither an address nor a comment, too wide, or the server's own). A
// line over 64 KiB is ErrFeedLine: what comes after it cannot be read.
func ParseFeed(body []byte) (networks []string, skipped int, err error) {
	seen := map[string]bool{}
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 64*1024), 64*1024)
	for sc.Scan() {
		line := sc.Text()
		if i := strings.IndexAny(line, "#;"); i >= 0 {
			line = line[:i]
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		n, err := ParseAddress(fields[0])
		if err != nil {
			skipped++
			continue
		}
		if seen[n.Text] {
			continue
		}
		if len(networks) >= MaxFeedEntries {
			skipped++
			continue
		}
		seen[n.Text] = true
		networks = append(networks, n.Text)
	}
	if sc.Err() != nil {
		return nil, 0, ErrFeedLine
	}
	return networks, skipped, nil
}

const feedColumns = `id, name, url, enabled, refresh_seconds, fetched_at, last_error, entry_count, created_at, updated_at`

func scanFeed(row interface{ Scan(...any) error }) (Feed, error) {
	var f Feed
	var id int64
	var enabled int
	var fetched httpx.Time
	if err := row.Scan(&id, &f.Name, &f.URL, &enabled, &f.RefreshSeconds, &fetched, &f.LastError, &f.EntryCount, &f.CreatedAt, &f.UpdatedAt); err != nil {
		return Feed{}, err
	}
	f.ID, f.Enabled = strconv.FormatInt(id, 10), enabled == 1
	if !fetched.IsZero() {
		x := fetched
		f.FetchedAt = &x
	}
	return f, nil
}

// ListFeeds lists the feeds by name.
func ListFeeds(ctx context.Context, q store.Querier, limit, offset int) ([]Feed, int, error) {
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM security_feeds`).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.Query(ctx, `SELECT `+feedColumns+` FROM security_feeds ORDER BY lower(name), id LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Feed{}
	for rows.Next() {
		f, err := scanFeed(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, f)
	}
	return out, total, rows.Err()
}

// GetFeed reads one feed.
func GetFeed(ctx context.Context, q store.Querier, id int64) (Feed, error) {
	f, err := scanFeed(q.QueryRow(ctx, `SELECT `+feedColumns+` FROM security_feeds WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Feed{}, ErrFeedNotFound
	}
	return f, err
}

// check checks the fields that are set.
func (f FeedFields) check() error {
	if f.Name != nil {
		n := strings.TrimSpace(*f.Name)
		if n == "" || utf8.RuneCountInString(n) > maxFeedName || checkText(n) != nil {
			return ErrFeedName
		}
		*f.Name = n
	}
	if f.URL != nil {
		u := strings.TrimSpace(*f.URL)
		if len(u) > maxFeedURL {
			return ErrFeedURL
		}
		if _, err := ssrfguard.CheckURL(u, false); err != nil {
			return ErrFeedURL
		}
		*f.URL = u
	}
	if f.RefreshSeconds != nil && (*f.RefreshSeconds < MinFeedRefreshSeconds || *f.RefreshSeconds > MaxFeedRefreshSeconds) {
		return ErrFeedRefresh
	}
	return nil
}

// CreateFeed stores a feed; Name and URL are required.
func CreateFeed(ctx context.Context, tx *store.Tx, now time.Time, f FeedFields) (int64, error) {
	if f.Name == nil {
		return 0, ErrFeedName
	}
	if f.URL == nil {
		return 0, ErrFeedURL
	}
	if err := f.check(); err != nil {
		return 0, err
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM security_feeds`).Scan(&n); err != nil {
		return 0, err
	}
	if n >= MaxFeeds {
		return 0, ErrFeedCount
	}
	enabled, refresh := 1, DefaultFeedRefreshSeconds
	if f.Enabled != nil && !*f.Enabled {
		enabled = 0
	}
	if f.RefreshSeconds != nil {
		refresh = *f.RefreshSeconds
	}
	return tx.Insert(ctx, `INSERT INTO security_feeds (name, url, enabled, refresh_seconds, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		*f.Name, *f.URL, enabled, refresh, store.TimeValue(now), store.TimeValue(now))
}

// UpdateFeed changes the fields that are set. A new address forgets the
// last fetch; the one the feed has counts as not set. fetch reports whether
// the feed is to be fetched now: it has a new address or was switched on.
func UpdateFeed(ctx context.Context, tx *store.Tx, now time.Time, id int64, f FeedFields) (fetch bool, err error) {
	if err := f.check(); err != nil {
		return false, err
	}
	old, err := GetFeed(ctx, tx, id)
	if err != nil {
		return false, err
	}
	if f.URL != nil && *f.URL == old.URL {
		f.URL = nil
	}
	fetch = f.URL != nil || f.Enabled != nil && *f.Enabled && !old.Enabled
	set := []string{"updated_at = ?"}
	args := []any{store.TimeValue(now)}
	if f.Name != nil {
		set, args = append(set, "name = ?"), append(args, *f.Name)
	}
	if f.URL != nil {
		set, args = append(set, "url = ?", "fetched_at = NULL", "entry_count = 0", "last_error = ''"), append(args, *f.URL)
		if _, err := tx.Exec(ctx, `DELETE FROM security_feed_addresses WHERE feed_id = ?`, id); err != nil {
			return false, err
		}
	}
	if f.Enabled != nil {
		set, args = append(set, "enabled = ?"), append(args, map[bool]int{true: 1, false: 0}[*f.Enabled])
	}
	if f.RefreshSeconds != nil {
		set, args = append(set, "refresh_seconds = ?"), append(args, *f.RefreshSeconds)
	}
	_, err = tx.Exec(ctx, `UPDATE security_feeds SET `+strings.Join(set, ", ")+` WHERE id = ?`, append(args, id)...)
	return fetch, err
}

// DeleteFeed removes a feed and its addresses.
func DeleteFeed(ctx context.Context, tx *store.Tx, id int64) error {
	if _, err := tx.Exec(ctx, `DELETE FROM security_feed_addresses WHERE feed_id = ?`, id); err != nil {
		return err
	}
	res, err := tx.Exec(ctx, `DELETE FROM security_feeds WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrFeedNotFound
	}
	return nil
}

// FeedResult is what a fetch did.
type FeedResult struct {
	Entries int `json:"entries"`
	Skipped int `json:"skipped"`
	// Spared counts networks left out because they hold a known address
	// or the address given to FetchFeed.
	Spared int `json:"spared"`
}

// FetchFeed fetches a feed now and replaces its addresses. Networks that
// hold a known address (a device registered or an account signed in from
// it in the last day) or one of keep are left out, so a feed never shuts
// out the people who use the server. A failed fetch keeps the last good
// addresses and stores the error.
func (s *Service) FetchFeed(ctx context.Context, id int64, keep ...string) (FeedResult, error) {
	s.feedMu.Lock()
	defer s.feedMu.Unlock()
	f, err := GetFeed(ctx, s.o.DB, id)
	if err != nil {
		return FeedResult{}, err
	}
	now := s.now()
	body, ferr := s.o.Fetch(ctx, f.URL)
	var res FeedResult
	var networks []string
	if ferr == nil {
		networks, res.Skipped, ferr = ParseFeed(body)
		if ferr == nil && len(networks) == 0 {
			ferr = ErrFeedEmpty
		}
	}
	if ferr != nil {
		msg := cleantext.Cut(ferr.Error(), 500)
		_ = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE security_feeds SET last_error = ?, fetched_at = ? WHERE id = ?`, msg, store.TimeValue(now), id); err != nil {
				return err
			}
			return writeEvent(ctx, tx, now, eventIn{Kind: EventKindFeedFailed, FeedID: f.ID, Detail: msg})
		})
		return res, ferr
	}
	spare := s.knownPrefixes()
	for _, k := range keep {
		if a, ok := ParseIP(k); ok {
			spare = append(spare, HostKey(a))
		}
	}
	kept := networks[:0]
	for _, text := range networks {
		n, _ := ParseAddress(text)
		if overlapsAny(n.Prefixes, spare) {
			res.Spared++
			continue
		}
		kept = append(kept, text)
	}
	res.Entries = len(kept)
	err = s.o.DB.InTx(ctx, func(tx *store.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM security_feed_addresses WHERE feed_id = ?`, id); err != nil {
			return err
		}
		for _, text := range kept {
			if _, err := tx.Exec(ctx, `INSERT INTO security_feed_addresses (feed_id, address) VALUES (?, ?)`, id, text); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE security_feeds SET last_error = '', fetched_at = ?, entry_count = ? WHERE id = ?`,
			store.TimeValue(now), len(kept), id); err != nil {
			return err
		}
		if err := writeEvent(ctx, tx, now, eventIn{Kind: EventKindFeedFetched, FeedID: f.ID, Attempts: len(kept),
			Detail: fmt.Sprintf("skipped %d, spared %d", res.Skipped, res.Spared)}); err != nil {
			return err
		}
		return setRevision(ctx, tx, now)
	})
	if err != nil {
		return res, err
	}
	s.Changed(ctx)
	return res, nil
}

// RefreshFeeds fetches every enabled feed whose refresh interval has
// passed since its last fetch, or every enabled feed with force.
func (s *Service) RefreshFeeds(ctx context.Context, force bool) error {
	if s.o.DB == nil {
		return nil
	}
	list, _, err := ListFeeds(ctx, s.o.DB, MaxFeeds, 0)
	if err != nil {
		return err
	}
	now := s.now()
	for _, f := range list {
		if !f.Enabled {
			continue
		}
		if !force && f.FetchedAt != nil && now.Sub(f.FetchedAt.Time) < time.Duration(f.RefreshSeconds)*time.Second {
			continue
		}
		if _, err := s.FetchFeed(ctx, idNumber(f.ID)); err != nil {
			s.log.Warn("security: fetch a feed", "feed", f.Name, "err", err)
		}
	}
	return nil
}

// knownPrefixes are the networks of the known addresses.
func (s *Service) knownPrefixes() []netip.Prefix {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]netip.Prefix, 0, len(s.known))
	for k, at := range s.known {
		if now.Sub(at) < KnownAddressHours*time.Hour {
			out = append(out, k)
		}
	}
	return out
}

func overlapsAny(a, b []netip.Prefix) bool {
	for _, x := range a {
		for _, y := range b {
			if x.Overlaps(y) {
				return true
			}
		}
	}
	return false
}
