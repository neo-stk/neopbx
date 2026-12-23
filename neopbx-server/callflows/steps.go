package callflows

import (
	"strconv"

	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// The journal's segment of each step (SegmentNode, #549).

func stepDetail(n *CompiledNode) string { return n.Type + ":" + n.ID }

// openStep starts the segment of the step the call entered.
func (a *app) openStep(c *engine.Call) {
	if a.stepAgain >= 0 {
		// The step a restart interrupted goes on
		a.step, a.stepAgain = a.stepAgain, -1
		return
	}
	a.step = -1
	n, _ := strconv.Atoi(c.StringValue(valueNodeSegments))
	if n > maxNodeSegments {
		return
	}
	c.SetValue(valueNodeSegments, strconv.Itoa(n+1))
	if n == maxNodeSegments {
		now := c.Now()
		c.AppendSegment(engine.Segment{Kind: SegmentNode, Target: a.ref, Result: ResultStepsCut, StartedAt: now, EndedAt: now})
		return
	}
	a.step = c.AddSpan(engine.Segment{Kind: SegmentNode, Target: a.ref, Detail: stepDetail(a.node)})
}

// closeStep ends the open step's segment with the output it left by, or
// with how the flow ended there.
func (a *app) closeStep(c *engine.Call, result string) {
	kept := a.kept
	a.kept = ""
	if a.step < 0 {
		return
	}
	now := c.Now()
	c.UpdateSpan(a.step, func(s *engine.Segment) { s.EndedAt, s.Result, s.RecordingID = now, result, kept })
	a.step = -1
}

// openStepOf is the position of a node's segment that a former server left
// open, -1 for none.
func (a *app) openStepOf(c *engine.Call, node string) int {
	n := a.p.Nodes[node]
	if n == nil {
		return -1
	}
	segments := c.Record().Segments
	for i := len(segments) - 1; i >= 0; i-- {
		if s := segments[i]; s.Kind == SegmentNode && s.Target == a.ref && s.EndedAt.IsZero() && s.Detail == stepDetail(n) {
			return i
		}
	}
	return -1
}
