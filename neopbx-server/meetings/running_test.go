package meetings

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mp4 is a finished MP4 file as far as its boxes go, or one Egress still
// writes.
func mp4(finished bool) []byte {
	box := func(kind, content string) []byte {
		b := binary.BigEndian.AppendUint32(nil, uint32(8+len(content)))
		return append(append(b, kind...), content...)
	}
	out := append(box("ftyp", "isom"), box("mdat", "sound and pictures")...)
	if finished {
		return append(out, box("moov", "their list")...)
	}
	return out[:len(out)-4]
}

// runningWorld is a live meeting whose recordings Egress writes, with a drive
// that can go and come back.
type runningWorld struct {
	*world
	m       *Meeting
	anna    Viewer
	dir     string // where the drive is mounted
	covered int
}

func newRunningWorld(t *testing.T) *runningWorld {
	w := newWorld(t)
	w.svc.dataDir, w.svc.settings.ConfigDir = t.TempDir(), t.TempDir()
	r := &runningWorld{world: w, anna: w.person("anna", w.department("Sales"), "user"), dir: w.svc.RecordingsDir()}
	r.m = w.instant(r.anna, Input{})
	w.join(r.m, "Anna", &r.anna, "")
	r.m, _ = Get(w.ctx, w.db, r.m.id)
	return r
}

func (w *runningWorld) start() *Recording {
	w.t.Helper()
	r, err := w.svc.StartRecording(w.ctx, w.m, actor(w.anna), "Anna")
	if err != nil {
		w.t.Fatal(err)
	}
	w.now = w.now.Add(time.Minute)
	return r
}

// egress is Egress, which opened its file where the server told it to when the
// recording began and writes there whatever is mounted by now.
func (w *runningWorld) egress(r *Recording) *os.File {
	w.t.Helper()
	calls := w.sfu.Calls("StartRoomCompositeEgress")
	f, err := os.Create(calls[len(calls)-1].Body["file_outputs"].([]any)[0].(map[string]any)["filepath"].(string))
	if err != nil {
		w.t.Fatal(err)
	}
	return f
}

func (w *runningWorld) end(r *Recording, f *os.File) {
	w.t.Helper()
	size := 0
	if f != nil {
		size, _ = f.Write(mp4(true))
		f.Close()
	}
	if err := w.svc.HandleEvent(w.ctx, &Event{Event: "egress_ended", EgressInfo: &EgressInfo{EgressID: r.egressID, Status: "EGRESS_COMPLETE",
		FileResults: []struct {
			Filename string      `json:"filename"`
			Size     json.Number `json:"size"`
			Duration json.Number `json:"duration"`
		}{{Filename: r.file, Size: json.Number(idText(int64(size))), Duration: "1000000000"}}}}); err != nil {
		w.t.Fatal(err)
	}
}

func (w *runningWorld) goes() {
	w.t.Helper()
	if err := errors.Join(os.Rename(w.dir, w.dir+"-drive"), os.Mkdir(w.dir, 0o750)); err != nil {
		w.t.Fatal(err)
	}
}

// back mounts the drive over what is in the folder by now.
func (w *runningWorld) back() {
	w.t.Helper()
	w.covered++
	if err := errors.Join(os.Rename(w.dir, w.dir+"-covered"+idText(int64(w.covered))), os.Rename(w.dir+"-drive", w.dir)); err != nil {
		w.t.Fatal(err)
	}
}

// job is what runs every minute.
func (w *runningWorld) job() {
	w.t.Helper()
	if err := w.svc.WatchRunning(w.ctx); err != nil {
		w.t.Fatal(err)
	}
	if _, err := w.svc.FailStuckRecordings(w.ctx, 0); err != nil {
		w.t.Fatal(err)
	}
	if _, err := w.svc.KeepWaiting(w.ctx); err != nil {
		w.t.Fatal(err)
	}
}

func (w *runningWorld) is(r *Recording, when, state, text, folder string) {
	w.t.Helper()
	got, err := GetRecording(w.ctx, w.db, r.id)
	if err != nil {
		w.t.Fatal(err)
	}
	if got.State != state || got.Error != text {
		w.t.Errorf("%s: it is %s %q, want %s %q", when, got.State, got.Error, state, text)
	}
	if folder == "" {
		return
	}
	path, err := w.svc.RecordingPath(got)
	if err != nil {
		w.t.Errorf("%s: %v", when, err)
		return
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != string(mp4(true)) || filepath.Dir(path) != folder {
		w.t.Errorf("%s: %s has %d bytes, %v, want it in %s", when, path, len(raw), err, folder)
	}
}

// A recording that runs while its drive comes back or goes is found and plays,
// and is on the drive in the end (#2925).
func TestAMeetingRecordingIsKeptWhileItsDriveComesBackOrGoes(t *testing.T) {
	w := newRunningWorld(t)
	first := w.start()
	w.end(first, w.egress(first))
	w.job()
	if _, err := w.svc.ExpireRecordings(w.ctx); err != nil { // marks the folder
		t.Fatal(err)
	}

	w.goes()
	began := w.start()
	f := w.egress(began)
	w.job()
	w.back()
	w.job()
	w.end(began, f)
	w.job()
	w.is(began, "began while the drive was away, ended once it was back", RecordingDone, "", w.dir)

	running := w.start()
	f = w.egress(running)
	w.goes()
	w.job()
	w.end(running, f)
	w.job()
	w.is(running, "ended while the drive is away", RecordingDone, "", filepath.Join(w.svc.dataDir, WaitingDir))
	w.back()
	w.job()
	w.is(running, "once the drive is back", RecordingDone, "", w.dir)
	w.is(first, "from before", RecordingDone, "", w.dir)
	if n := len(w.svc.folders); n != 0 {
		t.Errorf("%d folders stay open", n)
	}
	if had, err := w.svc.Trouble(w.ctx); had != (Troubles{}) || err != nil {
		t.Errorf("%+v, %v", had, err)
	}
}

// restart is a new server on the same data: it has no folder open.
func (w *runningWorld) restart() {
	w.t.Helper()
	for id := range w.svc.folders {
		w.svc.closeFolder(id)
	}
	w.svc.settled = nil
}

// A recording that starts while its drive is away has its file also when the
// server was restarted meanwhile, whether the drive is back before the server
// is or after it, and before the recording ends or after (#2949).
func TestAMeetingRecordingIsFoundAfterARestartWhileItsDriveWasAway(t *testing.T) {
	for name, order := range map[string]string{
		"back before the server, then it ends": "back restart job end",
		"back after the server, then it ends":  "restart job back job end",
		"it ends, then the drive is back":      "restart job end job back",
		"it ends while the server is off":      "write back restart job wait",
	} {
		t.Run(name, func(t *testing.T) {
			w := newRunningWorld(t)
			first := w.start()
			w.end(first, w.egress(first))
			w.job()
			if _, err := w.svc.ExpireRecordings(w.ctx); err != nil { // marks the folder
				t.Fatal(err)
			}
			w.goes()
			r := w.start()
			f := w.egress(r)
			for _, step := range strings.Fields(order) {
				switch step {
				case "back":
					w.back()
				case "restart":
					w.restart()
				case "job":
					w.job()
				case "end":
					w.end(r, f)
				case "write":
					if _, err := f.Write(mp4(true)); err != nil {
						t.Fatal(err)
					}
				case "wait":
					if err := w.svc.StopRecording(w.ctx, w.m, actor(w.anna)); err != nil {
						t.Fatal(err)
					}
					w.now = w.now.Add(recordingStopTimeout + time.Minute)
				}
			}
			w.job()
			w.is(r, "in the end", RecordingDone, "", w.dir)
			if left, _ := filepath.Glob(filepath.Join(w.svc.settings.ConfigDir, AwayDir, "*")); len(left) != 0 {
				t.Errorf("%v is left", left)
			}
			if err := w.svc.DeleteRecording(w.ctx, w.get(r), actor(w.anna)); err != nil {
				t.Error(err)
			}
		})
	}
}

func (w *runningWorld) get(r *Recording) *Recording {
	w.t.Helper()
	got, err := GetRecording(w.ctx, w.db, r.id)
	if err != nil {
		w.t.Fatal(err)
	}
	return got
}

// A recording whose file is nowhere says so, but not while its drive is away,
// and is as before once the file turns up.
func TestAMeetingRecordingWithoutAFileSaysSo(t *testing.T) {
	w := newRunningWorld(t)
	first := w.start()
	w.end(first, w.egress(first))
	w.job()
	if _, err := w.svc.ExpireRecordings(w.ctx); err != nil {
		t.Fatal(err)
	}
	lost := w.start()
	w.goes()
	w.end(lost, nil)
	w.job()
	w.is(lost, "while the drive is away", RecordingDone, "", "")
	w.back()
	w.job()
	w.is(lost, "with the drive there", RecordingFailed, ErrorNoFile, "")
	if had, err := w.svc.Trouble(w.ctx); had != (Troubles{Lost: 1}) || err != nil {
		t.Errorf("%+v, %v, want one lost", had, err)
	}
	if err := os.WriteFile(filepath.Join(w.dir, lost.file), mp4(true), 0o600); err != nil {
		t.Fatal(err)
	}
	w.job()
	w.is(lost, "once its file is there", RecordingDone, "", w.dir)
}

// A recording on the server's own disk ends before that is full, plays up to
// there and says why, and none starts then. One on a drive of its own goes on.
func TestAMeetingRecordingEndsBeforeTheServersDiskIsFull(t *testing.T) {
	w := newRunningWorld(t)
	defer func(f func(a, b string) bool) { sameDisk = f }(sameDisk)
	own := false
	sameDisk = func(string, string) bool { return own }
	r := w.start()
	f := w.egress(r)
	w.job()
	full := func(_ context.Context, more int64) bool { return more >= diskReserve }
	w.svc.diskFull = full
	w.job()
	if n := len(w.sfu.Calls("StopEgress")); n != 0 {
		t.Errorf("one on a drive of its own was ended")
	}
	own = true
	w.job()
	if n := len(w.sfu.Calls("StopEgress")); n != 1 {
		t.Fatalf("Egress was told to stop %d times", n)
	}
	w.end(r, f)
	w.job()
	w.is(r, "ended by the server", RecordingDone, ErrorDiskFull, w.dir)
	if had, err := w.svc.Trouble(w.ctx); had != (Troubles{Cut: 1}) || err != nil {
		t.Errorf("%+v, %v, want one cut", had, err)
	}
	if _, err := w.svc.StartRecording(w.ctx, w.m, actor(w.anna), "Anna"); !errors.Is(err, ErrNoRoom) {
		t.Errorf("one starts on a full disk: %v", err)
	}
	w.svc.diskFull = nil
	w.end(w.start(), nil)
}

// A recording whose end nobody told the server of, as while it was restarted,
// is done when its file is whole, and failed when Egress never finished it.
func TestAMeetingRecordingWhoseEndTheServerMissed(t *testing.T) {
	w := newRunningWorld(t)
	for _, whole := range []bool{true, false} {
		r := w.start()
		if err := os.WriteFile(filepath.Join(w.dir, r.file), mp4(whole), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := w.svc.StopRecording(w.ctx, w.m, actor(w.anna)); err != nil {
			t.Fatal(err)
		}
		w.now = w.now.Add(recordingStopTimeout + time.Minute)
		w.job()
		if whole {
			w.is(r, "with a whole file", RecordingDone, "", w.dir)
		} else {
			w.is(r, "with half a file", RecordingFailed, errorTimeout, "")
		}
	}
}

// fail is Egress, which gives a recording up.
func (w *runningWorld) fail(r *Recording, status, says string) {
	w.t.Helper()
	if err := w.svc.HandleEvent(w.ctx, &Event{Event: "egress_ended", EgressInfo: &EgressInfo{EgressID: r.egressID, Status: status, Error: says}}); err != nil {
		w.t.Fatal(err)
	}
}

// told counts how often the meeting was told to look at its recording.
func (w *runningWorld) told() int {
	n := 0
	for _, c := range w.sfu.Calls("SendData") {
		data, _ := base64.StdEncoding.DecodeString(fmt.Sprint(c.Body["data"]))
		if strings.Contains(string(data), `"`+UpdateRecording+`"`) {
			n++
		}
	}
	return n
}

// When Egress cannot write a recording, its meeting is told once, with the
// reason as far as the server knows it, and Admin home counts it (#2962).
func TestAMeetingIsToldThatEgressDidNotWriteItsRecording(t *testing.T) {
	const denied = "open /recordings/meeting.mp4: permission denied"
	for _, c := range []struct {
		name, says string
		away, full bool
		row, why   string
	}{
		{"not writable", denied, false, false, ErrorNotWritable, ErrorNotWritable},
		{"GStreamer does not open it", `Could not open file "/recordings/meeting.mp4" for writing.`, false, false, ErrorNotWritable, ErrorNotWritable},
		{"disk full", "write /recordings/meeting.mp4: no space left on device", false, false, ErrorDiskFull, ErrorDiskFull},
		{"GStreamer does not write on", "Error while writing to file", false, true, ErrorDiskFull, ErrorDiskFull},
		{"drive away", denied, true, false, ErrorDriveAway, ErrorDriveAway},
		{"something else", "chrome crashed", true, true, "chrome crashed", ReasonUnknown},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newRunningWorld(t)
			first := w.start()
			w.end(first, w.egress(first))
			w.job()
			if _, err := w.svc.ExpireRecordings(w.ctx); err != nil { // marks the folder
				t.Fatal(err)
			}
			if c.away {
				w.goes()
			}
			r := w.start()
			if c.full {
				w.svc.diskFull = func(context.Context, int64) bool { return true }
			}
			before := w.told()
			w.fail(r, "EGRESS_FAILED", c.says)
			w.fail(r, "EGRESS_FAILED", c.says)
			w.is(r, c.name, RecordingFailed, c.row, "")
			if n := w.told() - before; n != 1 {
				t.Errorf("the meeting was told %d times", n)
			}
			if why, err := RecordingProblem(w.ctx, w.db, w.m); why != c.why || err != nil {
				t.Errorf("who runs the meeting reads %q, %v, want %q", why, err, c.why)
			}
			if had, err := w.svc.Trouble(w.ctx); had != (Troubles{Failed: 1, Why: c.why}) || err != nil {
				t.Errorf("Admin home has %+v, %v", had, err)
			}
			w.svc.diskFull = nil
			w.start()
			if why, err := RecordingProblem(w.ctx, w.db, w.m); why != "" || err != nil {
				t.Errorf("with a new recording it still reads %q, %v", why, err)
			}
		})
	}
}

// A recording somebody stopped before Egress began, and one of an earlier
// session, are no problem of the meeting; one Egress never began is.
func TestWhatIsNoProblemOfAMeetingsRecording(t *testing.T) {
	w := newRunningWorld(t)
	problem := func(want string) {
		t.Helper()
		if why, err := RecordingProblem(w.ctx, w.db, w.m); why != want || err != nil {
			t.Errorf("it reads %q, %v, want %q", why, err, want)
		}
	}
	r := w.start()
	if err := w.svc.StopRecording(w.ctx, w.m, actor(w.anna)); err != nil {
		t.Fatal(err)
	}
	w.fail(r, "EGRESS_ABORTED", "Stop called before pipeline could start")
	problem("")
	if had, err := w.svc.Trouble(w.ctx); had != (Troubles{}) || err != nil {
		t.Errorf("Admin home has %+v, %v", had, err)
	}

	w.start()
	before := w.told()
	w.now = w.now.Add(recordingStartTimeout)
	w.job()
	problem(ReasonUnknown)
	if n := w.told() - before; n != 1 {
		t.Errorf("the meeting was told %d times", n)
	}
	w.m.session++
	problem("")
}
