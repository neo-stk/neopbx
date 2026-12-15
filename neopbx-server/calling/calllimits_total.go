package calling

import (
	"context"

	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// CallLimitsTotal adds up the call limits of the enabled trunks and bridges
// that have one, leaving out the trunk exceptTrunk and the bridge
// exceptBridge (0 for none), which the caller counts with their new limit.
// A trunk or bridge without a limit (0) adds nothing: nothing can be
// checked for it (decision P96).
func CallLimitsTotal(ctx context.Context, q store.Querier, exceptTrunk, exceptBridge int64) (int, error) {
	var trunks, bridges int
	if err := q.QueryRow(ctx, `SELECT COALESCE(SUM(call_limit), 0) FROM trunks WHERE enabled = 1 AND call_limit > 0 AND id <> ?`,
		exceptTrunk).Scan(&trunks); err != nil {
		return 0, err
	}
	if err := q.QueryRow(ctx, `SELECT COALESCE(SUM(call_limit), 0) FROM bridges WHERE enabled = 1 AND call_limit > 0 AND id <> ?`,
		exceptBridge).Scan(&bridges); err != nil {
		return 0, err
	}
	return trunks + bridges, nil
}
