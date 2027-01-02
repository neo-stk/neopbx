package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/neo-stk/neopbx/neopbx-server/phonefarm"
)

// The desktop app's steps (apps/mobile/tool/ci_desktop_calling.sh): the app
// runs on this machine's X display, so the harness takes its pictures.

var shotName = regexp.MustCompile(`^[a-z0-9-]{1,64}$`)

func (c *controlServer) addDesktopSteps(mux *http.ServeMux) {
	mux.HandleFunc("POST /step/desktop-shot", c.desktopShot)
	mux.HandleFunc("POST /step/call-from-c", c.callFromC)
	mux.HandleFunc("POST /step/hangup-c", c.hangupC)
	mux.HandleFunc("POST /step/seed-picture", c.seedPicture)
}

// seedPicture gives the account of extension `number` (201 by default) a
// drawn profile picture, so the pictures show people with one and without.
func (c *controlServer) seedPicture(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Number string `json:"number"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	if in.Number == "" {
		in.Number = "201"
	}
	if err := c.api.setPicture(in.Number, drawnPicture()); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// drawnPicture is a 256 px landscape: sky, sun and a hill. No person's
// face goes into the test data.
func drawnPicture() []byte {
	const size = 256
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	sky := color.RGBA{0x9c, 0xc8, 0xe8, 0xff}
	sun := color.RGBA{0xf2, 0xc1, 0x4e, 0xff}
	hill := color.RGBA{0x4f, 0x8a, 0x3c, 0xff}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			dx, dy := x-176, y-84
			hy := 170 + (x-128)*(x-128)/400
			switch {
			case y > hy:
				img.Set(x, y, hill)
			case dx*dx+dy*dy < 34*34:
				img.Set(x, y, sun)
			default:
				img.Set(x, y, sky)
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

// setPicture uploads [picture] as the profile picture of the account that
// extension [number] belongs to.
func (a *adminClient) setPicture(number string, picture []byte) error {
	var exts struct {
		Data struct {
			Items []struct {
				Number    string `json:"number"`
				AccountID string `json:"account_id"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := a.getJSON("/api/extensions?limit=500", &exts); err != nil {
		return err
	}
	account := ""
	for _, x := range exts.Data.Items {
		if x.Number == number {
			account = x.AccountID
		}
	}
	if account == "" {
		return fmt.Errorf("extension %s has no account", number)
	}
	req, err := http.NewRequest(http.MethodPut, a.base+"/api/users/"+account+"/avatar", bytes.NewReader(picture))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "image/png")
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
		return fmt.Errorf("PUT picture of %s -> %d: %s", number, resp.StatusCode, body)
	}
	return nil
}

// Phone C's call to the app: a second call while one runs (a call that
// waits, two calls).
var (
	callCMu sync.Mutex
	callC   *phonefarm.Call
)

// callFromC makes phone C call the target (200 by default) and answers at
// once; the call goes on in the background until hangup-c.
func (c *controlServer) callFromC(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Target string `json:"target"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	if in.Target == "" {
		in.Target = "200"
	}
	go func() {
		ctx, cancel := context.WithTimeout(c.runCtx, stepTimeout)
		defer cancel()
		call, err := c.phoneC.Dial(ctx, in.Target)
		if err != nil {
			fmt.Printf("asterisk_test: phone C dial: %v\n", err)
			return
		}
		callCMu.Lock()
		callC = call
		callCMu.Unlock()
	}()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// hangupC ends phone C's call, if it has one.
func (c *controlServer) hangupC(w http.ResponseWriter, r *http.Request) {
	callCMu.Lock()
	call := callC
	callC = nil
	callCMu.Unlock()
	if call != nil {
		ctx, cancel := context.WithTimeout(r.Context(), stepTimeout)
		defer cancel()
		_ = call.Hangup(ctx)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// desktopShot saves the app's window as CALL_ENGINE_SHOT_DIR/<name>.png. It
// does nothing without that folder or a display: pictures are for people,
// the test does not hang on them.
func (c *controlServer) desktopShot(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	if !shotName.MatchString(in.Name) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name"})
		return
	}
	dir := os.Getenv("CALL_ENGINE_SHOT_DIR")
	if dir == "" || os.Getenv("DISPLAY") == "" {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeJSON(w, http.StatusOK, map[string]string{"skipped": err.Error()})
		return
	}
	window := "root"
	if out, err := exec.CommandContext(r.Context(), "xdotool", "search", "--onlyvisible", "--name", "^NeoPBX$").Output(); err == nil {
		if ids := strings.Fields(string(out)); len(ids) > 0 {
			window = ids[0]
		}
	}
	file := filepath.Join(dir, in.Name+".png")
	if out, err := exec.CommandContext(r.Context(), "import", "-window", window, file).CombinedOutput(); err != nil {
		fmt.Printf("asterisk_test: desktop-shot %s: %v %s\n", in.Name, err, out)
		writeJSON(w, http.StatusOK, map[string]string{"skipped": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
