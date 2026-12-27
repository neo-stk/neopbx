package provisioning

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"time"
)

// A DECT base serves several people, so a change of one of them needs a new
// file for the base. Whether Asterisk took the NOTIFY says nothing about
// that: the server marks the configuration a base fetched and compares it
// with the one of now (#1619).

// configMark marks a phone's configuration as it is now: the same mark is
// the same files. It leaves out what changes without anybody changing the
// configuration: what the phone's own last fetch adds, and the address a log
// server's name has just now. The mark is keyed, as the files hold
// passwords.
func (s *Service) configMark(ctx context.Context, set Settings, ph Phone) (string, error) {
	own := ph.Settings.Syslog
	ph.LastFetch, ph.Settings.Syslog = nil, nil
	p, err := s.Profile(ctx, set, ph)
	if err != nil {
		return "", err
	}
	d, err := s.driverOf(ph.Model)
	if err != nil {
		return "", err
	}
	m := s.Catalog.Model(ph.Model)
	h := hmac.New(sha256.New, s.Tokens.key)
	h.Write([]byte("configuration\x00"))
	syslog, err := json.Marshal(own)
	if err != nil {
		return "", err
	}
	h.Write(syslog)
	for _, spec := range d.Files(m, ph.MAC) {
		if spec.Kind != FileConfig {
			continue
		}
		r, err := d.Render(spec, RenderInput{Profile: &p, Model: m, MAC: ph.MAC, Trust: s.phoneTrust(set, ph, p.overTLS())})
		if err != nil {
			return "", err
		}
		h.Write([]byte("\x00" + spec.Name + "\x00"))
		h.Write(r.Body)
	}
	mark := base64.RawURLEncoding.EncodeToString(h.Sum(nil))
	if macPathUseOf(m) == macPathUntilOwnFile {
		mark = keepsToItsFolder + " " + mark
	}
	return mark, nil
}

// took notes that a base took one of its files and returns the mark once it
// has all of them of one configuration, "" before. A base whose
// configuration changed between two of its files has none whole.
func (s *Service) took(d Driver, m *Model, ph *Phone, file, mark string) string {
	if m.DECTHandsets == 0 || mark == "" {
		return ""
	}
	s.takenMu.Lock()
	defer s.takenMu.Unlock()
	if s.taken == nil {
		s.taken = map[string]map[string]string{}
	}
	files := s.taken[ph.ID]
	if files == nil {
		files = map[string]string{}
		s.taken[ph.ID] = files
	}
	files[file] = mark
	for _, spec := range d.Files(m, ph.MAC) {
		if spec.Kind == FileConfig && files[spec.Name] != mark {
			return ""
		}
	}
	return mark
}

// Waiting is since when a DECT base has not fetched its configuration of
// now, zero when it has it, when nobody knows what it fetched (it has not
// since the server was updated), and for every other phone. It stores what it
// finds, so the time is the one of the first look after the change.
func (s *Service) Waiting(ctx context.Context, set Settings, ph Phone) (time.Time, error) {
	m := s.Catalog.Model(ph.Model)
	if m == nil || m.DECTHandsets == 0 || ph.LastFetch == nil || ph.LastFetch.Config == "" {
		return time.Time{}, nil
	}
	mark, err := s.configMark(ctx, set, ph)
	if err != nil {
		// Without a device the base has no file to fetch
		return time.Time{}, nil
	}
	switch same := mark == ph.LastFetch.Config; {
	case same && ph.WaitingSince.IsZero():
		return time.Time{}, nil
	case same:
		return time.Time{}, s.Store.SetWaiting(ctx, ph.ID, ph.LastFetch.Config, time.Time{})
	case !ph.WaitingSince.IsZero():
		return ph.WaitingSince, nil
	}
	since := s.now().UTC().Truncate(time.Millisecond)
	return since, s.Store.SetWaiting(ctx, ph.ID, ph.LastFetch.Config, since)
}

// CheckWaiting looks at every DECT base (Waiting).
func (s *Service) CheckWaiting(ctx context.Context) error {
	set, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	for _, v := range s.Catalog.Vendors() {
		for _, m := range v.Models {
			if m.DECTHandsets == 0 {
				continue
			}
			for offset := 0; ; {
				bases, total, err := s.Store.Phones(ctx, PhoneFilter{Model: m.ID, AllDepartments: true}, 200, offset)
				if err != nil {
					return err
				}
				for _, ph := range bases {
					if _, err := s.Waiting(ctx, set, ph); err != nil {
						return err
					}
				}
				if offset += len(bases); len(bases) == 0 || offset >= total {
					break
				}
			}
		}
	}
	return nil
}
