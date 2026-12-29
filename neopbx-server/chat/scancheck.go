package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/logging"
)

// The malware check is tried with a small text of the server's own, so Admin
// home says that it fails before somebody misses their files: at the start,
// every scanCheckEvery, after an upload it could not check and when another
// address is saved.
const (
	scanCheckEvery = 5 * time.Minute
	// scanCheckTimeout is shorter than an upload's: the text is tiny.
	scanCheckTimeout = 10 * time.Second

	keyScanFailure = "chat.scan_failure"
)

// ScanFailure says since when the malware check at an address fails, and why.
type ScanFailure struct {
	Address string    `json:"address"`
	Since   time.Time `json:"since"`
	Error   string    `json:"error"`
}

// ReadScanFailure is the failure of the clamd the settings name, nil while it
// works and without one.
func ReadScanFailure(ctx context.Context, db *store.DB) (*ScanFailure, error) {
	raw, ok, err := db.GetConfig(ctx, keyScanFailure)
	if err != nil || !ok {
		return nil, err
	}
	var f ScanFailure
	if err := json.Unmarshal([]byte(raw), &f); err != nil {
		return nil, fmt.Errorf("the malware check's state: %w", err)
	}
	st, err := ReadSettings(ctx, db)
	if err != nil || st.ClamdAddress != f.Address {
		return nil, err
	}
	return &f, nil
}

// CheckScanner tries the malware check and keeps whether it failed. Its error
// is one of the database.
func (s *Service) CheckScanner(ctx context.Context) error {
	st, err := ReadSettings(ctx, s.o.DB)
	if err != nil {
		return err
	}
	var failed error
	if sc := s.scanner(st); sc != nil {
		if c, ok := sc.(Clamd); ok {
			c.Timeout = scanCheckTimeout
			sc = c
		}
		infected, _, err := sc.Scan(ctx, []byte("NeoPBX tries the malware check."))
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if failed = err; err == nil && infected {
			failed = errors.New("clamd takes a plain text for malware")
		}
	}
	raw, had, err := s.o.DB.GetConfig(ctx, keyScanFailure)
	if err != nil {
		return err
	}
	if failed == nil {
		if !had {
			return nil
		}
		return store.DropConfig(ctx, s.o.DB, keyScanFailure)
	}
	now := ScanFailure{Address: st.ClamdAddress, Since: s.now().UTC(), Error: failed.Error()}
	var before ScanFailure
	if had && json.Unmarshal([]byte(raw), &before) == nil && before.Address == now.Address {
		if now.Since = before.Since; now == before {
			return nil
		}
	} else {
		logging.Logf("chat", "ERROR: the malware check of uploads fails: %v", failed)
	}
	b, err := json.Marshal(now)
	if err != nil {
		return err
	}
	return store.PutConfig(ctx, s.o.DB, keyScanFailure, string(b), s.now())
}

// CheckScannerSoon has RunScanCheck try the malware check now.
func (s *Service) CheckScannerSoon() {
	select {
	case s.scanSoon <- struct{}{}:
	default:
	}
}

// RunScanCheck tries the malware check until ctx ends.
func (s *Service) RunScanCheck(ctx context.Context) {
	t := time.NewTicker(scanCheckEvery)
	defer t.Stop()
	for {
		if err := s.CheckScanner(ctx); err != nil && ctx.Err() == nil {
			logging.Logf("chat", "ERROR: try the malware check: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.scanSoon:
		}
	}
}
