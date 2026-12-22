package prompts

import (
	"errors"
	"testing"
)

func TestAnAnnouncementPlaysTheRecordingThatFits(t *testing.T) {
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	l := NewLibrary(c)
	l.SetAnnouncements(map[string]Announcement{
		"1": {DepartmentID: "5", Files: map[string]string{"": "/m/any", "de": "/m/de"}},
		"2": {DepartmentID: "5", Files: map[string]string{"fr": "/m/fr"}},
		"3": {DepartmentID: "5"},
	})
	for _, tc := range []struct {
		id, company, want string
		languages         []string
	}{
		{"1", "", "/m/de", []string{"de", "en"}},
		{"1", "", "/m/any", []string{"it", "de", "en"}},
		{"1", "5", "/m/any", []string{"en"}},
		{"1", "6", "", []string{"en"}},
		{"2", "", "/m/fr", []string{"de", "en"}},
		{"3", "", "", []string{"de", "en"}},
		{"9", "", "", []string{"de", "en"}},
	} {
		got, _, err := l.Media(Request{Items: []Item{Say(AnnouncementKey(tc.id), nil)}, Languages: tc.languages, Company: tc.company})
		if tc.want == "" {
			if !errors.Is(err, ErrNoSound) {
				t.Errorf("%s in company %q: %v %v", tc.id, tc.company, got, err)
			}
			continue
		}
		if err != nil || len(got) != 1 || got[0] != "sound:"+tc.want {
			t.Errorf("%s in %v: %v %v", tc.id, tc.languages, got, err)
		}
	}
}
