package calling

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"sort"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// Call quality (docs/call-quality.md): a web or app device measures its
// call every two seconds and sends a summary when the call ends. The server
// finds the device's leg in the journal and keeps the summary on it.

// The levels and reasons of a quality summary, as the devices name them.
var (
	QualityLevels  = []string{"good", "fair", "poor"}
	QualityReasons = []string{"packet_loss", "latency", "jitter", "no_audio"}
)

// QualityAverage holds the means over the whole call; nil where the device
// had no number.
type QualityAverage struct {
	PacketsLostPercent *float64 `json:"packets_lost_percent"`
	JitterMS           *float64 `json:"jitter_ms"`
	RTTMS              *float64 `json:"rtt_ms"`
	BitrateKbps        *float64 `json:"bitrate_kbps"`
	ConcealedPercent   *float64 `json:"concealed_percent"`
}

// QualityWorst is the worst ten seconds of a call.
type QualityWorst struct {
	OffsetMS           int64    `json:"offset_ms"`
	DurationMS         int64    `json:"duration_ms"`
	MOS                float64  `json:"mos"`
	Reason             *string  `json:"reason"`
	PacketsLostPercent *float64 `json:"packets_lost_percent"`
	JitterMS           *float64 `json:"jitter_ms"`
	RTTMS              *float64 `json:"rtt_ms"`
}

// QualityLevels holds the share of the measured stretches at each level.
type QualityShares struct {
	Good float64 `json:"good"`
	Fair float64 `json:"fair"`
	Poor float64 `json:"poor"`
}

// QualitySummary is what a device sends about its leg of a call.
type QualitySummary struct {
	DurationMS    int64          `json:"duration_ms"`
	Samples       int            `json:"samples"`
	Codec         *string        `json:"codec"`
	MOS           float64        `json:"mos"`
	Level         string         `json:"level"`
	Reason        *string        `json:"reason"`
	Average       QualityAverage `json:"average"`
	Worst         QualityWorst   `json:"worst"`
	LevelsPercent QualityShares  `json:"levels_percent"`
	Recoveries    int            `json:"recoveries"`
	Relayed       bool           `json:"relayed"`
}

// CallQuality is a stored summary as the API answers it, on its leg.
type CallQuality struct {
	DeviceID   string     `json:"device_id"`
	ReportedAt httpx.Time `json:"reported_at"`
	QualitySummary
}

// The problems of a quality report.
var (
	ErrQualityInvalid = &Problem{Status: 400, Code: "call_quality_invalid"}
	// ErrQualityNoCall: no answered leg of the device fits the report (yet).
	ErrQualityNoCall = &Problem{Status: 404, Code: "call_quality_no_call"}
)

var reCodec = regexp.MustCompile(`^[a-z0-9.-]{1,32}$`)

func oneOf(v string, list []string) bool {
	for _, x := range list {
		if v == x {
			return true
		}
	}
	return false
}

// Check refuses a summary with a number out of its range or a word the
// server does not know.
func (s QualitySummary) Check() error {
	pct := func(v *float64) bool { return v == nil || (*v >= 0 && *v <= 100) }
	ms := func(v *float64) bool { return v == nil || (*v >= 0 && *v <= 60_000) }
	kbps := func(v *float64) bool { return v == nil || (*v >= 0 && *v <= 10_000) }
	mos := func(v float64) bool { return v >= 1 && v <= 4.5 }
	reason := func(v *string) bool { return v == nil || oneOf(*v, QualityReasons) }
	finite := func(vs ...*float64) bool {
		for _, v := range vs {
			if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0)) {
				return false
			}
		}
		return true
	}
	a, w, l := s.Average, s.Worst, s.LevelsPercent
	day := int64(24 * time.Hour / time.Millisecond)
	switch {
	case s.DurationMS < 0 || s.DurationMS > day, s.Samples < 1 || s.Samples > 100_000,
		s.Codec != nil && !reCodec.MatchString(*s.Codec),
		!mos(s.MOS) || !oneOf(s.Level, QualityLevels) || !reason(s.Reason),
		!finite(a.PacketsLostPercent, a.JitterMS, a.RTTMS, a.BitrateKbps, a.ConcealedPercent, w.PacketsLostPercent, w.JitterMS, w.RTTMS),
		!pct(a.PacketsLostPercent) || !ms(a.JitterMS) || !ms(a.RTTMS) || !kbps(a.BitrateKbps) || !pct(a.ConcealedPercent),
		w.OffsetMS < 0 || w.OffsetMS > day || w.DurationMS < 0 || w.DurationMS > day || !mos(w.MOS) || !reason(w.Reason),
		!pct(w.PacketsLostPercent) || !ms(w.JitterMS) || !ms(w.RTTMS),
		l.Good < 0 || l.Fair < 0 || l.Poor < 0 || l.Good+l.Fair+l.Poor > 100.5,
		s.Recoveries < 0 || s.Recoveries > 10_000:
		return ErrQualityInvalid
	}
	return nil
}

// How a report finds its leg: answered by the device, started no longer
// ago than the call lasted plus QualityLookBack, with a talk time that
// differs from the reported one by at most QualitySlack and a tenth. A leg
// that ended more than QualityLate before the reported call began is an
// earlier call that sent no summary: the journal does not have the reported
// one yet, and the device asks again.
const (
	QualityLookBack = time.Hour
	QualitySlack    = 5 * time.Second
	QualityLate     = 2 * time.Second
)

// SaveQuality stores a device's summary on its leg of a call. The leg is
// the answered leg of the device whose talk time is closest to the
// reported duration, among those that have no summary yet; a leg still
// open in the journal (its last version not written yet) counts until now.
// The device's clock plays no part. ErrQualityNoCall when none fits.
func SaveQuality(ctx context.Context, db *store.DB, deviceID string, s QualitySummary, now time.Time) (CallQuality, string, error) {
	out := CallQuality{DeviceID: deviceID, ReportedAt: httpx.TimeOf(now), QualitySummary: s}
	if deviceID == "" {
		return out, "", ErrQualityNoCall
	}
	if err := s.Check(); err != nil {
		return out, "", err
	}
	body, err := json.Marshal(s)
	if err != nil {
		return out, "", err
	}
	reported := time.Duration(s.DurationMS) * time.Millisecond
	var callID string
	err = db.InTx(ctx, func(tx *store.Tx) error {
		rows, err := tx.Query(ctx, `SELECT l.call_id, l.channel_id, l.answered_at, l.ended_at FROM call_legs l
			WHERE l.device_id = ? AND l.answered_at IS NOT NULL AND l.started_at >= ?
			AND NOT EXISTS (SELECT 1 FROM call_quality q WHERE q.call_id = l.call_id AND q.channel_id = l.channel_id)`,
			deviceID, store.TimeValue(now.Add(-reported-QualityLookBack)))
		if err != nil {
			return err
		}
		type leg struct {
			call, channel string
			diff          time.Duration
		}
		var legs []leg
		for rows.Next() {
			var call, channel string
			var answered, ended httpx.Time
			if err := rows.Scan(&call, &channel, &answered, &ended); err != nil {
				rows.Close()
				return err
			}
			end := now
			if !ended.IsZero() {
				end = ended.Time
			}
			if end.Before(now.Add(-reported - QualityLate)) {
				continue
			}
			diff := end.Sub(answered.Time) - reported
			if diff < 0 {
				diff = -diff
			}
			if diff <= QualitySlack+reported/10 {
				legs = append(legs, leg{call, channel, diff})
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		// The closest leg first. Another summary of the device may take a
		// leg at the same moment (PostgreSQL runs the two side by side):
		// then this one takes the next (#706)
		sort.SliceStable(legs, func(i, j int) bool { return legs[i].diff < legs[j].diff })
		for _, l := range legs {
			res, err := tx.Exec(ctx, `INSERT INTO call_quality (call_id, channel_id, device_id, reported_at, level, summary)
				VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (call_id, channel_id) DO NOTHING`,
				l.call, l.channel, deviceID, store.TimeValue(now), s.Level, string(body))
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err != nil {
				return err
			} else if n == 1 {
				callID = l.call
				return nil
			}
		}
		return ErrQualityNoCall
	})
	if err != nil {
		return out, "", err
	}
	return out, callID, nil
}

func insertQuality(ctx context.Context, q store.Querier, callID, channelID, deviceID string, at time.Time, level string, body []byte) error {
	_, err := q.Exec(ctx, `INSERT INTO call_quality (call_id, channel_id, device_id, reported_at, level, summary)
		VALUES (?, ?, ?, ?, ?, ?)`, callID, channelID, deviceID, store.TimeValue(at), level, string(body))
	return err
}

// StoreQuality keeps a summary on a leg the caller names, checked as
// SaveQuality checks it. For the sample data of cmd/devseed; devices send
// theirs through SaveQuality, which finds the leg.
func StoreQuality(ctx context.Context, q store.Querier, callID, channelID, deviceID string, at time.Time, s QualitySummary) error {
	if err := s.Check(); err != nil {
		return err
	}
	body, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return insertQuality(ctx, q, callID, channelID, deviceID, at, s.Level, body)
}

// qualityOfLegs reads the summaries of a call's legs by channel.
func qualityOfLegs(ctx context.Context, q store.Querier, callID string) (map[string]*CallQuality, error) {
	rows, err := q.Query(ctx, `SELECT channel_id, device_id, reported_at, summary FROM call_quality WHERE call_id = ?`, callID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]*CallQuality{}
	for rows.Next() {
		var channel, body string
		var cq CallQuality
		if err := rows.Scan(&channel, &cq.DeviceID, &cq.ReportedAt, &body); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(body), &cq.QualitySummary); err != nil {
			return nil, errors.Join(errors.New("calling: a stored quality summary does not read"), err)
		}
		out[channel] = &cq
	}
	return out, rows.Err()
}
