package contract

import (
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Suite is the state of one run: the server it talks to, the browsers of
// the roles, the goldens and the report.
type Suite struct {
	Settings *Settings
	Client   *Client
	Report   *Report
	Spec     *Spec

	sessions map[Role]*Session
	goldens  map[string]*Golden
	// recent holds the last requests, to name suspects when the server
	// stops answering.
	recent []string
}

var (
	suiteOnce sync.Once
	suite     *Suite
	suiteErr  error
)

// Main runs the tests of a test binary and prints the suite's summary after
// them. Call it from TestMain:
//
//	func TestMain(m *testing.M) { os.Exit(contract.Main(m)) }
func Main(m *testing.M) int {
	code := m.Run()
	if suite != nil {
		suite.Report.Print(os.Stdout)
	}
	return code
}

// suiteFor returns the run's suite, set up from the environment on first
// use. A test that needs a server stops here when the settings are wrong.
func suiteFor(t *testing.T) *Suite {
	t.Helper()
	suiteOnce.Do(func() {
		settings, err := LoadSettings(os.Getenv)
		if err != nil {
			suiteErr = err
			return
		}
		client, err := NewClient(settings)
		if err != nil {
			suiteErr = err
			return
		}
		spec, err := ServerSpec()
		if err != nil {
			suiteErr = err
			return
		}
		suite = &Suite{
			Settings: settings,
			Client:   client,
			Report:   newReport(settings),
			Spec:     spec,
			sessions: map[Role]*Session{},
			goldens:  map[string]*Golden{},
		}
		suite.Report.redact = client.secrets.mask
	})
	if suiteErr != nil {
		t.Fatalf("contract suite: %v", suiteErr)
	}
	return suite
}

// slot is one golden in the making or under comparison: a matrix route or
// a case, with the answers of the roles of this run.
type slot struct {
	// layer is "matrix" or "cases"; group and name give the file.
	layer, group, name string
	rec                recording
}

func (sl *slot) file(dir string) string {
	return goldenFile(dir, sl.layer, sl.group, sl.name)
}

// goldenName is the golden's name under the golden folder without ".json",
// as CONTRACT_REWRITE matches it: "cases/users/list".
func (sl *slot) goldenName() string {
	return sl.layer + "/" + safeName(sl.group) + "/" + safeName(sl.name)
}

func newSlot(layer, group, name, id string, request RequestInfo) *slot {
	return &slot{layer: layer, group: group, name: name, rec: recording{ID: id, Request: request, Answers: map[Role]Answer{}}}
}

// judge takes the answer a role got for a slot, with the placeholders in.
// Comparing, it fails the test with the differences from the golden.
// Recording, it keeps the answer for flush.
func (s *Suite) judge(t *testing.T, sl *slot, role Role, answer Answer) {
	t.Helper()
	tally := sl.layer + "/" + sl.group
	if answer.Failed != "" {
		s.Report.finding("%s as %s: no answer (%s)", sl.rec.ID, role, answer.Failed)
	}
	if s.Settings.writes(sl.goldenName()) {
		sl.rec.Answers[role] = answer
		s.Report.count(tally, true)
		return
	}
	var lines []string
	file := sl.file(s.Settings.GoldenDir)
	golden, err := s.golden(file)
	switch {
	case err != nil && isNotExist(err):
		lines = append(lines, "there is no golden for it: record it (docs/contract-tests.md)")
	case err != nil:
		lines = append(lines, err.Error())
	default:
		want, ok := golden.For(role)
		if !ok {
			lines = append(lines, fmt.Sprintf("the golden has no answer for role %s: record it again", role))
			break
		}
		want = withHandMarks(want, sl.rec.Volatile, sl.rec.VolatileHeaders)
		for _, diff := range CompareAnswers(want, answer) {
			lines = append(lines, diff.String())
		}
	}
	s.Report.count(tally, len(lines) == 0)
	if len(lines) > 0 {
		t.Errorf("%s", s.redact(formatMismatch(sl.rec.ID, role, file, lines)))
	}
}

// checkSchema holds an answer against openapi.json and fails the test
// with what departs from it.
func (s *Suite) checkSchema(t *testing.T, method, urlPath string, answer Answer) {
	t.Helper()
	if answer.raw == nil {
		return
	}
	check := AnswerCheck{
		Method: method, Path: urlPath, Status: answer.raw.status,
		HasHeader: func(name string) bool { return answer.raw.header.Get(name) != "" },
	}
	if len(answer.raw.body) > 0 || answer.raw.undecoded {
		check.MediaType = mediaTypeOf(answer.raw.header.Get("Content-Type"))
	}
	if isJSONType(check.MediaType) {
		if value, err := decodeJSON(answer.raw.body); err == nil {
			check.Body, check.HasBody = value, true
		}
	}
	_, problems := s.Spec.CheckAnswer(check)
	s.Report.schema(len(problems) == 0)
	if len(problems) > 0 {
		t.Errorf("%s %s answers what openapi.json does not describe:\n    %s", method, urlPath, s.redact(strings.Join(problems, "\n    ")))
	}
}

// checkRequestBody holds the JSON body of a case against the operation's
// request schema. A case with BadBody must send a body that does not
// follow it.
func (s *Suite) checkRequestBody(t *testing.T, c *Case, r Request, body any) {
	t.Helper()
	if c.Body == nil {
		return
	}
	urlPath, _, _ := strings.Cut(r.Path, "?")
	problems := s.Spec.CheckRequestBody(c.Method, urlPath, body)
	switch {
	case c.BadBody == "" && len(problems) > 0:
		t.Errorf("the case's body does not follow openapi.json (set BadBody if that is the point):\n    %s", s.redact(strings.Join(problems, "\n    ")))
	case c.BadBody != "" && len(problems) == 0:
		t.Errorf("the case's BadBody says %q, but the body follows openapi.json's request schema", c.BadBody)
	}
}

// redact puts the placeholders of the run's secrets in place of their
// values in a message.
func (s *Suite) redact(text string) string {
	return s.Client.secrets.mask(text)
}

// maxDiffLines is how many differences one answer prints.
const maxDiffLines = 30

// formatMismatch is the text of a failed comparison: what was asked, as
// whom, where the golden is, and each difference on its own line.
func formatMismatch(id string, role Role, file string, lines []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s as %s differs from %s", id, role, filepath.ToSlash(file))
	for i, line := range lines {
		if i == maxDiffLines {
			fmt.Fprintf(&b, "\n    ... and %d more", len(lines)-i)
			break
		}
		b.WriteString("\n    " + line)
	}
	return b.String()
}

func (s *Suite) golden(file string) (*Golden, error) {
	if g, ok := s.goldens[file]; ok {
		return g, nil
	}
	g, err := LoadGolden(file)
	if err != nil {
		return nil, err
	}
	s.goldens[file] = g
	return g, nil
}

// flush writes the goldens of the slots a recording wrote answers for.
func (s *Suite) flush(t testing.TB, slots []*slot) {
	t.Helper()
	for _, sl := range slots {
		if len(sl.rec.Answers) == 0 {
			continue
		}
		file := sl.file(s.Settings.GoldenDir)
		golden, err := sl.rec.build()
		if err != nil {
			t.Errorf("%s: %v", sl.rec.ID, err)
			continue
		}
		data, err := golden.encode()
		if err != nil {
			t.Errorf("encode golden %s: %v", file, err)
			continue
		}
		if names := s.Client.secrets.foundIn(data); len(names) > 0 {
			s.Report.finding("%s: not written, the golden would hold the value of the secret %s", sl.rec.ID, strings.Join(names, ", "))
			t.Errorf("%s is not recorded: the golden would hold the value of the secret %s (the masking did not reach it); %s is left as it was",
				sl.rec.ID, strings.Join(names, ", "), filepath.ToSlash(file))
			continue
		}
		if err := writeGolden(file, data); err != nil {
			t.Errorf("%v", err)
			continue
		}
		s.Report.files++
	}
}

// prune ends a recording of a layer that writes every golden: it removes
// the golden files below dir that no route or case stands for any more,
// and the folders that leaves empty. keep holds the files of the routes
// and cases that exist.
func (s *Suite) prune(t *testing.T, dir string, keep map[string]bool) {
	t.Helper()
	if !s.Settings.Record || s.Settings.Rewrite != nil {
		return
	}
	var folders []string
	err := filepath.WalkDir(dir, func(p string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil && isNotExist(err):
			return nil
		case err != nil:
			return err
		case entry.IsDir():
			if p != dir {
				folders = append(folders, p)
			}
			return nil
		case !strings.HasSuffix(p, ".json") || keep[filepath.Clean(p)]:
			return nil
		}
		if err := os.Remove(p); err != nil {
			return err
		}
		s.Report.removed++
		return nil
	})
	if err != nil {
		t.Errorf("tidy the goldens below %s: %v", filepath.ToSlash(dir), err)
	}
	for i := len(folders) - 1; i >= 0; i-- {
		// Remove fails on a folder that still holds a file, and that is the point
		_ = os.Remove(folders[i])
	}
}

// session returns the browser of a role, signed in. A browser from earlier
// in the run is used again while the server still accepts its session.
func (s *Suite) session(t *testing.T, role Role) *Session {
	t.Helper()
	if sess, ok := s.sessions[role]; ok {
		if !sess.SignedIn() || sess.Alive() {
			return sess
		}
	}
	sess, _ := s.freshSession(t, role)
	return sess
}

// freshSession signs a role in again, replacing its browser, and returns
// the browser and the answer of the sign-in request (nil for SignedOut).
func (s *Suite) freshSession(t *testing.T, role Role) (*Session, *Answer) {
	t.Helper()
	sess := s.Client.NewSession(role)
	answer, err := sess.SignIn()
	if err != nil {
		t.Fatalf("%v", err)
	}
	s.sessions[role] = sess
	return sess, answer
}

// stepUpPath is where a browser proves its password again.
const stepUpPath = "/api/auth/step-up"

// startSessions signs every role in and picks English, so the accounts have
// a last sign-in and a language whichever groups ran before.
func (s *Suite) startSessions(t *testing.T) {
	t.Helper()
	for _, role := range AllRoles {
		sess := s.session(t, role)
		if role == SignedOut {
			continue
		}
		a := sess.Do(Request{Method: http.MethodPut, Path: "/api/console/language", Body: []byte(`{"code":"en"}`), ContentType: "application/json"})
		if a.Status != http.StatusOK {
			t.Fatalf("set the language of %s: status %d %s", role, a.Status, a.Failed)
		}
	}
}

// dropStepUps ends a group: a browser that proved its password in it is
// not used again, so no later group leans on that step-up.
func (s *Suite) dropStepUps() {
	for role, sess := range s.sessions {
		if sess.steppedUp {
			delete(s.sessions, role)
		}
	}
}

// reset puts the server back to its seed with the command of
// CONTRACT_RESET. Every session is gone after it.
func (s *Suite) reset(t *testing.T) {
	t.Helper()
	// The command is the one of whoever runs the suite, as CONTRACT_URL is
	out, err := exec.Command(s.Settings.Reset[0], s.Settings.Reset[1:]...).CombinedOutput() //nolint:gosec // see above
	if err != nil {
		t.Fatalf("CONTRACT_RESET: %v\n%s", err, out)
	}
	s.Client.http.CloseIdleConnections()
	s.sessions = map[Role]*Session{}
}

// note remembers a request that is about to be sent.
func (s *Suite) note(role Role, id string) {
	s.recent = append(s.recent, fmt.Sprintf("%s as %s", id, role))
	if len(s.recent) > 8 {
		s.recent = s.recent[len(s.recent)-8:]
	}
}

// watch looks after the server and the session once a request is done.
// When the request got no answer, it waits for the server to answer again
// and stops the run if it does not. When the request ended the role's
// session, it reports that and signs in again, so the requests after it
// are sent as the role they are recorded for. checkSession asks the server
// even when the answer does not look like a lost session.
func (s *Suite) watch(t *testing.T, sess *Session, id string, answer Answer, checkSession bool) {
	t.Helper()
	if answer.Failed != "" && !s.serverAnswers(90*time.Second) {
		t.Fatalf("the server stopped answering. The last requests were: %s", strings.Join(s.recent, "; "))
	}
	if !sess.SignedIn() {
		return
	}
	lost := sess.cookie(sessionCookie) == ""
	if !lost && (checkSession || answer.Status == http.StatusUnauthorized || answer.Failed != "") {
		lost = !sess.Alive()
	}
	if !lost {
		return
	}
	s.Report.finding("%s as %s ended the session (or a request shortly before it did): it must not be sent with placeholders", id, sess.Role)
	t.Errorf("%s as %s: the session is gone after this request", id, sess.Role)
	if _, err := sess.SignIn(); err != nil {
		t.Fatalf("sign in again as %s: %v", sess.Role, err)
	}
}

// serverAnswers waits until the server answers /api/health, at most limit.
func (s *Suite) serverAnswers(limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for {
		if _, status, err := s.Client.fetchJSON(nil, "/api/health"); err == nil && status == http.StatusOK {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(2 * time.Second)
	}
}
