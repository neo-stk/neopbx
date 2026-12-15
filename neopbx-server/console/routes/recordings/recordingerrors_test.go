package recordings

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/recording"
)

// A transfer, park or stop that the recording refuses answers its own
// code, which the console shows in words about the recording (P138).
func TestARefusalOfTheRecordingAnswersItsOwnCode(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/calls/c1", nil)
	fail(w, r, "recording control", fmt.Errorf("wrapped: %w", recording.ErrStopFailed))
	var body struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if w.Code != http.StatusConflict || body.Code != "recording_stop_failed" {
		t.Errorf("got %d %s, want 409 recording_stop_failed", w.Code, w.Body.String())
	}
}
