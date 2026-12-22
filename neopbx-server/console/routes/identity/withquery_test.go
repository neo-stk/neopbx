package identity

import "testing"

func TestWithQueryGoesBeforeTheFragment(t *testing.T) {
	for path, want := range map[string]string{
		"/admin/people":           "/admin/people?step_up=no",
		"/admin/people?page=2":    "/admin/people?page=2&step_up=no",
		"/admin/people#roles":     "/admin/people?step_up=no#roles",
		"/admin/people?page=2#r?": "/admin/people?page=2&step_up=no#r?",
	} {
		if got := withQuery(path, "step_up", "no"); got != want {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
}
