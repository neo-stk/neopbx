package recording

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Before #2856 a recording that a stop of the server cut off got no deletion
// date. dateCutOff gives those one, once after the update (#2860): what its
// rule or the setting said when it was made, counted from its start.

// cutOffDatedKey remembers in server_config that dateCutOff ran.
const cutOffDatedKey = "recording.cut_off_dated"

// cutOffGrace is how long after the update such a recording stays at least.
const cutOffGrace = 7 * 24 * time.Hour

// keepChange is an audit entry of the settings or of a rule.
type keepChange struct {
	at           time.Time
	action, rule string
	days         int
	known        bool
}

// keepHistory is how long the settings and the rules kept recordings, and
// since when. The audit log has every change, as it is never emptied.
type keepHistory struct {
	changes []keepChange // oldest first
	rules   map[string]ruleNow
}

type ruleNow struct {
	days    int
	created time.Time
}

// dateCutOff runs once. A recording without an end that was made while
// recordings were kept for ever stays so, and so does a message from a call
// flow (#2827). When the rule of one is not known any more, the longest of the
// rules there were counts.
func (s *Service) dateCutOff(ctx context.Context) error {
	if _, done, err := s.o.Store.GetConfig(ctx, cutOffDatedKey); err != nil || done {
		return err
	}
	now := s.o.Now()
	var dated []string
	err := s.o.Store.InTx(ctx, func(tx *store.Tx) error {
		h, err := readKeepHistory(ctx, tx)
		if err != nil {
			return err
		}
		type undated struct {
			id, reason, rule string
			at               httpx.Time
		}
		rows, err := tx.Query(ctx, `SELECT id, reason, rule_id, started_at FROM recordings
			WHERE keep_until IS NULL AND (state = ? OR state = ? AND error = 'server_stopped') AND reason IN (?, ?, ?) ORDER BY started_at, id`,
			StateReady, StateFailed, ReasonRule, ReasonOnDemand, ReasonFlow)
		if err != nil {
			return err
		}
		var list []undated
		for rows.Next() {
			var u undated
			var rule sql.NullInt64
			if err := rows.Scan(&u.id, &u.reason, &rule, &u.at); err != nil {
				rows.Close()
				return err
			}
			if rule.Valid {
				u.rule = idText(rule.Int64)
			}
			list = append(list, u)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, u := range list {
			days := h.daysAt(u.at.Time, u.reason, u.rule)
			if days == 0 {
				continue
			}
			until := u.at.AddDate(0, 0, days)
			if soonest := now.Add(cutOffGrace); until.Before(soonest) {
				until = soonest
			}
			if _, err := tx.Exec(ctx, `UPDATE recordings SET keep_until = ? WHERE id = ? AND keep_until IS NULL`, store.TimeValue(until), u.id); err != nil {
				return err
			}
			dated = append(dated, u.id)
		}
		if len(dated) > 0 {
			if err := auditlog.Write(ctx, tx, auditlog.Actor{Via: auditlog.ViaSystem}, auditlog.Entry{Action: "recording.dated", TargetType: "recording",
				Details: map[string]any{"count": len(dated), "recording_ids": dated[:min(len(dated), 50)], "not_before": httpx.ISOTime(now.Add(cutOffGrace))}}); err != nil {
				return err
			}
		}
		return store.PutConfig(ctx, tx, cutOffDatedKey, "1", now)
	})
	if err == nil && len(dated) > 0 {
		s.log.Info("gave recordings that a stop of an earlier version cut off their deletion date", "count", len(dated))
	}
	return err
}

func readKeepHistory(ctx context.Context, tx *store.Tx) (keepHistory, error) {
	h := keepHistory{rules: map[string]ruleNow{}}
	rows, err := tx.Query(ctx, `SELECT at, action, target_id, details FROM audit_log
		WHERE action IN ('recording.settings_updated', 'recording_rule.created', 'recording_rule.updated', 'recording_rule.deleted') ORDER BY at, id`)
	if err != nil {
		return h, err
	}
	for rows.Next() {
		var c keepChange
		var at httpx.Time
		var details string
		if err := rows.Scan(&at, &c.action, &c.rule, &details); err != nil {
			rows.Close()
			return h, err
		}
		var d struct {
			Days *int `json:"retention_days"`
		}
		_ = json.Unmarshal([]byte(details), &d)
		c.at = at.Time
		if d.Days != nil {
			c.days, c.known = *d.Days, true
		}
		h.changes = append(h.changes, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return h, err
	}
	rows, err = tx.Query(ctx, `SELECT id, retention_days, created_at FROM recording_rules`)
	if err != nil {
		return h, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var r ruleNow
		var created httpx.Time
		if err := rows.Scan(&id, &r.days, &created); err != nil {
			return h, err
		}
		r.created = created.Time
		h.rules[idText(id)] = r
	}
	return h, rows.Err()
}

// daysAt is how many days a recording made at that moment was to be kept, 0
// for ever.
func (h keepHistory) daysAt(at time.Time, reason, rule string) int {
	setting := DefaultSettings().RetentionDays
	rules := map[string]int{}
	for id, r := range h.rules {
		if !r.created.After(at) {
			rules[id] = r.days
		}
	}
	changed := map[string]bool{}
	for _, c := range h.changes {
		if c.at.After(at) {
			// The rule is another one by now
			changed[c.rule] = changed[c.rule] || c.action == "recording_rule.updated"
		}
	}
	for _, c := range h.changes {
		if c.at.After(at) {
			break
		}
		switch {
		case c.action == "recording.settings_updated":
			if c.known {
				setting = c.days
			}
		case c.action == "recording_rule.deleted":
			delete(rules, c.rule)
		case c.known:
			if now, there := h.rules[c.rule]; !there || changed[c.rule] || now.days == c.days {
				rules[c.rule] = c.days
			}
		}
	}
	if days, ok := rules[rule]; ok && reason == ReasonRule {
		return cmp.Or(days, setting) // one without days leaves it to the setting
	}
	if setting == 0 || reason == ReasonFlow {
		return setting
	}
	out := setting
	for _, days := range rules {
		out = max(out, days)
	}
	return out
}
