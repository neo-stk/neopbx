//go:build !windows

package faxprinter

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// rootAt is the admin step for an account at the prompt, against the fake
// cupsd as root.
func rootAt(t *testing.T, sock string, name string) (*RootSetup, string) {
	t.Helper()
	me, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "NeoPBX", "fax-printer")
	if err := SaveState(dir, State{Port: 23456 + len(name)}); err != nil {
		t.Fatal(err)
	}
	u := &user.User{Uid: me.Uid, Gid: me.Gid, Username: name, HomeDir: home}
	return &RootSetup{
		Requester: func() (*user.User, error) { return u, nil },
		CUPS:      &CUPS{Socket: sock, AuthUser: "root"},
	}, dir
}

func TestAdminStepUsesTheAccountsQueueNotANameFromState(t *testing.T) {
	cups, socket := startCUPSD(t)
	cups.admins["root"] = true
	add := func(name, saved, want string) {
		t.Helper()
		step, dir := rootAt(t, socket, name)
		if err := SaveState(dir, State{Port: 23456 + len(name), Queue: saved}); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := step.Add(dir, strings.NewReader(testSecret+"\n"), &out); err != nil {
			t.Fatal(err)
		}
		var reply struct{ Queue string }
		if err := json.Unmarshal(out.Bytes(), &reply); err != nil || reply.Queue != want || cups.queues[want]["requesting-user-name-allowed"] != name {
			t.Fatalf("%s with saved queue %q got %s, want %s", name, saved, out.String(), want)
		}
	}
	office := "ipp://127.0.0.1:23456/printers/office"
	cups.queues["NeoPBX_Fax_Archive"] = map[string]string{"requesting-user-name-allowed": "clara", "device-uri": office, "job-hold-until-default": "indefinite"}
	add("clara", "NeoPBX_Fax_Archive", "NeoPBX_Fax")
	if cups.queues["NeoPBX_Fax_Archive"]["device-uri"] != office {
		t.Fatal("setup changed the office printer")
	}
	add("bob", "NeoPBX_Fax_lee", "NeoPBX_Fax_bob")
	add("lee", "", "NeoPBX_Fax_lee")
	delete(cups.queues, "NeoPBX_Fax")
	add("bob", "NeoPBX_Fax_bob", "NeoPBX_Fax_bob")
	if len(cups.queues) != 3 {
		t.Fatalf("setting up again added another queue: %d queues", len(cups.queues))
	}
}

func TestTheAdminStepAddsTheQueueOfTheAccountAtThePromptAndNothingElse(t *testing.T) {
	f, sock := startCUPSD(t)
	f.admins["root"] = true
	clara, claraDir := rootAt(t, sock, "clara")
	var out bytes.Buffer
	if err := clara.Add(claraDir, strings.NewReader(testSecret+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	var said struct{ Queue string }
	_ = json.Unmarshal(out.Bytes(), &said)
	q := f.queues["NeoPBX_Fax"]
	if said.Queue != "NeoPBX_Fax" || q["requesting-user-name-allowed"] != "clara" || q["device-uri"] != "ipp://fax:"+testSecret+"@127.0.0.1:23461/ipp/print" || q["printer-op-policy"] != "authenticated" {
		t.Fatalf("said %q, queue %v", said.Queue, q)
	}
	if !strings.Contains(strings.Join(f.auths, ","), "PeerCred root") {
		t.Fatalf("not as root: %v", f.auths)
	}
	// Bob gets his own queue
	bob, bobDir := rootAt(t, sock, "bob")
	if err := bob.Add(bobDir, strings.NewReader(testSecret+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	if f.queues["NeoPBX_Fax_bob"]["requesting-user-name-allowed"] != "bob" || f.queues["NeoPBX_Fax"]["requesting-user-name-allowed"] != "clara" {
		t.Fatalf("bob: %v, clara: %v", f.queues["NeoPBX_Fax_bob"], f.queues["NeoPBX_Fax"])
	}
	// What the step refuses: no secret, a folder outside the account's home, a link for the state file
	before := len(f.queues)
	if err := clara.Add(claraDir, strings.NewReader("\n"), &out); err == nil {
		t.Error("an empty secret")
	}
	if err := clara.Add(bobDir, strings.NewReader(testSecret+"\n"), &out); err == nil {
		t.Error("another account's folder")
	}
	linked := filepath.Join(filepath.Dir(claraDir), "linked")
	if err := os.MkdirAll(linked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(bobDir, "state.json"), filepath.Join(linked, "state.json")); err != nil {
		t.Fatal(err)
	}
	if err := clara.Add(linked, strings.NewReader(testSecret+"\n"), &out); err == nil {
		t.Error("a state file that is a link")
	}
	if len(f.queues) != before {
		t.Fatalf("a refused step changed the queues: %v", f.queues)
	}
	// A queue name in the account's state file that is not a fax queue's does not lead the step to another
	// queue of the computer: the office printer stays as it is, and the account gets a fax queue of its own
	f.queues["Office"] = map[string]string{"device-uri": "ipp://192.0.2.10/ipp/print", "printer-info": "Office"}
	if err := SaveState(bobDir, State{Port: 23459, Queue: "Office"}); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := bob.Add(bobDir, strings.NewReader(testSecret+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	if f.queues["Office"]["device-uri"] != "ipp://192.0.2.10/ipp/print" || f.queues["Office"]["requesting-user-name-allowed"] != "" || !strings.Contains(out.String(), `"NeoPBX_Fax_bob"`) {
		t.Fatalf("office %v, said %s", f.queues["Office"], out.String())
	}
	delete(f.queues, "Office")
	f.queues["NeoPBX_Fax_bob_2"] = map[string]string{"requesting-user-name-allowed": "bob", "device-uri": "ipp://127.0.0.1:23460/ipp/print", "job-hold-until-default": "indefinite"}
	// Bob's removal takes out his queue and leaves Clara's
	if err := bob.Remove(); err != nil {
		t.Fatal(err)
	}
	if f.queues["NeoPBX_Fax_bob"] != nil || f.queues["NeoPBX_Fax_bob_2"] != nil || f.queues["NeoPBX_Fax"] == nil {
		t.Fatalf("after bob's removal: %v", f.queues)
	}
}

func TestRemovalLeavesOfficeQueuesAlone(t *testing.T) {
	for _, mode := range []string{"ordinary", "administrator"} {
		t.Run(mode, func(t *testing.T) {
			queues, socket := startCUPSD(t)
			queues.admins["root"] = true
			office := map[string]string{
				"Office":             "ipp://127.0.0.1:23456/printers/office",
				"NeoPBX_Fax_Archive": "ipp://127.0.0.1:23456/printers/office",
				"NeoPBX_Fax_Laser":   "ipp://192.0.2.10:23456/ipp/print",
				"NeoPBX_Fax_Other":   "socket://127.0.0.1:23456/ipp/print",
			}
			for name, uri := range office {
				queues.queues[name] = map[string]string{"requesting-user-name-allowed": "clara", "device-uri": uri, "printer-info": "Office laser"}
			}
			for name, port := range map[string]string{"NeoPBX_Fax": "23456", "NeoPBX_Fax_clara": "23457"} {
				queues.queues[name] = map[string]string{"requesting-user-name-allowed": "clara", "device-uri": "ipp://127.0.0.1:" + port + "/ipp/print"}
			}
			if mode == "ordinary" {
				control := Control{Setup: adminsOf(queues, socket), Manage: true, Reg: Registration{User: "clara", Queue: "NeoPBX_Fax_Archive"}}
				if status := control.Apply(false, false); status.State != StateOff {
					t.Fatal(status.State)
				}
			} else {
				step, _ := rootAt(t, socket, "clara")
				if err := step.Remove(); err != nil {
					t.Fatal(err)
				}
			}
			queues.mu.Lock()
			defer queues.mu.Unlock()
			for name, uri := range office {
				if queues.queues[name]["device-uri"] != uri {
					t.Errorf("removed or changed %s", name)
				}
			}
			if queues.queues["NeoPBX_Fax"] != nil || queues.queues["NeoPBX_Fax_clara"] != nil {
				t.Fatal("left a fax queue behind")
			}
		})
	}
}

// macOS's admin prompt has no standard input: the secret comes in a file
// of the account's, read once and gone.
func TestTheAdminStepOnMacOSTakesTheSecretFromTheHandoffFileOnce(t *testing.T) {
	f, sock := startCUPSD(t)
	f.admins["root"] = true
	rs, dir := rootAt(t, sock, "clara")
	rs.Darwin = true
	handoff := filepath.Join(dir, SecretHandoff)
	if err := os.WriteFile(handoff, []byte(testSecret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := rs.Add(dir, strings.NewReader(""), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(handoff); !os.IsNotExist(err) || !strings.Contains(f.queues["NeoPBX_Fax"]["device-uri"], testSecret) {
		t.Fatalf("handoff %v, queue %v", err, f.queues["NeoPBX_Fax"])
	}
}

// The step runs as root and reads files the account wrote. A link the
// account puts in their place, also between a check and the read, must
// not have root read another file: the content of a file that looks like
// a secret would go into the queue's address, where the account's own
// listener receives it.
func TestTheAdminStepReadsNoFileThroughALink(t *testing.T) {
	f, sock := startCUPSD(t)
	f.admins["root"] = true
	rs, dir := rootAt(t, sock, "clara")
	rs.Darwin = true
	// Another file with something that passes for a secret
	other := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(other, []byte(strings.Repeat("k", 40)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, filepath.Join(dir, SecretHandoff)); err != nil {
		t.Fatal(err)
	}
	u, _ := rs.Requester()
	if b, err := readOwn(filepath.Join(dir, SecretHandoff), u); err == nil {
		t.Fatalf("read through a link: %q", b)
	}
	if err := rs.Add(dir, strings.NewReader(""), &bytes.Buffer{}); err == nil || len(f.queues) != 0 {
		t.Fatalf("a hand-off file that is a link: %v, queues %v", err, f.queues)
	}
	// The same for the state file, read without a check on the path before it
	state := filepath.Join(dir, "state.json")
	raw, err := os.ReadFile(state)
	if err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(kept, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(state); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(kept, state); err != nil {
		t.Fatal(err)
	}
	if b, err := readOwn(state, u); err == nil {
		t.Fatalf("read the state through a link: %q", b)
	}
	// A plain file of the account is read; a folder, and a file of another account, are not
	if err := os.Remove(state); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(state, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if b, err := readOwn(state, u); err != nil || string(b) != string(raw) {
		t.Fatalf("the account's own file: %q, %v", b, err)
	}
	if _, err := readOwn(dir, u); err == nil {
		t.Error("a folder")
	}
	stranger := &user.User{Uid: "1", Username: "daemon"}
	if _, err := readOwn(state, stranger); err == nil {
		t.Error("a file of another account")
	}
}

// Root itself is no account the step sets a queue up for.
func TestTheAdminStepRefusesRoot(t *testing.T) {
	f, sock := startCUPSD(t)
	f.admins["root"] = true
	rs, dir := rootAt(t, sock, "clara")
	u, _ := rs.Requester()
	root := *u
	root.Uid = "0"
	rs.Requester = func() (*user.User, error) { return &root, nil }
	if err := rs.Add(dir, strings.NewReader(testSecret+"\n"), &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "not an account") || len(f.queues) != 0 {
		t.Fatalf("root: %v, queues %v", err, f.queues)
	}
}

// A standard account's queue, added by an administrator, stays at its
// sign-out (what it prints waits in CUPS), and turning the printer off
// needs the admin prompt.
func TestAStandardAccountsQueueStaysAtSignOut(t *testing.T) {
	f, sock := startCUPSD(t)
	// Clara is a standard account: cupsd lets her change no queue
	delete(f.admins, "clara")
	f.queues["NeoPBX_Fax"] = map[string]string{"device-uri": "ipp://fax:" + testSecret + "@127.0.0.1:23456/ipp/print", "printer-info": "NeoPBX Fax", "requesting-user-name-allowed": "clara", "job-hold-until-default": "indefinite"}
	c := &Control{Setup: &CUPS{Socket: sock, IsAdmin: func(string) bool { return false }},
		Reg: Registration{User: "clara", Port: 23456, Secret: testSecret, Queue: "NeoPBX_Fax"}, Manage: true}
	if st := c.Apply(true, false); st.State != StateReady {
		t.Fatalf("in: %+v", st)
	}
	if st := c.Leave(false); st.State != StateKept || f.queues["NeoPBX_Fax"] == nil {
		t.Fatalf("sign-out: %+v, queue %v", st, f.queues["NeoPBX_Fax"])
	}
	if st := c.Apply(false, false); st.State != StateStuck {
		t.Fatalf("turned off without the prompt: %+v", st)
	}
	// Adding again without the prompt is the admin step's alone
	c.Reg.Queue = ""
	f.queues = map[string]map[string]string{}
	if st := c.Apply(true, false); st.State != StateNeedsAdmin {
		t.Fatalf("a standard account added a queue itself: %+v", st)
	}
}

// Prints wait in the queue when the person signs out: the queue stays,
// also for an account that may take it out, and they are offered at the
// next sign-in. An empty one goes as before.
func TestAQueueWithWaitingPrintsStaysAtSignOutForAnyAccount(t *testing.T) {
	f, sock := startCUPSD(t)
	// Clara may manage printers (lpadmin, a Mac administrator)
	f.admins["clara"] = true
	c := &Control{Setup: adminsOf(f, sock), Reg: Registration{User: "clara", Port: 23456, Secret: testSecret}, Manage: true}
	if st := c.Apply(true, false); st.State != StateReady {
		t.Fatalf("in: %+v", st)
	}
	queue := c.Reg.Queue
	// Every print is held from the moment it is made (P149)
	if got := f.queues[queue]["job-hold-until-default"]; got != "indefinite" {
		t.Fatalf("the queue holds no print by default: %q", got)
	}
	f.jobs = map[string][]int32{queue: {1796900000, 1796800000}}
	if st := c.Leave(false); st.State != StateKept || f.queues[queue] == nil {
		t.Fatalf("sign-out with two prints waiting: %+v, queue %v", st, f.queues[queue])
	}
	if st := c.Apply(true, false); st.State != StateReady || st.Waiting == nil || st.Waiting.Count != 2 {
		t.Fatalf("back: %+v", st)
	}
	f.jobs = nil
	if st := c.Leave(false); st.State != StateOff || f.queues[queue] != nil {
		t.Fatalf("sign-out with nothing waiting: %+v, queue %v", st, f.queues[queue])
	}
}

// A queue whose waiting prints cannot be read is not kept for them: it
// goes at sign-out as before (on Windows a printer still being deleted).
func TestAQueueThatCannotBeReadGoesAtSignOut(t *testing.T) {
	f, sock := startCUPSD(t)
	f.admins["clara"] = true
	c := &Control{Setup: adminsOf(f, sock), Reg: Registration{User: "clara", Port: 23456, Secret: testSecret}, Manage: true}
	if st := c.Apply(true, false); st.State != StateReady {
		t.Fatalf("in: %+v", st)
	}
	queue := c.Reg.Queue
	f.mu.Lock()
	f.before = func(operation uint16) int {
		if operation == opGetJobs {
			return http.StatusInternalServerError
		}
		return 0
	}
	f.mu.Unlock()
	if st := c.Leave(false); st.State != StateOff || f.queues[queue] != nil {
		t.Fatalf("sign-out with an unreadable queue: %+v, queue %v", st, f.queues[queue])
	}
}

// Another program took the queue's port, and the program moved to another
// (P149): a standard account learns that only the set-up step with the
// admin prompt points the queue there, and its queue and prints stay at
// sign-out. An account that may manage printers points it there itself.
// The program knows it from CUPS's queue, not from its own start, so a later
// session that starts on the new port says the same (P149a).
func TestAMovedPortIsSaidAndItsQueueKept(t *testing.T) {
	f, sock := startCUPSD(t)
	delete(f.admins, "clara")
	f.queues["NeoPBX_Fax"] = map[string]string{"device-uri": "ipp://fax:" + testSecret + "@127.0.0.1:23456/ipp/print", "printer-info": "NeoPBX Fax", "requesting-user-name-allowed": "clara", "job-hold-until-default": "indefinite"}
	c := &Control{Setup: &CUPS{Socket: sock, IsAdmin: func(string) bool { return false }},
		Reg: Registration{User: "clara", Port: 34567, Secret: testSecret, Queue: "NeoPBX_Fax"}, Manage: true}
	if st := c.Apply(true, false); st.State != StatePortTaken {
		t.Fatalf("in: %+v", st)
	}
	f.jobs = map[string][]int32{"NeoPBX_Fax": {1796900000}}
	if st := c.Leave(false); st.State != StateKept || f.queues["NeoPBX_Fax"] == nil {
		t.Fatalf("sign-out with a print waiting: %+v, queue %v", st, f.queues["NeoPBX_Fax"])
	}
	f.admins["clara"] = true
	c.Setup = adminsOf(f, sock)
	if st := c.Apply(true, false); st.State != StateReady || !strings.Contains(f.queues["NeoPBX_Fax"]["device-uri"], ":34567/") {
		t.Fatalf("an account that manages printers: %+v, %v", st, f.queues["NeoPBX_Fax"])
	}
}

// A queue made before every print was held by default (P149a): an account
// that may manage printers gives it the default at once; a standard account
// learns that the printer needs setting up again, and its queue and prints
// stay at sign-out.
func TestAQueueFromBeforeTheHoldDefaultIsSetUpAgain(t *testing.T) {
	f, sock := startCUPSD(t)
	delete(f.admins, "clara")
	f.queues["NeoPBX_Fax"] = map[string]string{"device-uri": "ipp://fax:" + testSecret + "@127.0.0.1:23456/ipp/print", "printer-info": "NeoPBX Fax", "requesting-user-name-allowed": "clara"}
	c := &Control{Setup: &CUPS{Socket: sock, IsAdmin: func(string) bool { return false }},
		Reg: Registration{User: "clara", Port: 23456, Secret: testSecret, Queue: "NeoPBX_Fax"}, Manage: true}
	if st := c.Apply(true, false); st.State != StateSetUpAgain {
		t.Fatalf("a standard account: %+v", st)
	}
	f.jobs = map[string][]int32{"NeoPBX_Fax": {1796900000}}
	if st := c.Leave(false); st.State != StateKept || f.queues["NeoPBX_Fax"] == nil {
		t.Fatalf("sign-out with a print waiting: %+v", st)
	}
	f.jobs = nil
	f.admins["clara"] = true
	c.Setup = adminsOf(f, sock)
	if st := c.Apply(true, false); st.State != StateReady || f.queues["NeoPBX_Fax"]["job-hold-until-default"] != "indefinite" {
		t.Fatalf("an account that manages printers: %+v, %v", st, f.queues["NeoPBX_Fax"])
	}
}

// After a program that ended without its cleanup (a crash, a kill), the
// queue gets a new secret at the next set-up where the account may change
// it itself (P149a); a standard account's queue keeps its secret.
func TestAnUncleanEndGivesTheQueueANewSecretWhereTheAccountMay(t *testing.T) {
	const fresh = "a-new-secret-after-the-unclean-end-0123456789"
	for _, admin := range []bool{true, false} {
		f, sock := startCUPSD(t)
		if !admin {
			delete(f.admins, "clara")
		}
		f.queues["NeoPBX_Fax"] = map[string]string{"device-uri": "ipp://fax:" + testSecret + "@127.0.0.1:23456/ipp/print", "printer-info": "NeoPBX Fax", "requesting-user-name-allowed": "clara", "job-hold-until-default": "indefinite"}
		var served []string
		c := &Control{Setup: adminsOf(f, sock), Reg: Registration{User: "clara", Port: 23456, Secret: testSecret, Queue: "NeoPBX_Fax"}, Manage: true,
			Rotate: true, Fresh: func() string { return fresh }, SetSecret: func(s string) { served = append(served, s) }}
		if st := c.Apply(true, false); st.State != StateReady {
			t.Fatalf("admin %v: %+v", admin, st)
		}
		uri := f.queues["NeoPBX_Fax"]["device-uri"]
		if admin != strings.Contains(uri, fresh) || admin != slices.Contains(served, fresh) {
			t.Fatalf("admin %v: the queue sends to %s, the program serves %v", admin, uri, served)
		}
		// Once: the next look keeps the secret
		served = nil
		if st := c.Apply(true, false); st.State != StateReady || len(served) != 0 {
			t.Fatalf("admin %v, next look: %+v, %v", admin, st, served)
		}
	}
}
