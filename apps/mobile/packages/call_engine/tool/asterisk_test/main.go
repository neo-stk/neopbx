package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

const (
	engineToneHz = 2200.0
	phoneBToneHz = 1550.0
	phoneCToneHz = 1700.0
	stepTimeout  = 25 * time.Second
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "asterisk_test: FAIL: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("asterisk_test: PASS")
}

func run() error {
	serverURL := strings.TrimRight(os.Getenv("NEOPBX_URL"), "/")
	password := os.Getenv("NEOPBX_PASSWORD")
	sipAddr := os.Getenv("NEOPBX_SIP_ADDR")
	appBin := os.Getenv("CALL_ENGINE_APP_BIN")
	driverCmd := os.Getenv("CALL_ENGINE_DRIVER_CMD")
	if os.Getenv("CALL_ENGINE_STANDIN") == "1" {
		return runStandin(driverCmd)
	}
	controlListen := os.Getenv("CALL_ENGINE_CONTROL_LISTEN")
	if serverURL == "" || password == "" || (appBin == "" && driverCmd == "") {
		return errors.New("NEOPBX_URL, NEOPBX_PASSWORD and either CALL_ENGINE_APP_BIN or CALL_ENGINE_DRIVER_CMD are required")
	}
	if sipAddr == "" {
		sipAddr = "127.0.0.1:5060"
	}
	if controlListen == "" {
		controlListen = "127.0.0.1:0"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	api, err := newAdminClient(serverURL)
	if err != nil {
		return err
	}
	if err := api.signInAndStepUp("e2e_owner", password); err != nil {
		return fmt.Errorf("admin sign-in: %w", err)
	}
	if err := api.keepStatus("200"); err != nil {
		return fmt.Errorf("status schedule of 200: %w", err)
	}
	// The emulator reaches this machine as 10.0.2.2; the desktop app runs on
	// it and needs no help.
	desktop := os.Getenv("CALL_ENGINE_DESKTOP") == "1"
	if driverCmd != "" && !desktop {
		if err := api.configureEmulatorICECandidates(); err != nil {
			return fmt.Errorf("configure emulator ICE candidates: %w", err)
		}
		// A slow emulator needs more than the seeded 20 s to start the app,
		// draw the caller's name and take the tap on Answer. The no-answer
		// rule then took the call away while a step still worked on it
		// (#1850), or in the moment it was answered (#1930).
		if err := api.setRingSeconds("200", 90); err != nil {
			return fmt.Errorf("ring time of 200: %w", err)
		}
	}

	devB, err := api.revealDeskPhone("201")
	if err != nil {
		return fmt.Errorf("reveal 201 desk phone: %w", err)
	}
	devC, err := api.revealDeskPhone("203")
	if err != nil {
		return fmt.Errorf("reveal 203 desk phone: %w", err)
	}

	// Register phone farm phones B (201) and C (203) against Asterisk.
	phoneB, err := phonefarm.NewPhone(phonefarm.Config{
		User:        devB.Username,
		Password:    devB.Password,
		DisplayName: "Jonas Weber",
		Registrar:   sipAddr,
		IP:          "127.0.0.1",
		Transport:   phonefarm.UDP,
		Tone:        phoneBToneHz,
	})
	if err != nil {
		return fmt.Errorf("new phone B: %w", err)
	}
	defer func() { _ = phoneB.Close() }()

	phoneC, err := phonefarm.NewPhone(phonefarm.Config{
		User:        devC.Username,
		Password:    devC.Password,
		DisplayName: "Lukas Meyer",
		Registrar:   sipAddr,
		IP:          "127.0.0.1",
		Transport:   phonefarm.UDP,
		Tone:        phoneCToneHz,
	})
	if err != nil {
		return fmt.Errorf("new phone C: %w", err)
	}
	defer func() { _ = phoneC.Close() }()

	if err := phoneB.Register(ctx); err != nil {
		return fmt.Errorf("register phone B (%s): %w", devB.Username, err)
	}
	if err := phoneC.Register(ctx); err != nil {
		return fmt.Errorf("register phone C (%s): %w", devC.Username, err)
	}
	if err := api.waitDeviceOnline(ctx, devB.ID); err != nil {
		return fmt.Errorf("phone B online: %w", err)
	}
	if err := api.waitDeviceOnline(ctx, devC.ID); err != nil {
		return fmt.Errorf("phone C online: %w", err)
	}
	fmt.Printf("asterisk_test: phone B (201/%s) and phone C (203/%s) online\n", devB.Username, devC.Username)

	// Keep desk phone SIP registrations alive across long emulator runs.
	go func() {
		ticker := time.NewTicker(90 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_ = phoneB.Register(ctx)
				_ = phoneC.Register(ctx)
			}
		}
	}()

	// Start PulseAudio virtual mic stream and speaker analyser.
	audioCtx, stopAudio := context.WithCancel(ctx)
	defer stopAudio()

	speaker := newSpeakerAnalyser()
	if err := startPulseAudioStreams(audioCtx, speaker); err != nil {
		return fmt.Errorf("pulseaudio streams: %w", err)
	}

	proxy, err := startSipProxy(serverURL)
	if err != nil {
		return fmt.Errorf("sip proxy: %w", err)
	}
	defer proxy.Close()

	ctl := &controlServer{
		runCtx:  ctx,
		api:     api,
		proxy:   proxy,
		phoneB:  phoneB,
		phoneC:  phoneC,
		speaker: speaker,
		audio:   newAudioKeeper(),
	}
	// The phone app's push test: the relay with a fake Google service, on an
	// address the server reaches (NEOPBX_PUSH_RELAY_NETWORKS) with a
	// certificate it trusts (SSL_CERT_FILE).
	if addr := os.Getenv("NEOPBX_PUSH_RELAY_ADDR"); addr != "" {
		rig, err := startPushRig(addr, os.Getenv("NEOPBX_PUSH_RELAY_CERT"), os.Getenv("NEOPBX_PUSH_RELAY_KEY"))
		if err != nil {
			return fmt.Errorf("push relay: %w", err)
		}
		defer rig.close()
		if err := api.configurePushRelay(rig.url); err != nil {
			return fmt.Errorf("push relay settings: %w", err)
		}
		ctl.push = rig
	}
	// The carrier simulator behind the server, the emergency route's line
	if network := os.Getenv("NEOPBX_CARRIER_NETWORK"); network != "" {
		rig, err := startCarrier(ctx, api, network)
		if err != nil {
			return fmt.Errorf("carrier simulator: %w", err)
		}
		defer rig.close()
		ctl.carrier = rig
	}
	ctlURL, ctlPort, closeCtl, err := ctl.start(controlListen)
	if err != nil {
		return fmt.Errorf("control server: %w", err)
	}
	defer closeCtl()

	var cmd *exec.Cmd
	if driverCmd != "" {
		fmt.Printf("asterisk_test: running external driver (control %s, port %d)\n", ctlURL, ctlPort)
		cmd = exec.CommandContext(ctx, "bash", "-c", driverCmd)
		controlHost := "10.0.2.2"
		if desktop {
			controlHost = "127.0.0.1"
		}
		cmd.Env = append(os.Environ(),
			fmt.Sprintf("NEOPBX_CONTROL_PORT=%d", ctlPort),
			fmt.Sprintf("NEOPBX_CONTROL_URL=http://%s:%d", controlHost, ctlPort),
			"NEOPBX_HOST_CONTROL_URL="+ctlURL,
		)
	} else {
		fmt.Printf("asterisk_test: launching %s via proxy %s -> %s (control %s)\n", appBin, proxy.URL(), serverURL, ctlURL)
		cmd = exec.CommandContext(ctx, "xvfb-run", "-a", appBin)
		cmd.Env = append(os.Environ(),
			"CALL_ENGINE_SCENARIO=ci",
			"CALL_ENGINE_SERVER_URL="+proxy.URL(),
			"CALL_ENGINE_CONTROL_URL="+ctlURL,
			"CALL_ENGINE_USERNAME=e2e_owner",
			"CALL_ENGINE_PASSWORD="+password,
			"CALL_ENGINE_TARGET=201",
			"CALL_ENGINE_TRANSFER_TARGET=203",
			"CALL_ENGINE_SELF_EXTENSION=200",
			"CALL_ENGINE_CLIENT_KIND=mobile",
			"CALL_ENGINE_DISABLE_AUDIO_PROCESSING=1",
		)
	}
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "\n--- phone B SIP log ---\n%s\n", phoneB.Log())
		fmt.Fprintf(os.Stderr, "\n--- phone C SIP log ---\n%s\n", phoneC.Log())
		return fmt.Errorf("driver exited with error: %w", err)
	}
	return nil
}

func startPulseAudioStreams(ctx context.Context, speaker *speakerAnalyser) error {
	// Feed a continuous sine wave into mic_sink (remapped as virt_mic).
	pacat := exec.CommandContext(ctx, "pacat",
		"--playback",
		"--device=mic_sink",
		fmt.Sprintf("--rate=%d", audioRate),
		"--channels=1",
		"--format=s16le",
		"--latency-msec=120",
		// Says "Stream underrun." when the microphone ran dry
		"--verbose",
	)
	micPipe, err := pacat.StdinPipe()
	if err != nil {
		return fmt.Errorf("pacat stdin pipe: %w", err)
	}
	pacat.Stderr = os.Stderr
	if err := pacat.Start(); err != nil {
		return fmt.Errorf("start pacat: %w", err)
	}
	go func() {
		defer micPipe.Close()
		writeToneStream(ctx, micPipe, engineToneHz)
		_ = pacat.Wait()
	}()

	// Record audio rendered by flutter_webrtc to spk_sink via spk_sink.monitor.
	parec := exec.CommandContext(ctx, "parec",
		"--device=spk_sink.monitor",
		fmt.Sprintf("--rate=%d", audioRate),
		"--channels=1",
		"--format=s16le",
		"--latency-msec=40",
	)
	spkPipe, err := parec.StdoutPipe()
	if err != nil {
		return fmt.Errorf("parec stdout pipe: %w", err)
	}
	parec.Stderr = os.Stderr
	if err := parec.Start(); err != nil {
		return fmt.Errorf("start parec: %w", err)
	}
	go func() {
		speaker.readFrom(ctx, spkPipe)
		_ = parec.Wait()
	}()

	return nil
}

type controlServer struct {
	runCtx  context.Context
	api     *adminClient
	proxy   *sipProxy
	phoneB  *phonefarm.Phone
	phoneC  *phonefarm.Phone
	speaker *speakerAnalyser
	audio   *audioKeeper
	// mic turns the app's microphone tone on and off where it has one device with the speaker, else nil
	mic *toneSwitch

	mu          sync.Mutex
	activeCallB *phonefarm.Call
	// ringingB is phone B's call that rings unanswered (ring-b)
	ringingB        *phonefarm.Call
	pendingDialDone <-chan error
	// logFrom is where the server's log stood when update-server began
	logFrom int64

	// push is the relay with the fake Google service (push_steps.go), nil
	// without NEOPBX_PUSH_RELAY_ADDR; appDeviceID is the app's calling device.
	push        *pushRig
	appDeviceID string
	// carrier is the carrier simulator behind the server (carrier_steps.go),
	// nil without NEOPBX_CARRIER_NETWORK.
	carrier *carrierRig
}

func (c *controlServer) start(listenAddr string) (string, int, func(), error) {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /verify/registered", c.verifyRegistered)
	mux.HandleFunc("POST /step/answer-b", c.answerB)
	mux.HandleFunc("POST /step/call-from-b", c.callFromB)
	mux.HandleFunc("POST /step/wait-b-answered", c.waitBAnswered)
	mux.HandleFunc("POST /step/drop-sip-socket", c.dropSipSocket)
	mux.HandleFunc("POST /step/hangup-b", c.hangupB)
	mux.HandleFunc("POST /step/verify-two-way", c.verifyTwoWay)
	mux.HandleFunc("POST /step/verify-held", c.verifyHeld)
	mux.HandleFunc("POST /step/verify-dtmf", c.verifyDTMF)
	mux.HandleFunc("POST /step/verify-transfer", c.verifyTransfer)
	mux.HandleFunc("POST /step/verify-b-ended", c.verifyBEnded)
	c.addAndroidSteps(mux)
	c.addPushSteps(mux)
	c.addCarSteps(mux)
	c.addDesktopSteps(mux)
	c.addRestartSteps(mux)
	c.addCarrierSteps(mux)

	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		return "", 0, nil, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	hs := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = hs.Serve(ln) }()
	return fmt.Sprintf("http://127.0.0.1:%d", port), port, func() { _ = hs.Close() }, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (c *controlServer) verifyRegistered(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DeviceID string `json:"device_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	if err := c.api.waitDeviceOnline(ctx, in.DeviceID); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (c *controlServer) answerB(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	call, err := c.phoneB.WaitCall(ctx)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("phone B wait call: %v", err)})
		return
	}
	if err := call.Answer(ctx); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("phone B answer: %v", err)})
		return
	}
	c.mu.Lock()
	c.activeCallB = call
	c.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (c *controlServer) getCallB() *phonefarm.Call {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.activeCallB
}

func (c *controlServer) callFromB(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Target string `json:"target"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	if in.Target == "" {
		in.Target = "200"
	}

	c.dialFromB(in.Target)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (c *controlServer) waitBAnswered(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	done := c.pendingDialDone
	c.mu.Unlock()
	if done == nil {
		if c.getCallB() != nil {
			writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
			return
		}
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no outgoing call from phone B in flight"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	select {
	case err := <-done:
		c.mu.Lock()
		if c.pendingDialDone == done {
			c.pendingDialDone = nil
		}
		c.mu.Unlock()
		if err != nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("phone B dial failed: %v", err)})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	case <-ctx.Done():
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("phone B dial wait timed out: %v", ctx.Err())})
	}
}

func (c *controlServer) dropSipSocket(w http.ResponseWriter, r *http.Request) {
	dropped := c.proxy.DropSipSockets()
	if dropped == 0 {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no active /ws/sip socket to drop"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"dropped": dropped})
}

func (c *controlServer) hangupB(w http.ResponseWriter, r *http.Request) {
	callB := c.getCallB()
	if callB == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no active phone B call"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	if err := callB.Hangup(ctx); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("phone B hangup: %v", err)})
		return
	}
	c.mu.Lock()
	c.activeCallB = nil
	c.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (c *controlServer) verifyTwoWay(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	if err := c.checkTwoWay(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "asterisk_test: verify-two-way failed: %s\n", err)
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// checkTwoWay proves audio in both directions: phone B hears the engine's
// microphone tone and the engine's speaker plays phone B's tone.
func (c *controlServer) checkTwoWay(ctx context.Context) error {
	callB := c.getCallB()
	if callB == nil {
		return errors.New("no active phone B call")
	}
	if c.mic != nil {
		return c.inTurns(ctx, callB, phoneBToneHz)
	}
	var wg sync.WaitGroup
	errCh := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		if err := throughEmulator(ctx, engineToneHz, func(ctx context.Context) error { return callB.HearsOnly(ctx, engineToneHz) },
			func() ([]keptBlock, int) { return callBlocks(callB) }); err != nil {
			st := callB.Stats()
			errCh <- fmt.Errorf("phone B hearing engine %.0f Hz: %w (RTP: %d packets, %d lost, %d senders from %v)",
				engineToneHz, err, st.PacketsReceived, st.PacketsLost, st.SSRCs, st.Sources)
		}
	}()
	go func() {
		defer wg.Done()
		if err := throughEmulator(ctx, phoneBToneHz, func(ctx context.Context) error { return c.speaker.HearsOnly(ctx, phoneBToneHz) },
			func() ([]keptBlock, int) { return speakerBlocks(c.speaker) }); err != nil {
			errCh <- fmt.Errorf("engine speaker hearing phone B %.0f Hz: %w", phoneBToneHz, err)
		}
	}()
	wg.Wait()
	close(errCh)

	var errs []string
	for err := range errCh {
		errs = append(errs, err.Error())
	}
	bBlocks, bRate := callBlocks(callB)
	sBlocks, sRate := speakerBlocks(c.speaker)
	c.audio.keep("two-way", len(errs) == 0,
		party{name: "phone-b", blocks: bBlocks, rate: bRate, want: engineToneHz},
		party{name: "speaker", blocks: sBlocks, rate: sRate, want: phoneBToneHz})
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

func (c *controlServer) verifyHeld(w http.ResponseWriter, r *http.Request) {
	callB := c.getCallB()
	if callB == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no active phone B call"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()

	if err := callB.HearsOtherAudio(ctx); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("phone B MOH while held: %v", err)})
		return
	}
	if err := c.speaker.HearsSilence(ctx); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("engine speaker silence while held: %v", err)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (c *controlServer) verifyDTMF(w http.ResponseWriter, r *http.Request) {
	callB := c.getCallB()
	if callB == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no active phone B call"})
		return
	}
	var in struct {
		Keys  string `json:"keys"`
		Muted bool   `json:"muted"` // the app is: no sound comes after the keys
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	if err := callB.WaitDTMF(ctx, in.Keys); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("phone B DTMF %q: %v", in.Keys, err)})
		return
	}
	if in.Muted {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if c.mic != nil {
		callB.Mute(true)
		c.mic.on.Store(true)
		defer func() { c.mic.on.Store(false); callB.Mute(false) }()
	}
	// WaitDTMF returns on the first RFC 4733 packet of the final digit; wait
	// for normal engine audio to resume so the DTMF end packet has cleared
	// Asterisk's RTP bridge before a subsequent transfer or hangup runs.
	if err := throughEmulator(ctx, engineToneHz, func(ctx context.Context) error { return callB.HearsOnly(ctx, engineToneHz) },
		func() ([]keptBlock, int) { return callBlocks(callB) }); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("phone B audio after DTMF %q: %v", in.Keys, err)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (c *controlServer) verifyTransfer(w http.ResponseWriter, r *http.Request) {
	callB := c.getCallB()
	if callB == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no active phone B call"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()

	callC, err := c.phoneC.WaitCall(ctx)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("phone C wait transfer call: %v", err)})
		return
	}
	if err := callC.Answer(ctx); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("phone C answer: %v", err)})
		return
	}
	if err := callB.HearsOnly(ctx, phoneCToneHz); err != nil {
		_ = callC.Hangup(ctx)
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("post-transfer phone B hearing C: %v", err)})
		return
	}
	if err := callC.HearsOnly(ctx, phoneBToneHz); err != nil {
		_ = callC.Hangup(ctx)
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("post-transfer phone C hearing B: %v", err)})
		return
	}
	_ = callC.Hangup(ctx)
	_ = callB.WaitEnded(ctx)
	c.mu.Lock()
	c.activeCallB = nil
	c.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (c *controlServer) verifyBEnded(w http.ResponseWriter, r *http.Request) {
	callB := c.getCallB()
	if callB == nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no active phone B call"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	if err := callB.WaitEnded(ctx); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("phone B wait ended: %v", err)})
		return
	}
	c.mu.Lock()
	c.activeCallB = nil
	c.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------------------------------------------------------------------------
// NeoPBX admin HTTP client (for revealing desk phone passwords & status)
// ---------------------------------------------------------------------------

type adminClient struct {
	base string
	http *http.Client
	csrf string
}

type revealedDevice struct {
	ID       string
	Username string
	Password string
	Port     int
}

func newAdminClient(base string) (*adminClient, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	return &adminClient{
		base: base,
		http: &http.Client{Jar: jar, Timeout: 15 * time.Second},
	}, nil
}

func (a *adminClient) refreshCSRF() error {
	var out struct {
		Data struct {
			CSRFToken string `json:"csrf_token"`
		} `json:"data"`
	}
	if err := a.getJSON("/api/auth/state", &out); err != nil {
		return err
	}
	a.csrf = out.Data.CSRFToken
	return nil
}

func (a *adminClient) signInAndStepUp(username, password string) error {
	if err := a.refreshCSRF(); err != nil {
		return err
	}
	if err := a.postJSON("/api/auth/login", map[string]any{
		"username": username,
		"password": password,
	}, nil); err != nil {
		return err
	}
	if err := a.refreshCSRF(); err != nil {
		return err
	}
	return a.postJSON("/api/auth/step-up", map[string]any{
		"password": password,
	}, nil)
}

func (a *adminClient) configureEmulatorICECandidates() error {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	var candidates []map[string]any
	addCandidate := func(local string) {
		if seen[local] || len(candidates) >= 16 {
			return
		}
		seen[local] = true
		candidates = append(candidates, map[string]any{
			"local":      local,
			"public":     "10.0.2.2",
			"keep_local": false,
		})
	}
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok || ipNet.IP == nil {
			continue
		}
		ip4 := ipNet.IP.To4()
		if ip4 == nil || ip4.IsLoopback() || ip4.IsUnspecified() {
			continue
		}
		addCandidate(ip4.String())
	}
	if len(candidates) == 0 {
		addCandidate("127.0.0.1")
	}
	if err := a.doJSON(http.MethodPatch, "/api/media/settings", map[string]any{
		"ice_host_candidates": candidates,
	}, nil); err != nil {
		return err
	}
	fmt.Printf("asterisk_test: configured %d ICE host candidate mapping(s) -> 10.0.2.2\n", len(candidates))
	time.Sleep(500 * time.Millisecond)
	return nil
}

// extensionID finds the id of the extension with that number.
func (a *adminClient) extensionID(number string) (string, error) {
	var exts struct {
		Data struct {
			Items []struct {
				ID     string `json:"id"`
				Number string `json:"number"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := a.getJSON("/api/extensions?limit=500", &exts); err != nil {
		return "", err
	}
	for _, x := range exts.Data.Items {
		if x.Number == number {
			return x.ID, nil
		}
	}
	return "", fmt.Errorf("extension %s not found", number)
}

// setRingSeconds sets how long an extension rings before its no-answer rule
// takes the call, in every status: a status with a time of its own, such as
// the seeded 20 s of 200, comes before the extension's (#1930).
func (a *adminClient) setRingSeconds(number string, seconds int) error {
	id, err := a.extensionID(number)
	if err != nil {
		return err
	}
	if err := a.doJSON(http.MethodPatch, "/api/extensions/"+id, map[string]any{"ring_seconds": seconds}, nil); err != nil {
		return err
	}
	var fw struct {
		Data struct {
			Profiles []map[string]any `json:"profiles"`
		} `json:"data"`
	}
	path := "/api/extensions/" + id + "/forwarding"
	if err := a.getJSON(path, &fw); err != nil {
		return err
	}
	for _, p := range fw.Data.Profiles {
		p["no_answer_seconds"] = 0 // the extension's ring time
	}
	return a.doJSON(http.MethodPatch, path, map[string]any{"profiles": fw.Data.Profiles}, nil)
}

// keepStatus removes an extension's status schedule: the seeded one of 200
// changes to lunch at noon and to do not disturb at six, and a call in a
// test that runs just then does not ring.
func (a *adminClient) keepStatus(number string) error {
	id, err := a.extensionID(number)
	if err != nil {
		return err
	}
	var list struct {
		Data struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		} `json:"data"`
	}
	path := "/api/extensions/" + id + "/status-schedule"
	if err := a.getJSON(path, &list); err != nil {
		return err
	}
	for _, e := range list.Data.Items {
		if err := a.doJSON(http.MethodDelete, path+"/"+e.ID, nil, nil); err != nil {
			return err
		}
	}
	return nil
}

func (a *adminClient) revealDeskPhone(extNumber string) (revealedDevice, error) {
	extID, err := a.extensionID(extNumber)
	if err != nil {
		return revealedDevice{}, err
	}

	var devs struct {
		Data struct {
			Items []struct {
				ID      string `json:"id"`
				Kind    string `json:"kind"`
				Enabled bool   `json:"enabled"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := a.getJSON("/api/devices?extension_id="+extID+"&limit=100", &devs); err != nil {
		return revealedDevice{}, err
	}
	var devID string
	for _, d := range devs.Data.Items {
		if d.Kind == "desk_phone" && d.Enabled {
			devID = d.ID
			break
		}
	}
	if devID == "" {
		return revealedDevice{}, fmt.Errorf("no enabled desk_phone for extension %s", extNumber)
	}

	var revealed struct {
		Data struct {
			Username string `json:"sip_username"`
			Password string `json:"sip_password"`
			Port     int    `json:"sip_port"`
		} `json:"data"`
	}
	if err := a.postJSON("/api/devices/"+devID+"/password/reveal", map[string]any{}, &revealed); err != nil {
		return revealedDevice{}, err
	}
	return revealedDevice{
		ID:       devID,
		Username: revealed.Data.Username,
		Password: revealed.Data.Password,
		Port:     revealed.Data.Port,
	}, nil
}

func (a *adminClient) waitDeviceOnline(ctx context.Context, deviceID string) error {
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	lastState := "unknown"
	for {
		var regs struct {
			Data struct {
				Asterisk string `json:"asterisk"`
				Items    []struct {
					DeviceID string `json:"device_id"`
					State    string `json:"state"`
				} `json:"items"`
			} `json:"data"`
		}
		if err := a.getJSON("/api/devices/registrations", &regs); err != nil {
			// A failing request says so, not "unknown"
			lastState = "no answer: " + err.Error()
		} else {
			lastState = "not listed, asterisk " + regs.Data.Asterisk
			for _, item := range regs.Data.Items {
				if item.DeviceID == deviceID {
					lastState = item.State
					if item.State == "online" {
						return nil
					}
				}
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("device %s not online (last state: %s): %w", deviceID, lastState, ctx.Err())
		case <-tick.C:
		}
	}
}

func (a *adminClient) getJSON(path string, out any) error {
	resp, err := a.http.Get(a.base + path)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("GET %s -> %d: %s", path, resp.StatusCode, string(body))
	}
	if out != nil {
		return json.Unmarshal(body, out)
	}
	return nil
}

func (a *adminClient) postJSON(path string, payload any, out any) error {
	return a.doJSON(http.MethodPost, path, payload, out)
}

func (a *adminClient) doJSON(method, path string, payload any, out any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(method, a.base+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if a.csrf != "" {
		req.Header.Set("X-CSRF-Token", a.csrf)
	}
	resp, err := a.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s -> %d: %s", method, path, resp.StatusCode, string(body))
	}
	if out != nil {
		return json.Unmarshal(body, out)
	}
	return nil
}
