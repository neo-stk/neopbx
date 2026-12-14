package callfeatures

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"fmt"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
)

// A transfer, park or stop that the recording refuses answers its own
// code, which the console shows in words about the recording (P138).
func TestARefusalOfTheRecordingAnswersItsOwnCode(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/api/calls/c1", nil)
	engineFailed(w, r, fmt.Errorf("wrapped: %w", engine.ErrRecordingNotStopped))
	var body struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if w.Code != http.StatusConflict || body.Code != "recording_not_stopped" {
		t.Errorf("got %d %s, want 409 recording_not_stopped", w.Code, w.Body.String())
	}
}
