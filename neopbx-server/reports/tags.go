package reports

import (
	"context"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Tags lists the tags call flows gave calls of the departments in scope,
// at most limit, each once whatever its case. It steps from tag to tag
// over the index call_segments_tag, so its time grows with the tags in use
// and not with the calls.
func Tags(ctx context.Context, q store.Querier, scope access.Scope, limit int) ([]string, error) {
	out := []string{}
	if scope.None() {
		return out, nil
	}
	cond, args := scope.SQL("c.department_id")
	rows, err := q.Query(ctx, `WITH RECURSIVE t(tag) AS (
			SELECT MIN(detail) FROM call_segments WHERE kind = 'tag' AND detail > ''
			UNION ALL
			SELECT (SELECT MIN(s.detail) FROM call_segments s WHERE s.kind = 'tag' AND s.detail > t.tag) FROM t WHERE t.tag IS NOT NULL)
		SELECT tag FROM t WHERE tag IS NOT NULL AND EXISTS (SELECT 1 FROM call_segments s JOIN calls c ON c.id = s.call_id
			WHERE s.kind = 'tag' AND s.detail = t.tag AND `+cond+`) LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var tag string
		if err := rows.Scan(&tag); err != nil {
			return nil, err
		}
		if k := strings.ToLower(tag); !seen[k] {
			seen[k] = true
			out = append(out, tag)
		}
	}
	return out, rows.Err()
}
