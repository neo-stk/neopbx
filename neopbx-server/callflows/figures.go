package callflows

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Figures count a flow's real calls over the last days (#954), from the
// journal's flow segments and their paths: how many calls came through
// each step, how many went from one step to the next, and how the flow's
// visits ended. A call counts once per step and way, also when it came
// back to the flow after a transfer or from a sub-flow.
type Figures struct {
	Days int `json:"days"`
	// Calls is how many calls entered the flow.
	Calls int `json:"calls"`
	// Steps counts the calls that came through each step, by node id.
	Steps map[string]int `json:"steps"`
	// Ways count the calls that went from one step straight to another.
	Ways []WayFigure `json:"ways"`
	// Results count how the flow's visits ended: transfer, disconnect,
	// left (the caller hung up), error, limit and the others of the
	// journal.
	Results map[string]int `json:"results"`
}

// WayFigure is how many calls went from one step straight to another.
type WayFigure struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Calls int    `json:"calls"`
}

// FigureDays are the periods the figures count.
var FigureDays = []int{7, 30}

// CountFigures counts a flow's calls that started since the time.
func CountFigures(ctx context.Context, q store.Querier, flowID int64, days int, now time.Time) (Figures, error) {
	out := Figures{Days: days, Steps: map[string]int{}, Ways: []WayFigure{}, Results: map[string]int{}}
	since := now.Add(-time.Duration(days) * 24 * time.Hour)
	// A call that tried the draft from one's own phone is no real call
	id := strconv.FormatInt(flowID, 10)
	rows, err := q.Query(ctx, `SELECT call_id, result, detail FROM call_segments AS segment
		WHERE target_kind = ? AND target_id = ? AND kind = ? AND started_at >= ?
		AND NOT EXISTS (SELECT 1 FROM call_segments AS draft WHERE draft.call_id = segment.call_id AND draft.kind = ?)
		ORDER BY call_id, position`,
		Kind, id, SegmentCallFlow, store.TimeValue(since), SegmentDraft)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	// The rows come call by call: only the call being read keeps its
	// steps and ways, and they count once each when the next call starts,
	// so memory stays the same however many calls the days hold.
	current := ""
	steps := map[string]bool{}
	callWays := map[[2]string]bool{}
	ways := map[[2]string]int{}
	flush := func() {
		for n := range steps {
			out.Steps[n]++
		}
		for w := range callWays {
			ways[w]++
		}
		clear(steps)
		clear(callWays)
	}
	for rows.Next() {
		var id, result, detail string
		if err := rows.Scan(&id, &result, &detail); err != nil {
			return out, err
		}
		if id != current {
			flush()
			current = id
			out.Calls++
		}
		if result != "" {
			out.Results[result]++
		}
		path := strings.Split(detail, ",")
		if len(detail) >= 1000 {
			// The journal cuts long paths: the last node may be cut too
			path = path[:len(path)-1]
		}
		for i, n := range path {
			if n == "" {
				continue
			}
			steps[n] = true
			if i > 0 && path[i-1] != "" {
				callWays[[2]string{path[i-1], n}] = true
			}
		}
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	flush()
	for w, n := range ways {
		out.Ways = append(out.Ways, WayFigure{From: w[0], To: w[1], Calls: n})
	}
	slices.SortFunc(out.Ways, func(a, b WayFigure) int {
		if c := strings.Compare(a.From, b.From); c != 0 {
			return c
		}
		return strings.Compare(a.To, b.To)
	})
	return out, nil
}
