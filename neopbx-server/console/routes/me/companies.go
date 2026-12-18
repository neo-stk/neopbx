package me

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/chat"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// inactiveLinks counts, per area, the links across companies that grant
// nothing while multi-company mode is on (#766): members of shared
// voicemail and fax boxes, members of direct and group chats, supervisors
// and agents of queues, recipients of report schedules and the blf and
// intercom keys of devices. It reads them with the mode as the
// transaction has it, so it runs after the mode went on.
func inactiveLinks(ctx context.Context, q store.Querier) (map[string]int, error) {
	counts := map[string]string{
		"voicemail_box_members": `SELECT COUNT(*) FROM voicemail_box_members m JOIN voicemail_boxes b ON b.id = m.box_id
			WHERE b.kind = 'shared' AND NOT ` + access.ExtensionInCompanySQL("m.extension_id", "b.department_id"),
		"fax_box_members": `SELECT COUNT(*) FROM fax_box_members m JOIN fax_boxes b ON b.id = m.box_id
			WHERE b.kind = 'shared' AND NOT ` + access.AccountInCompanySQL("m.account_id", "b.department_id"),
		"chat_members": `SELECT COUNT(*) FROM chat_members m JOIN chat_conversations c ON c.id = m.conversation_id
			WHERE c.kind IN ('direct', 'group') AND NOT ` + chat.CompanySQL("m.account_id"),
		"queue_supervisors": `SELECT COUNT(*) FROM queue_supervisors s JOIN queues x ON x.id = s.queue_id
			WHERE NOT ` + access.ExtensionInCompanySQL("s.extension_id", "x.department_id"),
		"queue_agents": `SELECT COUNT(*) FROM queue_agents a JOIN queues x ON x.id = a.queue_id
			WHERE NOT ` + access.ExtensionInCompanySQL("a.extension_id", "x.department_id"),
		"report_recipients": `SELECT COUNT(*) FROM report_schedule_recipients r JOIN report_schedules s ON s.id = r.schedule_id
			WHERE NOT ` + access.AccountInCompanySQL("r.account_id", "s.department_id"),
		"device_keys": `SELECT COUNT(*) FROM device_keys k JOIN devices d ON d.id = k.device_id JOIN extensions x ON x.id = d.extension_id
			WHERE k.kind IN ('blf', 'intercom') AND k.extension_id IS NOT NULL
			AND NOT ` + access.ExtensionInCompanySQL("k.extension_id", "x.department_id"),
	}
	out := make(map[string]int, len(counts))
	for area, query := range counts {
		var n int
		if err := q.QueryRow(ctx, query).Scan(&n); err != nil {
			return nil, fmt.Errorf("inactive links of %s: %w", area, err)
		}
		out[area] = n
	}
	return out, nil
}

// refusalNames is how many names a refusal of multi-company mode lists;
// the rest it counts.
const refusalNames = 20

// firstNames joins the first refusalNames names and counts the others
// ("ana, bea, … +40").
func firstNames(names []string, sep string) string {
	if len(names) <= refusalNames {
		return strings.Join(names, sep)
	}
	return strings.Join(names[:refusalNames], sep) + sep + "… +" + strconv.Itoa(len(names)-refusalNames)
}
