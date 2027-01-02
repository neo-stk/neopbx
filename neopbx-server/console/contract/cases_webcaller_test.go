//go:build contract

package contract_test

import (
	"github.com/neo-stk/neopbx/neopbx-server/console/contract"
)

// qualityReport is a web caller's quality summary of a call of 42
// seconds (docs/call-quality.md).
func qualityReport(mos float64) map[string]any {
	return map[string]any{
		"device_id": "1", "direction": "outgoing", "duration_ms": 42000, "samples": 21, "codec": "opus",
		"mos": mos, "level": "fair", "reason": "packet_loss",
		"average": map[string]any{"packets_lost_percent": 4.2, "jitter_ms": 9, "rtt_ms": 38, "bitrate_kbps": 31.5, "concealed_percent": 5},
		"worst": map[string]any{"offset_ms": 12000, "duration_ms": 10000, "mos": 2.4, "reason": "packet_loss",
			"packets_lost_percent": 16, "jitter_ms": 14, "rtt_ms": 40},
		"levels_percent": map[string]any{"good": 60, "fair": 25, "poor": 15},
		"recoveries":     0, "relayed": false,
	}
}

// The web caller's credentials. A seeded person with an extension gets
// the store's web device (made on the first request) with a new random
// password; one without an extension gets no_extension. The password and
// the user name, which holds the device's id, differ on every run.
//
// A quality summary finds no call: the seeded calls are older than an
// hour, and device 1 is nobody's web device or has no leg that fits. A
// number out of its range is refused.
func init() {
	contract.Group("webcaller",
		contract.Case{Name: "credentials", Method: "POST", Path: "/api/webcaller/credentials",
			Volatile: []string{"?data.password", "?data.username"}},
		contract.Case{Name: "quality-no-call", Method: "POST", Path: "/api/webcaller/quality", Body: qualityReport(3.8)},
		contract.Case{Name: "quality-invalid", Method: "POST", Path: "/api/webcaller/quality", Body: qualityReport(7),
			BadBody: "a score above 4.5, which the schema's maximum refuses as the server does"},
	)
}
