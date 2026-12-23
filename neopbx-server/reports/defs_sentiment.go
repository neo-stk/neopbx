package reports

import "strconv"

// SentimentMinCalls is how many scored calls a queue needs on a day before
// the report shows the day's average: fewer would show the score of single
// calls to people who may not read their transcripts.
const SentimentMinCalls = 5

// The average sentiment score of a queue's calls per day (#601), from the
// scores of the recordings that still exist: a score goes with its
// recording. It is an average per queue only, never per agent.
func init() {
	enough := "s.calls >= " + strconv.Itoa(SentimentMinCalls)
	var def *Definition
	def = &Definition{
		ID: "queue_sentiment", Group: "queues",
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
			rows, err := q.readRows(q.queueVisits() + `, scored AS (SELECT r.call_id AS call_id, AVG(sr.sentiment_score * 1.0) AS score
					FROM recordings r JOIN speech_results sr ON sr.recording_id = r.id
					WHERE sr.sentiment_score IS NOT NULL AND r.emergency = 0 AND r.no_transcript = 0 AND r.call_id <> '' GROUP BY r.call_id),
				s AS (SELECT va.queue_id AS queue_id, ` + q.localDay("va.entered_at") + ` AS period, COUNT(*) AS calls,
					CAST(SUM(scored.score) AS DOUBLE PRECISION) AS score_sum
					FROM va JOIN scored ON scored.call_id = va.call_id WHERE va.answered = 1 GROUP BY 1, 2)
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
