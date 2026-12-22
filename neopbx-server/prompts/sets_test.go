package prompts

import "testing"

// Which set speaks: the one a record names, then the extension's, then the
// department's, then the default set; and with several companies never one
// of another company, however it came to be named (#231).
func TestWhichSetSpeaks(t *testing.T) {
	sets := Sets{Standard: 1, Departments: map[string]int64{"10": 2, "20": 3, "30": 2}, Extensions: map[string]int64{"5": 4, "6": 3},
		Owners: map[int64]string{1: "10", 2: "10", 3: "20", 4: "10"}}
	for _, tc := range []struct {
		name       string
		req        Request
		one, multi int64
	}{
		{"nothing named", Request{}, 1, 0},
		{"the department's", Request{Department: "10"}, 2, 2},
		{"the other department's", Request{Department: "20"}, 3, 3},
		{"a department that chose none", Request{Department: "40"}, 1, 0},
		{"a department that names another's", Request{Department: "30"}, 2, 0},
		{"the record's own", Request{Department: "10", Set: 1}, 1, 1},
		{"a record that names another's", Request{Department: "10", Set: 3}, 3, 2},
		{"a set without a department", Request{Set: 3}, 3, 0},
		{"the extension's", Request{Department: "10", Extension: "5"}, 4, 4},
		{"an extension that names another's", Request{Department: "10", Extension: "6"}, 3, 2},
		{"a set that was deleted", Request{Department: "10", Set: 9}, 2, 2},
		{"a deleted set and nothing else", Request{Department: "40", Set: 9}, 1, 0},
	} {
		sets.MultiCompany = false
		if got := sets.pick(tc.req); got != tc.one {
			t.Errorf("%s: set %d speaks, want %d", tc.name, got, tc.one)
		}
		sets.MultiCompany = true
		if got := sets.pick(tc.req); got != tc.multi {
			t.Errorf("%s, several companies: set %d speaks, want %d", tc.name, got, tc.multi)
		}
	}
}
