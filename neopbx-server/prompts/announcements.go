package prompts

import (
	"slices"
	"strings"
)

// announcementPrefix starts the key of an announcement an admin recorded
// (package announcements), where records name a prompt.
const announcementPrefix = "announcement."

// AnnouncementKey is the key of the announcement with an id.
func AnnouncementKey(id string) string { return announcementPrefix + id }

// AnnouncementID is the id in an announcement's key; false for a prompt of
// the catalogue.
func AnnouncementID(key string) (string, bool) { return strings.CutPrefix(key, announcementPrefix) }

// Announcement is what the library plays of one announcement.
type Announcement struct {
	DepartmentID string
	// Files are the recordings' paths without extension, by language; ""
	// plays for every language without one of its own.
	Files map[string]string
}

// file picks the recording for a caller of languages, in order of
// preference: the first language that has one, with "" for a language that
// has none; an announcement recorded only in other languages plays in one
// of those rather than not at all.
func (a Announcement) file(languages []string) (string, bool) {
	if len(languages) > 0 {
		if p, ok := a.Files[languages[0]]; ok {
			return p, true
		}
	}
	if p, ok := a.Files[""]; ok {
		return p, true
	}
	for _, l := range languages {
		if p, ok := a.Files[l]; ok {
			return p, true
		}
	}
	var have []string
	for l := range a.Files {
		have = append(have, l)
	}
	if len(have) == 0 {
		return "", false
	}
	return a.Files[slices.Min(have)], true
}

// SetAnnouncements replaces the announcements, by their id.
func (l *Library) SetAnnouncements(m map[string]Announcement) {
	l.mu.Lock()
	l.announcements = m
	l.mu.Unlock()
	l.notify()
}

// Recording is the path, without extension, of what an announcement plays in
// a language; false when it has nothing to play.
func (l *Library) Recording(key, language string) (string, bool) {
	path, ok, _ := l.announcement(key, []string{language}, "")
	return path, ok
}

// announcement resolves a key of an announcement: known is false for a
// prompt of the catalogue, ok for one that has nothing to play here, being
// gone, without a recording or another company's.
func (l *Library) announcement(key string, languages []string, company string) (path string, ok, known bool) {
	id, known := AnnouncementID(key)
	if !known {
		return "", false, false
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	a, found := l.announcements[id]
	if !found || (company != "" && a.DepartmentID != company) {
		return "", false, true
	}
	path, ok = a.file(languages)
	return path, ok, true
}
