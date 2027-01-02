package main

import (
	"context"
	"fmt"
	"time"

	"github.com/neo-stk/neopbx/neopbx-server/calling"
	"github.com/neo-stk/neopbx/neopbx-server/console/auditlog"
	"github.com/neo-stk/neopbx/neopbx-server/console/httpx"
	"github.com/neo-stk/neopbx/neopbx-server/console/store"
)

// The quality summaries of the sample week (docs/call-quality.md): the
// web caller legs of the call log's answered calls, newest first, get a
// fair call with packet loss, a good one, and a poor one through a TURN
// relay, so the call log's detail shows each kind.

var sampleQuality = []calling.QualitySummary{
	{Samples: 0, Codec: ptr("opus"), MOS: 3.71, Level: "fair", Reason: ptr("packet_loss"),
		Average:       calling.QualityAverage{PacketsLostPercent: ptr(3.4), JitterMS: ptr(11.2), RTTMS: ptr(38.5), BitrateKbps: ptr(32.1), ConcealedPercent: ptr(4.1)},
		Worst:         calling.QualityWorst{OffsetMS: 24000, DurationMS: 10000, MOS: 2.41, Reason: ptr("packet_loss"), PacketsLostPercent: ptr(18.2), JitterMS: ptr(24.0), RTTMS: ptr(41.0)},
		LevelsPercent: calling.QualityShares{Good: 61.9, Fair: 23.8, Poor: 14.3}, Recoveries: 1},
	{Samples: 0, Codec: ptr("opus"), MOS: 4.38, Level: "good",
		Average:       calling.QualityAverage{PacketsLostPercent: ptr(0.1), JitterMS: ptr(4.0), RTTMS: ptr(22.0), BitrateKbps: ptr(33.0), ConcealedPercent: ptr(0.2)},
		Worst:         calling.QualityWorst{OffsetMS: 6000, DurationMS: 10000, MOS: 4.31, PacketsLostPercent: ptr(0.5), JitterMS: ptr(6.0), RTTMS: ptr(24.0)},
		LevelsPercent: calling.QualityShares{Good: 100}},
	{Samples: 0, Codec: ptr("opus"), MOS: 3.12, Level: "poor", Reason: ptr("latency"),
		Average:       calling.QualityAverage{PacketsLostPercent: ptr(1.8), JitterMS: ptr(31.0), RTTMS: ptr(612.0), BitrateKbps: ptr(30.4), ConcealedPercent: ptr(2.6)},
		Worst:         calling.QualityWorst{OffsetMS: 2000, DurationMS: 10000, MOS: 2.2, Reason: ptr("latency"), PacketsLostPercent: ptr(6.0), JitterMS: ptr(58.0), RTTMS: ptr(840.0)},
		LevelsPercent: calling.QualityShares{Good: 8.3, Fair: 25, Poor: 66.7}, Recoveries: 2, Relayed: true},
}

func seedCallQuality(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	rows, err := tx.Query(ctx, `SELECT l.call_id, l.channel_id, l.device_id, l.answered_at, l.ended_at FROM call_legs l
		JOIN devices d ON CAST(d.id AS TEXT) = l.device_id
		WHERE d.kind = ? AND l.answered_at IS NOT NULL AND l.ended_at IS NOT NULL AND l.call_id LIKE 'log%'
		ORDER BY l.started_at DESC`, calling.DeviceWeb)
	if err != nil {
		return "", err
	}
	type leg struct {
		call, channel, device string
		answered, ended       time.Time
	}
	var legs []leg
	for rows.Next() {
		var l leg
		var answered, ended httpx.Time
		if err := rows.Scan(&l.call, &l.channel, &l.device, &answered, &ended); err != nil {
			rows.Close()
			return "", err
		}
		l.answered, l.ended = answered.Time, ended.Time
		legs = append(legs, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}
	n := 0
	for i, l := range legs {
		if i >= len(sampleQuality) {
			break
		}
		q := sampleQuality[i]
		q.DurationMS = l.ended.Sub(l.answered).Milliseconds()
		q.Samples = max(1, int(q.DurationMS/2000))
		if q.Worst.OffsetMS >= q.DurationMS {
			q.Worst.OffsetMS = 0
		}
		if err := calling.StoreQuality(ctx, tx, l.call, l.channel, l.device, l.ended.Add(2*time.Second), q); err != nil {
			return "", err
		}
		n++
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.call_quality_seeded", TargetType: "call",
		Details: map[string]any{"summaries": n}}); err != nil {
		return "", err
	}
	return fmt.Sprintf("quality summaries on %d web caller legs", n), nil
}
