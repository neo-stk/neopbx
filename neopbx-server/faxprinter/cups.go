package faxprinter

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// CUPS puts the printer into CUPS (Linux and macOS): one queue per
// account, added and removed by IPP over cupsd's local socket, so the
// secret never shows on a command line. cupsd knows the account from the
// socket (PeerCred) and lets members of its admin group add printers
// without a password. The queue:
//
//   - is named NeoPBX_Fax (Linux's print dialogs show the queue's name),
//     NeoPBX_Fax_<account> when another account has that, and shows as
//     "NeoPBX Fax" where dialogs show the description (macOS);
//   - sends to ipp://fax:<secret>@127.0.0.1:<port>/ipp/print, an address
//     CUPS shows to other accounts without the password;
//   - takes jobs from its account only (requesting-user-name-allowed), is
//     never shared, and keeps jobs while the printer is not running
//     (printer-error-policy retry-job);
//   - holds every job from the moment it is printed
//     (job-hold-until-default indefinite): the printer program releases
//     each when it may take it (gate.go, P149);
//   - has cupsd check who prints (printer-op-policy authenticated, from
//     CUPS's own cupsd.conf): without it cupsd believes the account name a
//     client claims, and another account gets in with lp -U;
//   - gets its driver from the printer itself: cupsd builds it on Linux
//     (ppd-name everywhere); on macOS lpadmin does, from the address
//     without the secret.
type CUPS struct {
	// Socket is cupsd's local socket.
	Socket string
	// Darwin says the system is macOS (its admin prompt and driver).
	Darwin bool
	// Program names this program for the admin step (cups_root.go), asked
	// right before each one; Dir is the account's folder.
	Program func() (string, error)
	Dir     string
	// AuthUser is who the requests speak as, when not the account itself:
	// "root" in the admin step.
	AuthUser string
	// IsAdmin reports whether an account administers the computer (nil:
	// IsSystemAdmin). Any other account gets its queue through the admin step.
	IsAdmin func(string) bool

	added string
}

// The CUPS operations.
const (
	cupsGetPrinters      = 0x4002
	cupsAddModifyPrinter = 0x4003
	cupsDeletePrinter    = 0x4004
)

// CUPSSockets are where cupsd's socket is: Debian, Ubuntu, Fedora; macOS.
var CUPSSockets = []string{"/run/cups/cups.sock", "/var/run/cups/cups.sock", "/private/var/run/cupsd", "/var/run/cupsd"}

// FindCUPSSocket finds cupsd's socket: CUPS_SERVER when it names one, as for CUPS's own tools.
func FindCUPSSocket() string {
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	if s := os.Getenv("CUPS_SERVER"); strings.HasPrefix(s, "/") {
		if exists(s) {
			return s
		}
		return ""
	}
	for _, p := range CUPSSockets {
		if exists(p) {
			return p
		}
	}
	return ""
}

// QueueName is the queue of an account whose plain name another account has: letters, digits and underscores.
func QueueName(account string) string {
	safe := regexp.MustCompile(`[^A-Za-z0-9_]`).ReplaceAllString(account, "_")
	if len(safe) > 100 {
		safe = safe[:100]
	}
	if safe == "" {
		safe = "user"
	}
	return "NeoPBX_Fax_" + safe
}

// CUPSDeviceURI is the address CUPS keeps.
func CUPSDeviceURI(r Registration) string {
	return fmt.Sprintf("ipp://fax:%s@127.0.0.1:%d/ipp/print", r.Secret, r.Port)
}

var cupsRequestID atomic.Int32

type cupsAnswer struct {
	status  uint16
	message string
	groups  [][]Attr
}

func (c *CUPS) post(path string, body []byte, auth string) (*http.Response, []byte, error) {
	// One connection a request, closed after it: an idle one kept open in a
	// client that is thrown away counts against cupsd's clients until its timeout
	client := &http.Client{Timeout: time.Minute, Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", c.Socket)
		},
	}}
	req, err := http.NewRequest(http.MethodPost, "http://localhost"+path, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Content-Type", "application/ipp")
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	var b bytes.Buffer
	_, err = b.ReadFrom(res.Body)
	return res, b.Bytes(), err
}

// request sends one IPP request; when cupsd asks who is there, the answer
// is the account the socket proves (CUPS's PeerCred). CUPS-Get-Printers
// goes without the account's name: cupsd would leave out every queue the
// account may not print to, the other accounts' fax queues among them.
func (c *CUPS) request(path string, op uint16, user string, operation, printer []Attr) (*cupsAnswer, error) {
	if c.AuthUser != "" {
		user = c.AuthUser
	}
	attrs := append([]Attr{aCharset("attributes-charset", "utf-8"), aLang("attributes-natural-language", "en")}, operation...)
	if op != cupsGetPrinters {
		attrs = append(attrs, aName("requesting-user-name", user))
	}
	groups := []Group{{Tag: tagOperation, Attrs: attrs}}
	if len(printer) > 0 {
		groups = append(groups, Group{Tag: tagPrinter, Attrs: printer})
	}
	body := Encode(&Message{Major: 2, Code: op, RequestID: cupsRequestID.Add(1), Groups: groups})
	res, data, err := c.post(path, body, "")
	if err != nil {
		return nil, err
	}
	if res.StatusCode == 401 && strings.Contains(strings.ToLower(res.Header.Get("WWW-Authenticate")), "peercred") {
		res, data, err = c.post(path, body, "PeerCred "+user)
		if err != nil {
			return nil, err
		}
	}
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return &cupsAnswer{status: statusNotAuthorized}, nil
	}
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("cupsd answered HTTP %d", res.StatusCode)
	}
	m, err := Decode(data)
	if err != nil {
		return nil, err
	}
	a := &cupsAnswer{status: m.Code, message: m.Find(tagOperation, "status-message").Str()}
	for _, g := range m.Groups {
		if g.Tag == tagPrinter || g.Tag == tagJob {
			a.groups = append(a.groups, g.Attrs)
		}
	}
	return a, nil
}

// Queue is a fax queue as CUPS shows it, with the accounts it takes jobs from.
type Queue struct {
	Name, Info, DeviceURI string
	Allowed               []string
	// HoldDefault is the queue's job-hold-until-default: "indefinite" for
	// a queue that holds every print until the program takes it (P149)
	HoldDefault string
}

// For reports whether the queue takes jobs from an account.
func (q Queue) For(user string) bool { return slices.Contains(q.Allowed, user) }

var faxDevice = regexp.MustCompile(`^ipp://(?:fax:[A-Za-z0-9_-]+@)?127\.0\.0\.1:([1-9][0-9]{0,4})/ipp/print$`)

func (q Queue) faxPortFor(user string) int {
	if len(q.Allowed) != 1 || !q.For(user) || !safeName.MatchString(q.Name) {
		return 0
	}
	match := faxDevice.FindStringSubmatch(q.DeviceURI)
	if match == nil {
		return 0
	}
	port, err := strconv.ParseUint(match[1], 10, 16)
	if err != nil {
		return 0
	}
	return int(port)
}

// Queues lists the fax queues of every account.
func (c *CUPS) Queues(user string) ([]Queue, error) {
	a, err := c.request("/", cupsGetPrinters, user, []Attr{aKw("requested-attributes", "printer-name", "printer-info", "device-uri", "requesting-user-name-allowed", "job-hold-until-default")}, nil)
	if err != nil {
		return nil, err
	}
	if a.status != statusNotFound {
		if err := c.refusal(a); err != nil {
			return nil, err
		}
	}
	var out []Queue
	for _, g := range a.groups {
		find := func(n string) string {
			for _, x := range g {
				if x.Name == n {
					return x.Str()
				}
			}
			return ""
		}
		q := Queue{Name: find("printer-name"), Info: find("printer-info"), DeviceURI: find("device-uri"), HoldDefault: find("job-hold-until-default")}
		for _, x := range g {
			if x.Name == "requesting-user-name-allowed" {
				for _, v := range x.Values {
					if s, ok := v.(string); ok {
						q.Allowed = append(q.Allowed, s)
					}
				}
			}
		}
		if q.Name == "NeoPBX_Fax" || strings.HasPrefix(q.Name, "NeoPBX_Fax_") {
			out = append(out, q)
		}
	}
	return out, nil
}

func (c *CUPS) refusal(a *cupsAnswer) error {
	switch {
	case a.status <= 0x00ff:
		return nil
	case a.status == 0x0401 || a.status == 0x0402 || a.status == statusNotAuthorized:
		return ErrNeedsAdmin
	}
	if a.message == "" {
		a.message = fmt.Sprintf("IPP status 0x%04x", a.status)
	}
	return fmt.Errorf("faxprinter: %s", a.message)
}

// Pick is NeoPBX_Fax, or NeoPBX_Fax_<account> when another account's
// queue has that name (with a number when that is another's too, as
// accounts a.b and a_b share it): never a name another account's queue has.
func (c *CUPS) Pick(r Registration) string {
	qs, _ := c.Queues(r.User)
	free := func(name string) bool {
		for _, q := range qs {
			if q.Name == name && q.faxPortFor(r.User) == 0 {
				return false
			}
		}
		return true
	}
	if free("NeoPBX_Fax") {
		return "NeoPBX_Fax"
	}
	name := QueueName(r.User)
	for n := 2; !free(name) && n < 100; n++ {
		name = fmt.Sprintf("%s_%d", QueueName(r.User), n)
	}
	return name
}

// Taken reports whether the account's queue name is another account's queue now.
func (c *CUPS) Taken(r Registration) bool {
	if c.Socket == "" {
		return false
	}
	qs, err := c.Queues(r.User)
	if err != nil {
		return false
	}
	for _, q := range qs {
		if q.Name == r.Queue {
			return q.faxPortFor(r.User) == 0
		}
	}
	return false
}

// DisplayName is "NeoPBX Fax", with the account's name when another account has one.
func (c *CUPS) DisplayName(r Registration) string {
	if c.Socket == "" {
		return PrinterName
	}
	qs, _ := c.Queues(r.User)
	for _, q := range qs {
		if q.Name != r.Queue && q.Info == PrinterName {
			return fmt.Sprintf("%s (%s)", PrinterName, r.User)
		}
	}
	return PrinterName
}

// State says whether the account's queue is there with this address.
func (c *CUPS) State(r Registration) (string, error) {
	if c.Socket == "" {
		return "", ErrNoSpooler
	}
	qs, err := c.Queues(r.User)
	if err != nil {
		return "", err
	}
	for _, q := range qs {
		if q.Name == r.Queue && r.Port > 0 && q.faxPortFor(r.User) == r.Port {
			return StateReady, nil
		}
	}
	return StateMissing, nil
}

func (c *CUPS) addModify(r Registration, info string, everywhere bool) error {
	op := []Attr{aURI("printer-uri", "ipp://localhost/printers/"+r.Queue)}
	if everywhere {
		op = append(op, aName("ppd-name", "everywhere"))
	}
	a, err := c.request("/admin/", cupsAddModifyPrinter, r.User, op, []Attr{
		aURI("device-uri", CUPSDeviceURI(r)),
		aText("printer-info", info),
		aText("printer-location", ""),
		aBool("printer-is-accepting-jobs", true),
		aEnum("printer-state", 3),
		aBool("printer-is-shared", false),
		aName("requesting-user-name-allowed", r.User),
		aName("printer-op-policy", "authenticated"),
		aName("printer-error-policy", "retry-job"),
		// Every job is held from the moment it is printed: the printer program releases it once it
		// listens on the queue's port and an app takes it (P149)
		aKw("job-hold-until-default", "indefinite"),
	})
	if err != nil {
		return err
	}
	return c.refusal(a)
}

// Add adds or changes the account's queue: an administrator of the
// computer does it itself, any other account through the admin step
// (AddAsAdmin), which never makes it a CUPS administrator.
func (c *CUPS) Add(r Registration) error {
	if c.Socket == "" {
		return ErrNoSpooler
	}
	if !c.mayAdd(r.User) {
		return ErrNeedsAdmin
	}
	if r.Queue == "" {
		r.Queue = c.Pick(r)
	}
	info := c.DisplayName(r)
	err := c.addModify(r, info, true)
	if err == nil || err == ErrNeedsAdmin || !strings.Contains(err.Error(), "PPD") {
		return err
	}
	// macOS's cupsd does not build a driver from the printer: lpadmin does,
	// from the address without the secret (the printer tells anyone what it
	// is); then the address with the secret goes in over the socket
	out, errOut, code := run("", 2*time.Minute, "/usr/sbin/lpadmin", "-p", r.Queue,
		"-v", fmt.Sprintf("ipp://127.0.0.1:%d/ipp/print", r.Port), "-m", "everywhere")
	if code != 0 {
		msg := strings.TrimSpace(errOut + out)
		if regexp.MustCompile(`(?i)forbidden|not authorized|authenticat`).MatchString(msg) {
			return ErrNeedsAdmin
		}
		return fmt.Errorf("faxprinter: lpadmin: %s", msg)
	}
	return c.addModify(r, info, false)
}

// mayAdd reports whether the account adds and changes its queue itself:
// an administrator of the computer, or the admin step.
func (c *CUPS) mayAdd(user string) bool {
	isAdmin := c.IsAdmin
	if isAdmin == nil {
		isAdmin = IsSystemAdmin
	}
	return c.AuthUser != "" || isAdmin(user)
}

// ownQueue is the account's own fax queue under its name, when CUPS has it.
func (c *CUPS) ownQueue(r Registration) (Queue, bool) {
	if c.Socket == "" || r.Queue == "" {
		return Queue{}, false
	}
	qs, err := c.Queues(r.User)
	if err != nil {
		return Queue{}, false
	}
	for _, q := range qs {
		if q.Name == r.Queue && q.faxPortFor(r.User) != 0 {
			return q, true
		}
	}
	return Queue{}, false
}

// Moved reports the account's queue sending to another port than the
// program's: another program took that port, and the program moved
// (P149a). Only the set-up step points the queue at the new one.
func (c *CUPS) Moved(r Registration) bool {
	q, ok := c.ownQueue(r)
	return ok && q.faxPortFor(r.User) != r.Port
}

// HoldMissing reports the account's queue made before every print was held
// by default (P149a): the set-up step gives it the default.
func (c *CUPS) HoldMissing(r Registration) bool {
	q, ok := c.ownQueue(r)
	return ok && q.HoldDefault != "indefinite"
}

// AddAsAdmin adds the account's queue through the system's admin prompt
// (cups_root.go): an administrator adds it once, with the secret, and the
// account stays out of CUPS's admin group.
func (c *CUPS) AddAsAdmin(r Registration) error {
	if c.Socket == "" {
		return ErrNoSpooler
	}
	if !SecretOK(r.Secret) {
		return errors.New("faxprinter: no secret for the queue")
	}
	queue, err := c.rootStep("add", r.Secret)
	if err != nil {
		return err
	}
	c.added = queue
	return nil
}

// Actual is the queue the admin step named, when it named one.
func (c *CUPS) Actual(Registration) string { return c.added }

// RemoveAsAdmin takes the account's queue out through the system's admin prompt.
func (c *CUPS) RemoveAsAdmin(r Registration) error {
	if c.Socket == "" {
		return ErrNoSpooler
	}
	if r.Queue == "" && c.own(r.User) == "" {
		return nil
	}
	_, err := c.rootStep("remove", "")
	return err
}

// own is the account's queue when its state has lost the name: the one
// that takes jobs from the account alone.
func (c *CUPS) own(user string) string {
	qs, err := c.Queues(user)
	if err != nil {
		return ""
	}
	for _, q := range qs {
		if q.faxPortFor(user) != 0 {
			return q.Name
		}
	}
	return ""
}

// Remove removes the account's queues.
func (c *CUPS) Remove(r Registration) error {
	if c.Socket == "" {
		return ErrNoSpooler
	}
	queues, err := c.Queues(r.User)
	if err != nil {
		return err
	}
	for _, queue := range queues {
		if queue.faxPortFor(r.User) == 0 {
			continue
		}
		answer, err := c.request("/admin/", cupsDeletePrinter, r.User, []Attr{aURI("printer-uri", "ipp://localhost/printers/"+queue.Name)}, nil)
		if err != nil {
			return err
		}
		if answer.status != statusNotFound {
			if err := c.refusal(answer); err != nil {
				return err
			}
		}
	}
	return nil
}

// systemAdminGroups are the groups of a computer's administrators: their
// members manage printers anyway and add their queue themselves.
var systemAdminGroups = []string{"sudo", "wheel", "admin"}

// Waiting counts the account's jobs that wait in its queue, and when the
// oldest was printed: what was printed while the person was signed out or
// the app was closed, which the app offers at the next start and never
// sends by itself.
func (c *CUPS) Waiting(r Registration) (int, time.Time, error) {
	jobs, err := c.waitingJobs(r)
	if err != nil {
		return 0, time.Time{}, err
	}
	return waitingSummary(jobs)
}

func waitingSummary(jobs map[int32]queuedJob) (int, time.Time, error) {
	var oldest time.Time
	for _, job := range jobs {
		if job.created <= 0 {
			return 0, time.Time{}, errors.New("faxprinter: CUPS did not report a job's creation time")
		}
		created := time.Unix(int64(job.created), 0)
		if oldest.IsZero() || created.Before(oldest) {
			oldest = created
		}
	}
	return len(jobs), oldest, nil
}

type queuedJob struct {
	state, created int32
	// holdUntil is the job's job-hold-until: "indefinite" for one held
	// by the queue's default or by the program
	holdUntil string
}

func (c *CUPS) waitingJobs(r Registration) (map[int32]queuedJob, error) {
	if c.Socket == "" || r.Queue == "" {
		return nil, ErrNoSpooler
	}
	a, err := c.request("/", opGetJobs, r.User, []Attr{aURI("printer-uri", "ipp://localhost/printers/"+r.Queue),
		aKw("which-jobs", "not-completed"), aBool("my-jobs", true), aKw("requested-attributes", "job-id", "job-state", "time-at-creation", "job-hold-until")}, nil)
	if err != nil {
		return nil, err
	}
	if err := c.refusal(a); err != nil {
		return nil, err
	}
	jobs := make(map[int32]queuedJob, len(a.groups))
	for _, g := range a.groups {
		var job queuedJob
		var id int32
		for _, at := range g {
			switch at.Name {
			case "job-id":
				id, _ = at.First().(int32)
			case "job-state":
				job.state, _ = at.First().(int32)
			case "time-at-creation":
				job.created, _ = at.First().(int32)
			case "job-hold-until":
				job.holdUntil = at.Str()
			}
		}
		if _, duplicate := jobs[id]; id <= 0 || duplicate {
			return nil, errors.New("faxprinter: CUPS did not identify each waiting job")
		}
		jobs[id] = job
	}
	return jobs, nil
}

func processingJob(jobs map[int32]queuedJob) (int32, time.Time) {
	var processing int32
	var created time.Time
	for id, job := range jobs {
		if job.state == 0 {
			return 0, time.Time{}
		}
		if job.state == jobProcessing {
			if !created.IsZero() || job.created <= 0 {
				return 0, time.Time{}
			}
			processing = id
			created = time.Unix(int64(job.created), 0)
		}
	}
	return processing, created
}

// The job operations the account may do on its own jobs.
const (
	cupsHoldJob    = 0x000c
	cupsReleaseJob = 0x000d
)

// HoldWaiting holds the account's jobs that wait in its queue and are
// not held yet, also one CUPS is sending right now, so CUPS sends none of
// them while the printer program is not there to answer on its port
// (P149). A job held already, for any reason, is left as it is.
func (c *CUPS) HoldWaiting(r Registration) error {
	jobs, err := c.waitingJobs(r)
	if err != nil {
		return err
	}
	var first error
	for id, job := range jobs {
		if job.state != jobPending && job.state != jobProcessing {
			continue
		}
		if err := c.hold(r, id); err != nil && first == nil {
			first = err
		}
	}
	return first
}

func (c *CUPS) hold(r Registration, id int32) error {
	a, err := c.request("/jobs/", cupsHoldJob, r.User, []Attr{aURI("printer-uri", "ipp://localhost/printers/"+r.Queue),
		aInt("job-id", id), aKw("job-hold-until", "indefinite")}, nil)
	if err == nil && a.status != statusNotFound && a.status != statusNotPossible {
		err = c.refusal(a)
	}
	return err
}

// release lets CUPS send one held job to the printer program. A job that
// is gone or no longer held is left alone.
func (c *CUPS) release(r Registration, id int32) error {
	a, err := c.request("/jobs/", cupsReleaseJob, r.User, []Attr{aURI("printer-uri", "ipp://localhost/printers/"+r.Queue), aInt("job-id", id)}, nil)
	if err == nil && a.status != statusNotFound && a.status != statusNotPossible {
		err = c.refusal(a)
	}
	return err
}
