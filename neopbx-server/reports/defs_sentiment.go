package reports

import "strconv"

// SentimentMinCalls is how many scored calls a queue needs on a day before
// the report shows the day's average: fewer would show the score of single
// calls to people who may not read their transcripts.
const SentimentMinCalls = 5

// SentimentMinAgents is how many agents must have taken those calls: the
// average of one agent's calls would rate that person.
const SentimentMinAgents = 2

// The average sentiment score of a queue's calls per day (#601), from the
// scores of the recordings that still exist: a score goes with its
// recording. It is an average per queue only, never per agent.
//
// The same day has the same numbers for every reader and every period, so
// that two answers never differ by single calls: days are the server's
// whatever time zone is asked for (OneZone), a call counts on the day it
// began, and the average shows once the day is over.
func init() {
	var def *Definition
	def = &Definition{
		ID: "queue_sentiment", Group: "queues", OneZone: true,
		Params: []Param{ParamDepartment, ParamQueue},
		Columns: cols([]Column{keyCol("period", TypePeriod)}, queueKeys(), []Column{
			sumCol("scored_calls", TypeCount),
			hiddenSum("shown_calls"), {Key: "score_sum", Type: TypeScore, Agg: AggSum, Hidden: true},
			derivedCol("sentiment_avg", TypeScore, func(r Row) any {
				if n := num(r, "shown_calls"); n > 0 {
					return float64(int64(num(r, "score_sum")/n*10+0.5)) / 10
				}
				return nil
			}),
		}),
		rows: func(q *query) ([]Row, int, error) {
			enough := "s.calls >= " + strconv.Itoa(SentimentMinCalls) + " AND s.agents >= " + strconv.Itoa(SentimentMinAgents) +
				" AND s.period < " + word(q.now.In(q.p.Location).Format("2006-01-02"))
			if q.p.byEnd() {
				// An hour is part of a day
				enough = "1 = 0"
			}
			where := q.segmentPeriod("s.started_at")
			if q.p.Queue != 0 {
				where += " AND s.target_id = " + idText(q.p.Queue)
			}
			rows, err := q.readRows(`WITH taken AS (SELECT s.call_id AS call_id, s.target_id AS queue_id, ` + q.localDay("c.started_at") + ` AS period,
					NULLIF(COALESCE(NULLIF(t.extension_id, ''), c.answered_extension_id), '') AS agent
					FROM call_segments s JOIN calls c ON c.id = s.call_id AND ` + q.callsIn("c") + ` AND ` + notCalls + ` AND NOT ` + condFaxMachine + `
					LEFT JOIN call_segments t ON t.call_id = s.call_id AND t.position = s.position + 1
					WHERE ` + where + ` AND s.target_kind = 'queue' AND s.kind = 'queue_offer' AND s.result = 'answered' AND s.ended_at IS NOT NULL),
				scored AS (SELECT r.call_id AS call_id, AVG(sr.sentiment_score * 1.0) AS score
					FROM recordings r JOIN speech_results sr ON sr.recording_id = r.id
					WHERE sr.sentiment_score IS NOT NULL AND r.emergency = 0 AND r.no_transcript = 0
					AND r.call_id IN (SELECT call_id FROM taken) GROUP BY r.call_id),
				who AS (SELECT t.queue_id AS queue_id, t.period AS period, COUNT(DISTINCT t.agent) AS agents
					FROM taken t JOIN scored ON scored.call_id = t.call_id GROUP BY t.queue_id, t.period),
				s AS (SELECT d.queue_id AS queue_id, d.period AS period, who.agents AS agents, COUNT(*) AS calls,
					CAST(SUM(scored.score) AS DOUBLE PRECISION) AS score_sum
					FROM (SELECT DISTINCT call_id, queue_id, period FROM taken) d JOIN scored ON scored.call_id = d.call_id
					JOIN who ON who.queue_id = d.queue_id AND who.period = d.period GROUP BY d.queue_id, d.period, who.agents)
				SELECT s.period AS period, ` + q.text("qu.id") + ` AS queue_id, qu.number AS queue, qu.name AS name, s.calls AS scored_calls,
					CASE WHEN ` + enough + ` THEN s.calls ELSE 0 END AS shown_calls,
					CASE WHEN ` + enough + ` THEN s.score_sum ELSE 0 END AS score_sum
				FROM s JOIN queues qu ON ` + q.text("qu.id") + ` = s.queue_id WHERE ` + q.queueWhere("qu"))
			return zeroNulls(def, rows), len(rows), err
		},
		sort: func(a, b Row) bool {
			if str(a, "period") != str(b, "period") {
				return str(a, "period") < str(b, "period")
			}
			return byInternalNumber("queue")(a, b)
		},
	}
	register(def)
}
