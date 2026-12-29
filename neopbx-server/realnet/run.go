package realnet

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/phonefarm"
)

// Options say what a run does.
type Options struct {
	Settings *Settings
	// Probe runs the probe instead of the smoke test.
	Probe bool
	// ProbeAll tries every caller ID mode instead of stopping at the
	// first that works.
	ProbeAll bool
	// Apply keeps the settings the probe found on the trunk; without it
	// the trunk gets its own settings back.
	Apply bool
	// Call is the number to call instead of the settings' call_number. It
	// must be one of the listed numbers.
	Call string
	// DryRun does everything but dial.
	DryRun bool
	// Wait is how long one step may take (a registration, a call that
	// rings, an audio check, the journal); zero is a minute.
	Wait time.Duration
	// Now is the clock; nil is time.Now.
	Now func() time.Time
}

// The permissions a run's token needs. The probe also changes the trunk.
var (
	smokePermissions = []string{"call.view", "device.edit", "extension.delete", "extension.edit", "extension.view",
		"number.edit", "number.view", "route.edit", "route.view", "server.config", "trunk.view"}
	probePermissions = append(slices.Clone(smokePermissions), "trunk.edit")
)

// The caller ID modes a generic trunk documents (docs/calling.md), in the
// order the probe tries them: the forms German providers most often take
// first.
var probeModes = []struct{ header, format string }{
	{"pai", "national"}, {"pai", "e164"}, {"ppi", "national"}, {"ppi", "e164"}, {"from", "national"}, {"from", "e164"},
	{"pai", "e164_no_plus"}, {"ppi", "e164_no_plus"}, {"from", "e164_no_plus"},
	{"pai", "international_00"}, {"ppi", "international_00"}, {"from", "international_00"},
}

// The places the dialled number may arrive, in the order the probe tries
// them.
var inboundSources = []struct{ source, header string }{{"request_uri", ""}, {"to", ""}, {"header", "P-Called-Party-ID"}}

// run is one run's state.
type run struct {
	o       Options
	s       *Settings
	res     *Result
	sc      *Scrubber
	api     *api
	guard   *Guard
	counter *Counter
	plan    *numbering.Plan
	wait    time.Duration
	now     func() time.Time

	dial    string
	trunk   trunk
	extA    extension
	extB    extension
	devA    device
	devB    device
	phoneA  *phonefarm.Phone
	phoneB  *phonefarm.Phone
	undo    []func(context.Context) error
	seenOut map[string]bool
	seenIn  map[string]bool
}

// Run runs the smoke test or the probe and returns its result, which it
// also writes into the result file next to the settings. The result
// holds no login, no host of the trunk and no number beyond its last
// three digits.
func Run(ctx context.Context, o Options) *Result {
	s := o.Settings
	r := &run{o: o, s: s, sc: &Scrubber{}, plan: s.Plan(), wait: o.Wait, now: o.Now,
		seenOut: map[string]bool{}, seenIn: map[string]bool{}}
	if r.wait == 0 {
		r.wait = time.Minute
	}
	if r.now == nil {
		r.now = time.Now
	}
	r.res = &Result{Mode: "smoke", StartedAt: timeText(r.now()), DailyCap: s.DailyCap}
	if o.Probe {
		r.res.Mode = "probe"
	}
	r.counter = &Counter{Path: s.CounterPath(), Cap: s.DailyCap, Now: r.now}
	refused := r.steps(ctx)
	r.cleanUp()
	r.res.EndedAt = timeText(r.now())
	r.res.CallsToday, _ = r.counter.Used()
	switch {
	case refused:
		r.res.Outcome = Refused
	case r.res.failed():
		r.res.Outcome = Failed
	default:
		r.res.Outcome = Passed
	}
	r.res.scrub(r.sc)
	if err := r.res.Write(s.ResultPath()); err != nil {
		r.res.add("result file", Failed, "%v", err)
		r.res.Outcome = Failed
	}
	return r.res
}

// steps runs the checks in order and stops at the first that leaves no
// sense in going on. It reports whether a rule refused the run.
func (r *run) steps(ctx context.Context) (refused bool) {
	s := r.s
	var err error
	if r.guard, err = NewGuard(r.plan, s.OwnNumbers, s.AllowedNumbers); err != nil {
		r.res.add("numbers on the list", Failed, "%v", err)
		return true
	}
	r.dial = s.CallNumber
	if r.o.Call != "" {
		r.dial = r.o.Call
	}
	if err := r.guard.Check(r.dial); err != nil {
		r.res.add("number on the list", Failed, "%s is not one of the listed numbers; nothing was dialled", numbering.Mask(r.dial))
		return true
	}
	if r.o.Probe && !r.guard.Own(r.dial) {
		r.res.add("number on the list", Failed, "the probe calls the trunk's own numbers only")
		return true
	}
	r.res.add("number on the list", Passed, "%s", numbering.Mask(r.dial))

	token, err := ReadToken(s.TokenFile)
	if err != nil {
		r.res.add("token", Failed, "%v", err)
		return false
	}
	r.sc.Add(token)
	if r.api, err = newAPI(s, token); err != nil {
		r.res.add("token", Failed, "%v", err)
		return false
	}
	if !r.checkToken(ctx) || !r.checkTrunk(ctx) || !r.checkRegistration(ctx) {
		return false
	}
	if !r.setUp(ctx) {
		return false
	}
	r.checkEmergency(ctx)
	if !r.checkRoute(ctx) {
		return false
	}
	if r.o.DryRun {
		r.res.add("test call", Skipped, "a dry run dials nothing")
		return false
	}
	if !r.startPhones(ctx) {
		return false
	}
	if r.o.Probe {
		return r.probe(ctx)
	}
	return r.smoke(ctx)
}

func (r *run) step(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, r.wait)
}

func (r *run) checkToken(ctx context.Context) bool {
	var ti tokenInfo
	c, cancel := r.step(ctx)
	defer cancel()
	if err := r.api.get(c, "/api/tokens/current", &ti); err != nil {
		r.res.add("token", Failed, "the server refused the token: %v", err)
		return false
	}
	need := smokePermissions
	if r.o.Probe {
		need = probePermissions
	}
	var missing []string
	for _, p := range need {
		if !slices.Contains(ti.Permissions, p) {
			missing = append(missing, p)
		}
	}
	if len(missing) > 0 {
		r.res.add("token", Failed, "the token lacks %s", strings.Join(missing, ", "))
		return false
	}
	r.res.add("token", Passed, "")
	return true
}

func (r *run) checkTrunk(ctx context.Context) bool {
	c, cancel := r.step(ctx)
	defer cancel()
	if err := r.api.get(c, "/api/trunks/"+r.s.TrunkID, &r.trunk); err != nil {
		r.res.add("trunk", Failed, "trunk %s: %v", r.s.TrunkID, err)
		return false
	}
	t := r.trunk
	// What the trunk knows of the provider never leaves the server
	for _, k := range []string{"host", "outbound_proxy", "username", "auth_username", "from_user", "from_domain"} {
		r.sc.Add(t.Settings.text(k))
	}
	if m, ok := t.Settings["match"].([]any); ok {
		for _, v := range m {
			if s, ok := v.(string); ok {
				r.sc.Add(s)
			}
		}
	}
	for _, v := range t.Inputs {
		if s, ok := v.(string); ok {
			r.sc.Add(s)
		}
	}
	switch {
	case !t.Enabled || !t.Inbound || !t.Outbound:
		r.res.add("trunk", Failed, "the trunk must be on and carry calls both ways")
		return false
	case r.o.Probe && t.TemplateID != "generic":
		r.res.add("trunk", Failed, "the probe changes a generic trunk's settings; this trunk follows a template")
		return false
	}
	var dids page[did]
	if err := r.api.get(c, "/api/dids"+query("trunk_id", r.s.TrunkID, "limit", "500"), &dids); err != nil {
		r.res.add("trunk", Failed, "its DIDs: %v", err)
		return false
	}
	have := map[string]bool{}
	for _, d := range dids.Items {
		have[d.Number] = true
	}
	for _, n := range r.s.OwnNumbers {
		if !have[n] {
			r.res.add("trunk", Failed, "%s of own_numbers is no DID of the trunk", numbering.Mask(n))
			return false
		}
	}
	r.res.add("trunk", Passed, "on, %d own numbers are its DIDs", len(r.s.OwnNumbers))
	return true
}

func (r *run) checkRegistration(ctx context.Context) bool {
	c, cancel := r.step(ctx)
	defer cancel()
	var st trunkStatus
	for {
		err := r.api.get(c, "/api/trunks/"+r.s.TrunkID+"/status", &st)
		if err == nil && st.Asterisk == "connected" {
			if st.Registered != nil && *st.Registered {
				r.res.add("registration", Passed, "registered")
				return true
			}
			if st.Registered == nil && st.Reachable != nil && *st.Reachable {
				r.res.add("registration", Passed, "an address-based trunk the server reaches")
				return true
			}
		}
		select {
		case <-c.Done():
			detail := fmt.Sprintf("Asterisk %s, registration %q", st.Asterisk, st.Registration)
			if err != nil {
				detail = err.Error()
			}
			r.res.add("registration", Failed, "%s", detail)
			return false
		case <-time.After(time.Second):
		}
	}
}

// later remembers how to undo a change; cleanUp undoes them in reverse.
func (r *run) later(f func(context.Context) error) { r.undo = append(r.undo, f) }

func (r *run) cleanUp() {
	if r.phoneA != nil {
		_ = r.phoneA.Close()
	}
	if r.phoneB != nil {
		_ = r.phoneB.Close()
	}
	if len(r.undo) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	var failed []string
	for i := len(r.undo) - 1; i >= 0; i-- {
		if err := r.undo[i](ctx); err != nil && !notFound(err) {
			failed = append(failed, err.Error())
		}
	}
	if len(failed) > 0 {
		r.res.add("clean up", Failed, "%s", strings.Join(failed, "; "))
		return
	}
	if r.api != nil {
		// What the test made is gone from Asterisk too
		_ = r.api.post(ctx, "/api/pbx/apply", map[string]any{}, nil)
	}
	r.res.add("clean up", Passed, "")
}

// setUp makes the two test extensions with a device each, sends the
// called DID to the second, adds an outbound rule for the first and
// applies Asterisk's configuration.
func (r *run) setUp(ctx context.Context) bool {
	c, cancel := context.WithTimeout(ctx, 2*r.wait)
	defer cancel()
	fail := func(format string, args ...any) bool {
		r.res.add("test extensions", Failed, format, args...)
		return false
	}
	var free struct {
		Numbers []string `json:"numbers"`
	}
	if err := r.api.get(c, "/api/numbers/free", &free); err != nil || len(free.Numbers) < 2 {
		return fail("no two free internal numbers: %v", err)
	}
	for i, x := range []*extension{&r.extA, &r.extB} {
		body := map[string]any{"number": free.Numbers[i], "name": fmt.Sprintf("Real-network test %c", 'A'+i), "outbound_calls": "all"}
		if i == 0 && r.guard.Own(r.s.PresentNumber) {
			body["outbound_caller_id"] = r.s.PresentNumber
		}
		if err := r.api.post(c, "/api/extensions", body, x); err != nil {
			return fail("make extension %s: %v", free.Numbers[i], err)
		}
		id := x.ID
		r.later(func(ctx context.Context) error { return r.api.delete(ctx, "/api/extensions/"+id) })
	}
	for i, d := range []*device{&r.devA, &r.devB} {
		ext := []extension{r.extA, r.extB}[i]
		body := map[string]any{"extension_id": ext.ID, "name": "Real-network test phone", "kind": "sip", "transport": "udp"}
		if err := r.api.post(c, "/api/devices", body, d); err != nil {
			return fail("make a device: %v", err)
		}
		r.sc.Add(d.SIPPassword)
	}
	if r.guard.Own(r.dial) {
		var dids page[did]
		if err := r.api.get(c, "/api/dids"+query("trunk_id", r.s.TrunkID, "limit", "500"), &dids); err != nil {
			return fail("the DIDs: %v", err)
		}
		i := slices.IndexFunc(dids.Items, func(d did) bool { return d.Number == r.dial })
		if i < 0 {
			return fail("%s is no DID of the trunk", numbering.Mask(r.dial))
		}
		d := dids.Items[i]
		var rules page[map[string]any]
		if err := r.api.get(c, "/api/inbound-rules"+query("did_id", d.ID, "limit", "1"), &rules); err != nil {
			return fail("the DID's inbound rules: %v", err)
		}
		if rules.Total > 0 {
			return fail("the DID %s has inbound rules, which would take the test call; give the test a DID without them", numbering.Mask(r.dial))
		}
		before := d.Destination
		if err := r.api.patch(c, "/api/dids/"+d.ID, map[string]any{"destination": destination{Kind: "extension", ID: r.extB.ID}}, nil); err != nil {
			return fail("send the DID to the test extension: %v", err)
		}
		r.later(func(ctx context.Context) error {
			return r.api.patch(ctx, "/api/dids/"+d.ID, map[string]any{"destination": before}, nil)
		})
		if r.o.Probe {
			// A call whose number arrives where the trunk does not read it
			// still reaches the test phone, so the probe sees its caller ID
			def := r.trunk.DefaultDestination
			if err := r.api.patch(c, "/api/trunks/"+r.s.TrunkID, map[string]any{"default_destination": destination{Kind: "extension", ID: r.extB.ID}}, nil); err != nil {
				return fail("send the trunk's unknown numbers to the test extension: %v", err)
			}
			r.later(func(ctx context.Context) error {
				return r.api.patch(ctx, "/api/trunks/"+r.s.TrunkID, map[string]any{"default_destination": def}, nil)
			})
		}
	}
	national := r.plan.Format(r.dial, numbering.FormatNational)
	var rule struct {
		ID string `json:"id"`
	}
	if err := r.api.post(c, "/api/outbound-rules", map[string]any{
		"name": "Real-network test", "position": 0, "prefix": national, "min_length": len(national), "max_length": len(national),
		"extensions": r.extA.Number, "trunk_ids": []string{r.s.TrunkID},
	}, &rule); err != nil {
		return fail("add the outbound rule: %v", err)
	}
	r.later(func(ctx context.Context) error { return r.api.delete(ctx, "/api/outbound-rules/"+rule.ID) })
	if err := r.apply(c); err != nil {
		return fail("%v", err)
	}
	r.res.add("test extensions", Passed, "%s and %s with a device each", r.extA.Number, r.extB.Number)
	return true
}

// apply writes Asterisk's configuration now.
func (r *run) apply(ctx context.Context) error {
	if err := r.api.post(ctx, "/api/pbx/apply", map[string]any{}, nil); err != nil {
		return fmt.Errorf("apply Asterisk's configuration: %w", err)
	}
	return nil
}

// checkEmergency asks where 110 and 112 would go, without dialling.
func (r *run) checkEmergency(ctx context.Context) {
	for _, n := range r.plan.EmergencyPlan.Numbers {
		name := "emergency route for " + n
		c, cancel := r.step(ctx)
		var d dryRun
		err := r.api.post(c, "/api/emergency/dry-run", map[string]any{"extension_id": r.extA.ID, "number": n}, &d)
		cancel()
		switch {
		case err != nil:
			r.res.add(name, Failed, "%v", err)
		case !d.Emergency || d.firstTrunk() == nil:
			r.res.add(name, Failed, "the dry run finds no emergency trunk")
		default:
			r.res.add(name, Passed, "would go out on trunk %s; nothing was dialled", d.firstTrunk().TrunkID)
		}
	}
}

// checkRoute asks the dry run where the test call would go and refuses
// to dial unless it goes out on the trunk under test, to the listed
// number, with the presented number.
func (r *run) checkRoute(ctx context.Context) bool {
	c, cancel := r.step(ctx)
	defer cancel()
	var d dryRun
	if err := r.api.post(c, "/api/outbound-rules/dry-run", map[string]any{"extension_id": r.extA.ID, "number": r.dial}, &d); err != nil {
		r.res.add("route of the test call", Failed, "%v", err)
		return false
	}
	first := d.firstTrunk()
	switch {
	case d.Emergency || d.Kind != "outbound":
		r.res.add("route of the test call", Failed, "the dry run says %s; nothing was dialled", d.Kind)
		return false
	case d.Number != r.dial:
		r.res.add("route of the test call", Failed, "the call would go to %s instead; nothing was dialled", numbering.Mask(d.Number))
		return false
	case first == nil || first.TrunkID != r.s.TrunkID:
		r.res.add("route of the test call", Failed, "the call would not go out on the trunk under test; nothing was dialled")
		return false
	}
	if sent, ok := r.plan.Received(first.Number, numbering.FormatE164NoPlus); !ok || sent != r.dial {
		r.res.add("route of the test call", Failed, "the trunk would get another number; nothing was dialled")
		return false
	}
	if r.guard.Own(r.s.PresentNumber) && first.CallerIDE164 != r.s.PresentNumber {
		r.res.add("route of the test call", Failed, "the call would present %s instead of %s", numbering.Mask(first.CallerIDE164), numbering.Mask(r.s.PresentNumber))
		return false
	}
	r.res.add("route of the test call", Passed, "out on trunk %s to %s, presenting %s", first.TrunkID, numbering.Mask(r.dial), numbering.Mask(first.CallerIDE164))
	return true
}

// startPhones registers a phone of the phone farm on each test device.
func (r *run) startPhones(ctx context.Context) bool {
	for i, d := range []device{r.devA, r.devB} {
		p, err := phonefarm.NewPhone(phonefarm.Config{
			User: d.SIPUsername, Password: d.SIPPassword, Registrar: r.s.SIPAddress, IP: r.s.PhoneIP,
			Tone: phonefarm.Tones[i], DisplayName: fmt.Sprintf("Real-network test %c", 'A'+i),
		})
		if err != nil {
			r.res.add("test phones", Failed, "start a phone: %v", err)
			return false
		}
		if i == 0 {
			r.phoneA = p
		} else {
			r.phoneB = p
		}
		c, cancel := r.step(ctx)
		err = registerUntil(c, p)
		cancel()
		if err != nil {
			r.res.add("test phones", Failed, "register: %v", err)
			return false
		}
	}
	r.res.add("test phones", Passed, "both registered")
	return true
}

// registerUntil registers a phone, again and again until it works or the
// context ends: Asterisk may take a moment to load a new device.
func registerUntil(ctx context.Context, p *phonefarm.Phone) error {
	for {
		try, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := p.Register(try)
		cancel()
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(time.Second):
		}
	}
}

// observation is what one test call showed.
type observation struct {
	refusedCode int
	arrived     bool
	answered    bool
	callerAtB   string
	audioToA    error
	audioToB    error
	out, in     *callRecord
	err         error
}

// takeCall counts a call against the daily cap and checks the number
// once more just before it is dialled. With enough set the run has what it
// came for, and a cap that is reached only ends it.
func (r *run) takeCall(enough bool) error {
	if err := r.guard.Check(r.dial); err != nil {
		return err
	}
	used, err := r.counter.Take()
	if err != nil {
		if errors.Is(err, ErrCapReached) && enough {
			r.res.add("daily cap", Skipped, "all %d test calls of today are used; the other modes were not tried", r.s.DailyCap)
		} else if errors.Is(err, ErrCapReached) {
			r.res.add("daily cap", Failed, "all %d test calls of today are used; nothing was dialled", r.s.DailyCap)
		} else {
			r.res.add("daily cap", Failed, "%v", err)
		}
		return err
	}
	r.res.add("daily cap", Passed, "call %d of %d today", used, r.s.DailyCap)
	return nil
}

// call places one test call from phone A to the number and, when it
// comes back on the DID, answers it on phone B, checks the audio both
// ways, hangs up and reads both calls from the journal.
func (r *run) call(ctx context.Context) observation {
	var ob observation
	c, cancel := context.WithTimeout(ctx, 3*r.wait)
	defer cancel()
	out, err := r.phoneA.Dial(c, r.dial)
	if err != nil {
		ob.err = err
		return ob
	}
	type got struct {
		in  *phonefarm.Call
		err error
	}
	inCh := make(chan got, 1)
	failCh := make(chan int, 1)
	wc, wcancel := context.WithTimeout(c, r.wait)
	defer wcancel()
	go func() {
		in, err := r.phoneB.WaitCall(wc)
		inCh <- got{in, err}
	}()
	go func() {
		if code, err := out.WaitFailed(wc); err == nil {
			failCh <- code
		}
	}()
	var in *phonefarm.Call
	if r.guard.Own(r.dial) {
		select {
		case g := <-inCh:
			if g.err != nil {
				ob.err = fmt.Errorf("the call did not reach the other test phone: %w", g.err)
			} else {
				in = g.in
				ob.arrived = true
			}
		case code := <-failCh:
			ob.refusedCode = code
		}
	}
	if in != nil {
		ob.callerAtB, _ = r.plan.Received(in.Remote().User, numbering.FormatE164NoPlus)
		if err := in.Answer(c); err != nil {
			ob.err = err
		}
	}
	if ob.err == nil && ob.refusedCode == 0 && (in != nil || !r.guard.Own(r.dial)) {
		ac, acancel := r.step(c)
		if err := out.WaitAnswered(ac); err != nil {
			ob.err = fmt.Errorf("not answered: %w", err)
		} else {
			ob.answered = true
		}
		acancel()
	}
	if ob.answered && in != nil {
		ac, acancel := r.step(c)
		ob.audioToA = out.HearsOnly(ac, r.phoneB.Tone())
		ob.audioToB = in.HearsOnly(ac, r.phoneA.Tone())
		acancel()
	}
	hc, hcancel := r.step(context.Background())
	_ = out.Hangup(hc)
	if in != nil {
		_ = in.WaitEnded(hc)
	}
	hcancel()
	if ob.arrived || ob.answered {
		ob.out, ob.in = r.journal(ctx, in != nil)
	}
	return ob
}

// journal waits for the new ended records of both test extensions.
func (r *run) journal(ctx context.Context, inbound bool) (out, in *callRecord) {
	c, cancel := r.step(ctx)
	defer cancel()
	find := func(ext, direction string, seen map[string]bool) *callRecord {
		var list page[callRecord]
		if err := r.api.get(c, "/api/calls"+query("extension_id", ext, "limit", "20"), &list); err != nil {
			return nil
		}
		for i := range list.Items {
			x := list.Items[i]
			if x.Direction == direction && x.EndedAt != nil && !seen[x.ID] {
				return &x
			}
		}
		return nil
	}
	for {
		if out == nil {
			out = find(r.extA.ID, "outbound", r.seenOut)
		}
		if in == nil && inbound {
			in = find(r.extB.ID, "inbound", r.seenIn)
		}
		if out != nil && (in != nil || !inbound) {
			break
		}
		select {
		case <-c.Done():
			return out, in
		case <-time.After(500 * time.Millisecond):
		}
	}
	if out != nil {
		r.seenOut[out.ID] = true
	}
	if in != nil {
		r.seenIn[in.ID] = true
	}
	return out, in
}

// smoke places the one test call and checks it.
func (r *run) smoke(ctx context.Context) bool {
	if err := r.takeCall(false); err != nil {
		return true
	}
	ob := r.call(ctx)
	own := r.guard.Own(r.dial)
	switch {
	case ob.refusedCode != 0:
		r.res.add("call", Failed, "the provider refused the call with %d", ob.refusedCode)
		return false
	case ob.err != nil:
		r.res.add("call", Failed, "%v", ob.err)
		return false
	case !own:
		r.res.add("call", Passed, "answered at %s", numbering.Mask(r.dial))
		r.res.add("audio", Skipped, "no test phone at the far end of an allowed number")
		return false
	}
	r.res.add("call", Passed, "came back on %s to the other test phone and was answered", numbering.Mask(r.dial))
	for _, a := range []struct {
		name string
		err  error
	}{{"audio to the calling phone", ob.audioToA}, {"audio to the called phone", ob.audioToB}} {
		if a.err != nil {
			r.res.add(a.name, Failed, "%v", a.err)
		} else {
			r.res.add(a.name, Passed, "its tone and nothing else")
		}
	}
	if ob.callerAtB == r.s.PresentNumber {
		r.res.add("caller ID", Passed, "%s arrived as presented", numbering.Mask(ob.callerAtB))
	} else {
		r.res.add("caller ID", Failed, "%s arrived; %s was presented", numbering.Mask(ob.callerAtB), numbering.Mask(r.s.PresentNumber))
	}
	r.checkJournal(ob)
	return false
}

func (r *run) checkJournal(ob observation) {
	switch {
	case ob.out == nil || ob.in == nil:
		r.res.add("journal", Failed, "the journal does not hold both calls")
	case ob.out.TrunkID != r.s.TrunkID || ob.out.AnsweredAt == nil || ob.out.CallerIDPresented != r.s.PresentNumber:
		r.res.add("journal", Failed, "the outbound call: trunk %s, outcome %s, presented %s", ob.out.TrunkID, ob.out.Outcome, numbering.Mask(ob.out.CallerIDPresented))
	case ob.in.TrunkID != r.s.TrunkID || ob.in.DID != r.dial || ob.in.AnsweredExtensionID != r.extB.ID:
		r.res.add("journal", Failed, "the inbound call: trunk %s, DID %s, outcome %s", ob.in.TrunkID, numbering.Mask(ob.in.DID), ob.in.Outcome)
	default:
		r.res.add("journal", Passed, "both calls, answered, on trunk %s", r.s.TrunkID)
	}
}

// probe tries the caller ID modes one after the other.
func (r *run) probe(ctx context.Context) bool {
	original := maps.Clone(r.trunk.Settings)
	var found *ProbeAttempt
	src := 0
	refused := false
	for i := 0; i < len(probeModes); {
		m := probeModes[i]
		in := inboundSources[src]
		next := maps.Clone(original)
		next["caller_id_mode"], next["number_format"] = m.header, m.format
		next["inbound_source"], next["inbound_header"] = in.source, in.header
		if m.header == "from" {
			// The caller's number goes in From only without a fixed From user
			next["from_user"] = ""
		}
		c, cancel := r.step(ctx)
		err := r.api.patch(c, "/api/trunks/"+r.s.TrunkID, map[string]any{"settings": next}, nil)
		if err == nil {
			err = r.apply(c)
		}
		cancel()
		if err != nil {
			r.res.add("probe", Failed, "set caller_id_mode=%s number_format=%s: %v", m.header, m.format, err)
			break
		}
		if err := r.takeCall(found != nil); err != nil {
			refused = found == nil
			break
		}
		ob := r.call(ctx)
		a := ProbeAttempt{CallerIDMode: m.header, NumberFormat: m.format, InboundSource: in.source, InboundHeader: in.header}
		switch {
		case ob.refusedCode != 0:
			a.Outcome, a.Detail = "refused", fmt.Sprintf("SIP %d", ob.refusedCode)
		case !ob.arrived:
			a.Outcome = "no_call"
			if ob.err != nil {
				a.Detail = ob.err.Error()
			}
		case ob.callerAtB == r.s.PresentNumber:
			a.Outcome = "accepted"
		default:
			a.Outcome, a.Detail = "replaced", fmt.Sprintf("%s arrived", numbering.Mask(ob.callerAtB))
		}
		if ob.arrived && (ob.audioToA != nil || ob.audioToB != nil) {
			a.Detail = strings.TrimSpace(a.Detail + " audio: " + errText(ob.audioToA, ob.audioToB))
		}
		a.NumberArrived = ob.in != nil && ob.in.DID == r.dial
		r.res.Attempts = append(r.res.Attempts, a)
		works := a.Outcome == "accepted" && a.NumberArrived && ob.audioToA == nil && ob.audioToB == nil
		if works && found == nil {
			f := a
			found = &f
			if !r.o.ProbeAll {
				break
			}
		}
		if ob.arrived && !a.NumberArrived && src+1 < len(inboundSources) {
			// The number arrived elsewhere: the next call reads the next
			// place, with the same caller ID mode when this one was taken
			src++
			if a.Outcome == "accepted" {
				continue
			}
		}
		i++
	}
	// The trunk's own settings back, or the ones that worked
	keep := original
	if found != nil && r.o.Apply {
		keep = maps.Clone(original)
		keep["caller_id_mode"], keep["number_format"] = found.CallerIDMode, found.NumberFormat
		keep["inbound_source"], keep["inbound_header"] = found.InboundSource, found.InboundHeader
		if found.CallerIDMode == "from" {
			keep["from_user"] = ""
		}
	}
	c, cancel := r.step(context.Background())
	err := r.api.patch(c, "/api/trunks/"+r.s.TrunkID, map[string]any{"settings": keep}, nil)
	if err == nil {
		err = r.apply(c)
	}
	cancel()
	if err != nil {
		r.res.add("trunk settings", Failed, "put the trunk's settings back: %v", err)
	}
	if found == nil {
		if !refused {
			r.res.add("probe", Failed, "no caller ID mode worked in %d calls", len(r.res.Attempts))
		}
		return refused
	}
	r.res.Found = &FoundSettings{CallerIDMode: found.CallerIDMode, NumberFormat: found.NumberFormat,
		InboundSource: found.InboundSource, InboundHeader: found.InboundHeader, Applied: r.o.Apply}
	what := "the trunk keeps its own settings; run with --apply to keep these"
	if r.o.Apply {
		what = "the trunk keeps these settings now"
	}
	r.res.add("probe", Passed, "caller_id_mode=%s number_format=%s inbound_source=%s worked; %s",
		found.CallerIDMode, found.NumberFormat, found.InboundSource, what)
	return false
}

func errText(errs ...error) string {
	var parts []string
	for _, e := range errs {
		if e != nil {
			parts = append(parts, e.Error())
		}
	}
	return strings.Join(parts, "; ")
}
