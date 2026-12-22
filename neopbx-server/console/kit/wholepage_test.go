package kit

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"testing"
)

// A list the server has whole answers all of it as before, and the part
// that limit and offset name (#165).
func TestWholePage(t *testing.T) {
	for _, c := range []struct {
		query         string
		status        int
		items         []int
		limit, offset int
	}{
		{"", 200, []int{1, 2, 3}, 3, 0},
		{"?limit=2", 200, []int{1, 2}, 2, 0},
		{"?limit=2&offset=2", 200, []int{3}, 2, 2},
		{"?offset=1", 200, []int{2, 3}, 3, 1},
		{"?limit=1000&offset=9", 200, []int{}, 1000, 9},
		{"?limit=0", 400, nil, 0, 0},
		{"?limit=1001", 400, nil, 0, 0},
		{"?offset=-1", 400, nil, 0, 0},
	} {
		w := httptest.NewRecorder()
		WholePage(w, httptest.NewRequest("GET", "/api/things"+c.query, nil), []int{1, 2, 3})
		var a struct{ Data Page[int] }
		if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil || w.Code != c.status {
			t.Errorf("%q: %d %s", c.query, w.Code, w.Body)
			continue
		}
		if d := a.Data; w.Code == 200 && (!slices.Equal(d.Items, c.items) || d.Total != 3 || d.Limit != c.limit || d.Offset != c.offset) {
			t.Errorf("%q: %+v", c.query, d)
		}
	}
}
