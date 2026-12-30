//go:build linux

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/calls/sandbox"
	"github.com/neodeskapp/neopbx/neopbx-server/carriersim"
)

// The carrier simulator behind the test stack (#1177). With
// NEOPBX_CARRIER_NETWORK the harness starts neopbx-server/carriersim on
// that Docker network, which must be internal (no route out; sandbox.Outside
// refuses any other), gives the server a line to it and makes that line the
// emergency route. An emergency number the app dials then reaches the
// simulator's emergency sink, never a provider and never a real emergency
// service, and the step carrier-emergency says what the sink saw.

// carrierRig is the simulator and the server's line to it.
type carrierRig struct {
	sim     *carriersim.Sim
	trunkID string
}

func startCarrier(ctx context.Context, api *adminClient, network string) (*carrierRig, error) {
	sb, err := sandbox.Outside(ctx, network, "desktop-carrier")
	if err != nil {
		return nil, err
	}
	sim, err := carriersim.StartIn(ctx, sb, carriersim.Options{})
	if err != nil {
		if sim != nil {
			_ = sim.Close(context.Background())
		}
		return nil, err
	}
	rig := &carrierRig{sim: sim}
	if rig.trunkID, err = api.createCarrierTrunk(sim.IP()); err != nil {
		rig.close()
		return nil, err
	}
	if err := api.setEmergencyTrunk(rig.trunkID); err != nil {
		rig.close()
		return nil, err
	}
	fmt.Printf("asterisk_test: carrier simulator at %s, line %s is the emergency route\n", sim.Addr(), rig.trunkID)
	return rig, nil
}

func (r *carrierRig) close() {
	if r != nil && r.sim != nil {
		_ = r.sim.Close(context.Background())
	}
}

// createCarrierTrunk adds a line to the simulator's address-based trunk,
// outbound only, as the call tests' PBX has it (neopbx-server/calls).
func (a *adminClient) createCarrierTrunk(host string) (string, error) {
	var out struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := a.postJSON("/api/trunks", map[string]any{
		"name": "Carrier simulator", "template_id": "generic", "transport": "udp",
		"enabled": true, "inbound": false, "outbound": true,
		"settings": map[string]any{
			"mode": "address", "host": host, "port": 5060, "caller_id_mode": "pai",
			"number_format": "e164", "codecs": []string{"alaw", "ulaw"},
		},
	}, &out); err != nil {
		return "", fmt.Errorf("line to the carrier simulator: %w", err)
	}
	if out.Data.ID == "" {
		return "", errors.New("line to the carrier simulator: the answer has no id")
	}
	return out.Data.ID, nil
}

// setEmergencyTrunk makes trunkID the server's emergency route.
func (a *adminClient) setEmergencyTrunk(trunkID string) error {
	if err := a.doJSON(http.MethodPut, "/api/emergency", map[string]any{"trunk_id": trunkID}, nil); err != nil {
		return fmt.Errorf("emergency route: %w", err)
	}
	return nil
}

func (c *controlServer) addCarrierSteps(mux *http.ServeMux) {
	mux.HandleFunc("POST /step/carrier-emergency", c.carrierEmergency)
}

// carrierEmergency waits for the call to `number` (112 by default) at the
// simulator's emergency sink and answers what the sink saw. Without the
// simulator it answers 404, so a run without one says so.
func (c *controlServer) carrierEmergency(w http.ResponseWriter, r *http.Request) {
	if c.carrier == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no carrier simulator (NEOPBX_CARRIER_NETWORK)"})
		return
	}
	var in struct {
		Number string `json:"number"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	if in.Number == "" {
		in.Number = "112"
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	rec, err := c.carrier.sim.WaitRecord(ctx, func(rec carriersim.Record) bool {
		return rec.Emergency() && rec.Number == in.Number
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sink":          rec.Emergency(),
		"number":        rec.Number,
		"trunk":         string(rec.Trunk),
		"caller_number": rec.CallerNumber,
		"pai":           rec.PAI,
		"answered":      rec.Answered(),
	})
}
