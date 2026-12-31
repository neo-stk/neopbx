package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"sync/atomic"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm/farmdtls"
)

// The desktop app's calls on Windows and macOS (apps/mobile/tool/ci_desktop_standin_calls.sh), whose runners
// have no Docker for the test stack's Asterisk. CALL_ENGINE_STANDIN=1: the phone system is a stand-in
// (standin_sip.go), and the app's sign-in and lists come from the fake NeoPBX (tool/fake_server.dart), which
// hands the app's SIP socket to it. The phones are the farm's, speaking as a browser does. 112 is one of them:
// nothing leaves the machine.
//
// CALL_ENGINE_STANDIN_LISTEN is where the stand-in takes the socket. The app's microphone and speaker are
// virtual devices (openSound).

// The same tone as phone B's, far enough from the microphone's: the app's echo canceller takes a closer one
// (1900 Hz beside 2200 Hz) for the microphone's echo and silences it.
const emergencyToneHz = phoneBToneHz

func runStandin(driverCmd string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	listen := os.Getenv("CALL_ENGINE_STANDIN_LISTEN")
	if driverCmd == "" || listen == "" {
		return errors.New("CALL_ENGINE_DRIVER_CMD and CALL_ENGINE_STANDIN_LISTEN are required")
	}
	sip, err := startStandinSIP(listen)
	if err != nil {
		return fmt.Errorf("stand-in: %w", err)
	}
	defer sip.close()

	phone := func(number, name string, tone float64) (*phonefarm.Phone, error) {
		return newStandinPhone(ctx, sip.addr(), number, name, tone)
	}
	phoneB, err := phone("201", "Jonas Weber", phoneBToneHz)
	if err != nil {
		return err
	}
	defer func() { _ = phoneB.Close() }()
	phoneC, err := phone("203", "Lukas Meyer", phoneCToneHz)
	if err != nil {
		return err
	}
	defer func() { _ = phoneC.Close() }()
	emergency, err := phone("112", "Stand-in for 112", emergencyToneHz)
	if err != nil {
		return err
	}
	defer func() { _ = emergency.Close() }()

	speaker := newSpeakerAnalyser()
	mic, err := startSound(ctx, speaker)
	if err != nil {
		return err
	}
	ctl := &controlServer{runCtx: ctx, mic: mic, phoneB: phoneB, phoneC: phoneC, speaker: speaker, audio: newAudioKeeper()}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /verify/registered", func(w http.ResponseWriter, r *http.Request) {
		for until := time.Now().Add(stepTimeout); time.Now().Before(until); time.Sleep(200 * time.Millisecond) {
			if sip.registered(appNumber) {
				writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
				return
			}
		}
		fail(w, "registered", errors.New("the app did not register at the stand-in"))
	})
	mux.HandleFunc("POST /step/answer-b", ctl.answerB)
	mux.HandleFunc("POST /step/ring-answer-b", ctl.ringAnswerB)
	mux.HandleFunc("POST /step/verify-two-way", ctl.verifyTwoWay)
	mux.HandleFunc("POST /step/verify-on-hold", ctl.verifyOnHold)
	mux.HandleFunc("POST /step/verify-dtmf", ctl.verifyDTMF)
	mux.HandleFunc("POST /step/verify-transfer", ctl.verifyTransferred)
	mux.HandleFunc("POST /step/call-from-b", ctl.callFromB)
	mux.HandleFunc("POST /step/wait-b-answered", ctl.waitBAnswered)
	mux.HandleFunc("POST /step/verify-b-ended", ctl.verifyBEnded)
	mux.HandleFunc("POST /step/answer-emergency", func(w http.ResponseWriter, r *http.Request) {
		ctl.answerEmergency(w, r, emergency)
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	hs := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = hs.Serve(ln) }()
	defer func() { _ = hs.Close() }()

	cmd := exec.CommandContext(ctx, "bash", "-c", driverCmd)
	cmd.Env = append(os.Environ(), "NEOPBX_CONTROL_URL=http://"+ln.Addr().String())
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		for name, p := range map[string]*phonefarm.Phone{"201": phoneB, "203": phoneC, "112": emergency} {
			fmt.Fprintf(os.Stderr, "\n--- phone %s SIP log ---\n%s\n", name, p.Log())
		}
		return fmt.Errorf("driver exited with error: %w", err)
	}
	return nil
}

func newStandinPhone(ctx context.Context, registrar, number, name string, tone float64) (*phonefarm.Phone, error) {
	dtls, err := farmdtls.New()
	if err != nil {
		return nil, err
	}
	p, err := phonefarm.NewPhone(phonefarm.Config{
		User:          number,
		DisplayName:   name,
		Registrar:     registrar,
		Transport:     phonefarm.WS,
		WebSocketPath: "/ws/sip",
		Media:         phonefarm.DTLSSRTP,
		DTLS:          dtls,
		Codecs:        []phonefarm.Codec{phonefarm.Opus, phonefarm.PCMU},
		IP:            "127.0.0.1",
		// WebRTC offers and takes no loopback address
		MediaIP: ownAddress(),
		Tone:    tone,
	})
	if err != nil {
		return nil, fmt.Errorf("phone %s: %w", number, err)
	}
	if err := p.Register(ctx); err != nil {
		_ = p.Close()
		return nil, fmt.Errorf("register phone %s: %w", number, err)
	}
	return p, nil
}

// ownAddress is the address this machine sends from; asking for it sends nothing.
func ownAddress() string {
	c, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return "127.0.0.1"
	}
	defer func() { _ = c.Close() }()
	return c.LocalAddr().(*net.UDPAddr).IP.String()
}

// startSound gives the app a microphone that hears a tone, and listens to what it plays (openSound). Where
// there is one device for both (oneSoundDevice), the switch it returns turns the microphone's tone on and
// off; else it is nil and the tone plays all the time.
func startSound(ctx context.Context, speaker *speakerAnalyser) (*toneSwitch, error) {
	mic, spk, err := openSound(ctx)
	if err != nil {
		return nil, err
	}
	var gate *toneSwitch
	if oneSoundDevice {
		gate = &toneSwitch{to: mic}
		mic = gate
	}
	go writeToneStream(ctx, mic, engineToneHz)
	go speaker.readFrom(ctx, spk)
	return gate, nil
}

// toneSwitch passes the microphone's tone on, or silence.
type toneSwitch struct {
	to io.Writer
	on atomic.Bool
}

func (s *toneSwitch) Write(b []byte) (int, error) {
	if !s.on.Load() {
		b = make([]byte, len(b))
	}
	return s.to.Write(b)
}

// inTurns proves the sound of the call in both directions one after the other: the app's microphone hears
// what the app plays, so only one side speaks at a time.
func (c *controlServer) inTurns(ctx context.Context, call *phonefarm.Call, tone float64) error {
	defer func() { c.mic.on.Store(false); call.Mute(false) }()
	c.mic.on.Store(false)
	call.Mute(false)
	if err := c.speaker.HearsOnly(ctx, tone); err != nil {
		return fmt.Errorf("the app plays %.0f Hz: %w", tone, err)
	}
	call.Mute(true)
	c.mic.on.Store(true)
	if err := call.HearsOnly(ctx, engineToneHz); err != nil {
		return fmt.Errorf("the phone hears the app: %w", err)
	}
	return nil
}

// verifyOnHold checks a call the app holds with nobody between the two who plays music: phone B is told so
// and hears nothing, and the app plays nothing.
func (c *controlServer) verifyOnHold(w http.ResponseWriter, r *http.Request) {
	callB := c.getCallB()
	if callB == nil {
		fail(w, "verify-on-hold", errors.New("no active phone B call"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	for _, step := range []struct {
		what string
		is   func(context.Context) error
	}{
		{"phone B told of the hold", func(ctx context.Context) error { return callB.WaitRemoteHold(ctx, true) }},
		{"the app plays nothing", c.speaker.HearsSilence},
		{"phone B hears nothing", func(ctx context.Context) error {
			if c.mic != nil {
				c.mic.on.Store(true)
				defer c.mic.on.Store(false)
				time.Sleep(time.Second)
			}
			return callB.HearsSilence(ctx)
		}},
	} {
		if err := step.is(ctx); err != nil {
			fail(w, "verify-on-hold", fmt.Errorf("%s: %w", step.what, err))
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// verifyTransferred answers phone C's call after the app's transfer. Without a phone system between them
// phone B calls C itself and ends its call with the app.
func (c *controlServer) verifyTransferred(w http.ResponseWriter, r *http.Request) {
	callB := c.getCallB()
	if callB == nil {
		fail(w, "verify-transfer", errors.New("no active phone B call"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	callC, err := c.phoneC.WaitCall(ctx)
	if err != nil {
		fail(w, "verify-transfer", fmt.Errorf("phone C: %w", err))
		return
	}
	if err := callC.Answer(ctx); err != nil {
		fail(w, "verify-transfer", fmt.Errorf("phone C answers: %w", err))
		return
	}
	defer func() { _ = callC.Hangup(ctx) }()
	next, err := callB.WaitReferredCall(ctx)
	if err != nil {
		fail(w, "verify-transfer", fmt.Errorf("phone B's call to C: %w", err))
		return
	}
	for _, step := range []struct {
		what string
		is   func(context.Context) error
	}{
		{"phone B hears C", func(ctx context.Context) error { return next.HearsOnly(ctx, phoneCToneHz) }},
		{"phone C hears B", func(ctx context.Context) error { return callC.HearsOnly(ctx, phoneBToneHz) }},
		{"the app's call ends", callB.WaitEnded},
	} {
		if err := step.is(ctx); err != nil {
			fail(w, "verify-transfer", fmt.Errorf("%s: %w", step.what, err))
			return
		}
	}
	c.mu.Lock()
	c.activeCallB = nil
	c.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// answerEmergency answers the stand-in for 112, and both must hear each other.
func (c *controlServer) answerEmergency(w http.ResponseWriter, r *http.Request, p *phonefarm.Phone) {
	ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
	defer cancel()
	call, err := p.WaitCall(ctx)
	if err != nil {
		fail(w, "answer-emergency", err)
		return
	}
	hears := []struct {
		what string
		is   func(context.Context) error
	}{
		{"answer", call.Answer},
		{"112 hears the app", func(ctx context.Context) error { return call.HearsOnly(ctx, engineToneHz) }},
		{"the app plays 112", func(ctx context.Context) error { return c.speaker.HearsOnly(ctx, emergencyToneHz) }},
	}
	if c.mic != nil {
		hears = append(hears[:1], struct {
			what string
			is   func(context.Context) error
		}{"in turns", func(ctx context.Context) error { return c.inTurns(ctx, call, emergencyToneHz) }})
	}
	for _, step := range hears {
		if err := step.is(ctx); err != nil {
			fail(w, "answer-emergency", fmt.Errorf("%s: %w", step.what, err))
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
