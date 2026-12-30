package voicemail

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/forwarding"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
	"github.com/neodeskapp/neopbx/neopbx-server/prompts"
)

// The keys of the dial-in menu.
const (
	keyNew       = "1"
	keySaved     = "2"
	keyGreetings = "3"
	keySettings  = "4"
	keyStatus    = "5"
	keyDialOut   = "6"
	keyBack      = "*"

	keyRepeat   = "1"
	keyCallBack = "2"
	keyNext     = "6"
	keyDelete   = "7"
	keyForward  = "8"
	keySave     = "9"

	keyGreetUnavailable = "1"
	keyGreetBusy        = "2"
	keyGreetName        = "3"
	keyGreetTemporary   = "4"
	keyTemporaryOff     = "5"

	keyChangePIN = "1"
)

// statusKeys are the keys of the statuses in the menu's status part.
var statusKeys = []struct {
	key    string
	status forwarding.Status
}{
	{"1", forwarding.Available},
	{"2", forwarding.Away},
	{"3", forwarding.DND},
	{"4", forwarding.Custom1},
	{"5", forwarding.Custom2},
}

// The times of the menu.
const (
	menuWait      = 8 * time.Second
	entryWait     = 10 * time.Second
	maxLogins     = 3
	maxSilences   = 3
	greetingLimit = 2 * time.Minute
	greetingQuiet = 5 * time.Second
	// lateHash is how long after a greeting the # that ended it may still come: Asterisk tells of
	// both, in either order.
	lateHash = time.Second
	// maxDialled is the longest number the menu takes.
	maxDialled = 32
)

// dialOutPIN is the shortest PIN that lets a caller from outside call out
// of the menu, a message's caller back included. The lockouts leave a
// caller who keeps trying a few thousand tries a year, enough to find a PIN
// of four digits and make calls on the company's bill.
const dialOutPIN = 6

// menu is the dial-in menu: the caller logs in to a box with its number
// and PIN (or from the extension's own phone without the PIN, when the
// box allows it), hears how many messages wait, listens to them, saves,
// deletes and forwards them, calls a caller back, records greetings and
// changes the PIN.
type menu struct {
	voice
	s    *Service
	dept int64
	own  bool

	snap   *snapshot
	box    Box
	logins int
	// pinLen is the length of the PIN that opened the box, 0 without one.
	pinLen   int
	silences int
	// The caller's own extension, when they call from a device.
	callerExt int64
	callerDev engine.Device
	list      []Message
	idx       int
	// announced is the message the caller was told about last (typedFor).
	announced int64
	newPIN    string
	rec       string
	n         int
	greetKind string
	recording bool
	// hashed says that the # that ends the greeting came while it was recorded, and hashUntil until
	// when one still belongs to it.
	hashed     bool
	hashUntil  time.Time
	plan       *numbering.Plan
	loggedInAt time.Time
}

func (s *Service) menu(dept int64, own bool) engine.Application {
	return &menu{voice: voice{keepsAhead: true}, s: s, dept: dept, own: own}
}

func (m *menu) Name() string { return "voicemail_menu" }

func (m *menu) Enter(c *engine.Call) {
	m.snap = m.s.current()
	if m.snap == nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	if err := c.LeaveBridge(c.Caller()); err != nil {
		c.Logger().Warn("voicemail could not take the caller out of the bridge", "err", err)
	}
	if err := c.Answer(); err != nil {
		c.End(engine.OutcomeFailed, engine.EndedBySystem, asterisk.CauseFailure)
		return
	}
	rec := c.Record()
	// The own box and its rights only for the extension whose own phone
	// dialled the menu, on a call that came here directly (P147a). A
	// transferred, forwarded or parked call asks for the box and its PIN.
	if id, ok := parseID(c.DialledBy()); ok {
		m.callerExt = id
		m.callerDev = c.Caller().Device
	}
	if m.dept == 0 {
		dept, _ := parseID(rec.DepartmentID)
		m.dept = dept
	}
	m.player = m.s.player(m.snap, Box{DepartmentID: m.dept})
	m.player.Location = m.snap.zone(m.dept)
	c.StartSegment(SegmentKind, "")
	if m.own && m.callerExt != 0 {
		if b, ok := m.snap.extensionBox(m.callerExt); ok && b.Enabled {
			m.pick(c, b)
			if b.SkipPINOwnDevice {
				m.loggedIn(c)
				return
			}
			m.askPIN(c)
			return
		}
	}
	m.askBox(c)
}

// pick sets the box the caller logs in to; prompts follow its language.
func (m *menu) pick(c *engine.Call, b Box) {
	m.box = b
	m.player = m.s.player(m.snap, b)
	m.player.Location = m.snap.zone(b.DepartmentID)
}

// no is the prompt that says why the caller does not get what a key asked
// for. The keys that wait behind it were meant for what would have come.
func (m *menu) no(prompt string) prompts.Item {
	m.ahead, m.dropped = nil, false
	return say(prompt)
}

func (m *menu) end(c *engine.Call, parts ...any) {
	m.say(c, func(c *engine.Call) { c.End(OutcomeVoicemail, engine.EndedBySystem, asterisk.CauseNormal) }, append(parts, say("general.goodbye"))...)
}

func (m *menu) askBox(c *engine.Call) {
	m.box = Box{}
	m.ask(c, 8, true, entryWait, func(c *engine.Call, digits string) {
		if digits == "" {
			m.silence(c, m.askBox)
			return
		}
		b, ok := m.snap.boxByNumber(digits)
		if ok && b.Enabled && m.inScope(b) {
			m.pick(c, b)
		} else {
			// Ask for the PIN all the same, so a caller cannot find out
			// which numbers have a box.
			m.box = Box{}
		}
		m.askPIN(c)
	}, say("voicemail.enter_mailbox"))
}

// inScope reports whether a caller of this menu may log in to the box: in
// multi-company mode only boxes of the menu's department.
func (m *menu) inScope(b Box) bool {
	return !m.snap.multiCompany || m.dept == 0 || b.DepartmentID == m.dept
}

// silence counts a menu that got no key; after a few the call ends.
func (m *menu) silence(c *engine.Call, again func(c *engine.Call)) {
	m.silences++
	if m.silences >= maxSilences {
		m.end(c)
		return
	}
	again(c)
}

func (m *menu) askPIN(c *engine.Call) {
	m.ask(c, MaxPINLength, true, entryWait, func(c *engine.Call, pin string) {
		boxID, caller := m.box.ID, triesOf(c)
		if !m.s.tries.take(caller, m.s.o.Now()) {
			c.Logger().Warn("voicemail refuses a caller who entered too many wrong PINs")
			m.say(c, func(c *engine.Call) { c.End(OutcomeVoicemail, engine.EndedBySystem, asterisk.CauseNormal) }, say("general.too_many_attempts"))
			return
		}
		var res pinResult
		m.s.background(c, 5*time.Second, func(ctx context.Context) error {
			var err error
			res, err = m.s.checkPIN(ctx, boxID, pin)
			return err
		}, func(c *engine.Call, err error) {
			switch {
			case err != nil:
				c.Logger().Warn("voicemail could not check the PIN", "err", err)
				m.end(c, m.no("error.technical"))
			case res == pinLocked:
				m.end(c, say("voicemail.locked"))
			case res == pinOK:
				m.s.tries.giveBack(caller)
				m.pinLen = len(pin)
				m.loggedIn(c)
			default:
				m.logins++
				if m.logins >= maxLogins {
					m.say(c, func(c *engine.Call) { c.End(OutcomeVoicemail, engine.EndedBySystem, asterisk.CauseNormal) }, say("general.too_many_attempts"))
					return
				}
				next := m.askBox
				if m.own && m.box.ID != 0 && m.box.ExtensionID != nil && *m.box.ExtensionID == m.callerExt {
					next = m.askPIN
				}
				m.say(c, next, m.no("voicemail.wrong_pin"))
			}
		})
	}, say("voicemail.enter_pin"))
}

func (m *menu) loggedIn(c *engine.Call) {
	m.silences = 0
	m.loggedInAt = c.Now()
	boxID := m.box.ID
	extensionID := m.box.ExtensionID
	var fresh, heard int
	var plan *numbering.Plan
	db := m.s.o.DB
	m.s.background(c, 5*time.Second, func(ctx context.Context) error {
		if err := db.QueryRow(ctx, `SELECT COUNT(msg.id) - COUNT(msg.heard_at), COUNT(msg.heard_at)
			FROM voicemail_boxes b LEFT JOIN voicemail_messages msg ON msg.box_id = b.id
			WHERE b.id = ? AND b.enabled = 1 AND (b.kind = 'shared' OR b.extension_id = ?) GROUP BY b.id`,
			boxID, extensionID).Scan(&fresh, &heard); err != nil {
			return err
		}
		p, err := calling.Plan(ctx, db)
		if err == nil {
			plan = p
		}
		return nil
	}, func(c *engine.Call, err error) {
		if err != nil {
			if !isNoRows(err) {
				c.Logger().Warn("voicemail could not count the messages", "err", err)
			}
			m.end(c)
			return
		}
		m.plan = plan
		var parts []any
		if fresh == 0 {
			parts = append(parts, say("voicemail.no_new_messages"))
		} else {
			parts = append(parts, sayWith("voicemail.new_messages", map[string]prompts.Value{"count": prompts.Number(int64(fresh))}))
		}
		if heard > 0 {
			parts = append(parts, sayWith("voicemail.saved_messages", map[string]prompts.Value{"count": prompts.Number(int64(heard))}))
		}
		m.mainMenu(c, parts...)
	})
}

func (m *menu) mainMenu(c *engine.Call, before ...any) {
	parts := append(before, sayWith("voicemail.main_menu", map[string]prompts.Value{
		"key_new": key(keyNew), "key_saved": key(keySaved), "key_greetings": key(keyGreetings), "key_settings": key(keySettings)}))
	if m.statusAllowed(c) {
		parts = append(parts, sayWith("voicemail.status_option", map[string]prompts.Value{"key": key(keyStatus)}))
	}
	if m.dialOutAllowed(c) {
		parts = append(parts, sayWith("voicemail.dial_option", map[string]prompts.Value{"key": key(keyDialOut)}))
	}
	m.ask(c, 1, false, menuWait, func(c *engine.Call, k string) {
		switch k {
		case keyNew:
			m.silences = 0
			m.listMessages(c, "new")
		case keySaved:
			m.silences = 0
			m.listMessages(c, "heard")
		case keyGreetings:
			m.silences = 0
			m.greetingsMenu(c)
		case keySettings:
			m.silences = 0
			m.settingsMenu(c)
		case keyStatus:
			m.silences = 0
			if !m.statusAllowed(c) {
				m.mainMenu(c, m.no("error.no_permission"))
				return
			}
			m.statusMenu(c)
		case keyDialOut:
			m.silences = 0
			if !m.dialOutAllowed(c) {
				m.dialOutRefused(c, "not_allowed", m.no("error.no_permission"))
				return
			}
			m.askNumber(c)
		case "":
			m.silence(c, func(c *engine.Call) { m.mainMenu(c) })
		default:
			m.mainMenu(c, m.no("general.invalid_choice"))
		}
	}, parts...)
}

func (m *menu) listMessages(c *engine.Call, which string) {
	boxID := m.box.ID
	var list []Message
	db := m.s.o.DB
	m.s.background(c, 5*time.Second, func(ctx context.Context) error {
		var err error
		list, _, err = ListMessages(ctx, db, boxID, MessageFilter{Heard: which, Oldest: which == "new"}, 200, 0)
		return err
	}, func(c *engine.Call, err error) {
		if err != nil {
			c.Logger().Warn("voicemail could not list the messages", "err", err)
			m.end(c, m.no("error.technical"))
			return
		}
		m.list, m.idx = list, 0
		if len(list) == 0 {
			if which == "new" {
				m.mainMenu(c, m.no("voicemail.no_new_messages"))
			} else {
				m.mainMenu(c, m.no("voicemail.no_more_messages"))
			}
			return
		}
		m.playMessage(c, true)
	})
}

// callBackAllowed reports whether the menu offers to call the message's
// caller back: the setting is on, the caller left a number, the call has
// an extension whose rights the call back takes, and the menu was reached
// from a phone of the box's own extension, or from elsewhere while the
// setting for that is on. A caller who is not at a phone of this system
// needs a PIN that is hard to guess, as for dialling out.
func (m *menu) callBackAllowed(c *engine.Call, msg Message) bool {
	s := m.snap.settings
	return s.Callback && callableBack(msg.CallerNumber) && m.rightsExtension() != 0 && (m.fromOwnExtension() || s.CallbackOutside) &&
		(m.atOwnPhone(c) || m.pinLen >= dialOutPIN)
}

// callableBack reports whether a message's number is one to call. The
// sender chose it, so no dial code starts from it.
func callableBack(number string) bool {
	return number != "" && !strings.ContainsAny(number, "*#")
}

// fromOwnExtension reports whether the menu was reached from a device of
// the box's own extension.
func (m *menu) fromOwnExtension() bool {
	return m.callerExt != 0 && m.box.ExtensionID != nil && *m.box.ExtensionID == m.callerExt
}

// callBackFrom names where the menu was reached from, for the journal and
// the audit log.
func (m *menu) callBackFrom() string {
	switch {
	case m.fromOwnExtension():
		return "own_extension"
	case m.callerExt != 0:
		return "other_extension"
	default:
		return "outside"
	}
}

// rightsExtension is the extension a call back is placed as: the caller's
// own, else the box's.
func (m *menu) rightsExtension() int64 {
	if m.callerExt != 0 {
		return m.callerExt
	}
	if m.box.ExtensionID != nil {
		return *m.box.ExtensionID
	}
	return 0
}

// spoken is a caller's number as the menu says it: national for numbers of
// the server's country.
func (m *menu) spoken(number string) string {
	if m.plan != nil && numbering.ValidE164(number) {
		return m.plan.Format(number, numbering.FormatNational)
	}
	return number
}

// playMessage plays the message once its file is where Asterisk reads it: one
// that is only in the archive is fetched first (onPhone).
func (m *menu) playMessage(c *engine.Call, envelope bool) {
	if !envelope {
		m.playFile(c, false, "")
		return
	}
	msg, file := m.list[m.idx], ""
	// The drive may not answer, so nothing looks at it from here
	m.s.background(c, 20*time.Second, func(ctx context.Context) (err error) {
		file, err = m.s.onPhone(ctx, msg)
		return err
	}, func(c *engine.Call, err error) {
		if err != nil {
			c.Logger().Warn("voicemail cannot play a message on the phone", "message", msg.ID, "err", err)
			m.playFile(c, true, "")
			return
		}
		m.playFile(c, true, file)
	})
}

// playFile plays the message's file after its envelope, then what can be done
// with it. Without a file, as while it waits for its drive, the caller hears
// that it cannot be played now, and it stays new.
func (m *menu) playFile(c *engine.Call, envelope bool, file string) {
	msg := m.list[m.idx]
	if envelope && file == "" {
		m.ahead, m.dropped = nil, false // the caller hears that it does not play
	}
	m.typedFor(msg)
	passed := len(m.ahead) > 0 // it does not play
	if !passed {
		m.announced = msg.ID
	}
	var parts []any
	if envelope {
		if m.idx == len(m.list)-1 && len(m.list) > 1 {
			parts = append(parts, say("voicemail.last_message"))
		} else {
			parts = append(parts, sayWith("voicemail.message_number", map[string]prompts.Value{"number": prompts.Number(int64(m.idx + 1))}))
		}
		if m.box.PlayReceivedAt {
			at := msg.ReceivedAt.Time
			parts = append(parts, sayWith("voicemail.envelope_received", map[string]prompts.Value{"date": prompts.Date(at), "time": prompts.Time(at)}))
		}
		if m.box.PlayCallerID {
			if msg.CallerNumber == "" {
				parts = append(parts, say("voicemail.envelope_from_unknown"))
			} else {
				parts = append(parts, sayWith("voicemail.envelope_from", map[string]prompts.Value{"number": prompts.Phone(m.spoken(msg.CallerNumber))}))
			}
		}
		if file == "" {
			parts = append(parts, say("error.technical"))
		} else if parts = append(parts, clip(m.s.soundRef(file))); !msg.Heard && !passed {
			m.markHeard(c, msg)
		}
	}
	parts = append(parts, sayWith("voicemail.message_menu", map[string]prompts.Value{
		"key_repeat": key(keyRepeat), "key_delete": key(keyDelete), "key_save": key(keySave), "key_next": key(keyNext)}),
		sayWith("voicemail.forward_option", map[string]prompts.Value{"key": key(keyForward)}))
	if m.callBackAllowed(c, msg) {
		parts = append(parts, sayWith("voicemail.callback_option", map[string]prompts.Value{"key": key(keyCallBack)}))
	}
	parts = append(parts, sayWith("voicemail.back_to_menu", map[string]prompts.Value{"key": key(keyBack)}))
	m.ask(c, 1, false, menuWait, m.messageKey, parts...)
}

// typedFor drops the keys typed ahead that would delete, save, forward or
// call back a message the caller was not told about yet, and what waits
// behind them. The keys that only move on count.
func (m *menu) typedFor(msg Message) {
	if len(m.ahead) == 0 || msg.ID == m.announced {
		return
	}
	switch m.ahead[0] {
	case keyDelete, keySave, keyForward, keyCallBack:
		m.drop()
	}
}

func (m *menu) messageKey(c *engine.Call, k string) {
	msg := m.list[m.idx]
	switch k {
	case keyRepeat:
		m.silences = 0
		m.playMessage(c, true)
	case keyNext:
		m.silences = 0
		m.next(c)
	case keySave:
		m.silences = 0
		m.say(c, m.next, say("voicemail.message_saved"))
	case keyDelete:
		m.silences = 0
		m.deleteMessage(c, msg)
	case keyForward:
		m.silences = 0
		m.forward(c, msg)
	case keyCallBack:
		if m.callBackAllowed(c, msg) {
			m.callBack(c, msg)
			return
		}
		if m.snap.settings.Callback && msg.CallerNumber != "" {
			m.callBackRefused(c, msg, "not_allowed", m.no("error.no_permission"))
			return
		}
		m.playMessage(c, false)
	case keyBack:
		m.silences = 0
		m.mainMenu(c)
	case "":
		m.silence(c, func(c *engine.Call) { m.playMessage(c, false) })
	default:
		m.say(c, func(c *engine.Call) { m.playMessage(c, false) }, m.no("general.invalid_choice"))
	}
}

func (m *menu) next(c *engine.Call) {
	m.idx++
	if m.idx >= len(m.list) {
		m.mainMenu(c, m.no("voicemail.no_more_messages"))
		return
	}
	m.playMessage(c, true)
}

func (m *menu) markHeard(c *engine.Call, msg Message) {
	box := m.box
	m.list[m.idx].Heard = true
	m.s.background(c, 5*time.Second, func(ctx context.Context) error {
		return m.s.o.DB.InTx(ctx, func(tx *store.Tx) error {
			if err := setHeard(ctx, tx, msg.ID, true, 0, m.s.Now()); err != nil {
				return err
			}
			return m.s.writeAudit(ctx, tx, "voicemail.message_updated", box, map[string]any{"message_id": idText(msg.ID), "heard": true, "by": "phone"})
		})
	}, func(c *engine.Call, err error) {
		if err != nil {
			c.Logger().Warn("voicemail could not mark a message heard", "err", err)
			return
		}
		m.s.Changed()
		m.s.PublishMessageUpdated(context.Background(), box.ID, msg.ID)
	})
}

func (m *menu) deleteMessage(c *engine.Call, msg Message) {
	box := m.box
	var file string
	m.s.background(c, 5*time.Second, func(ctx context.Context) error {
		return m.s.o.DB.InTx(ctx, func(tx *store.Tx) error {
			var err error
			if file, err = deleteMessage(ctx, tx, msg.ID); err != nil {
				return err
			}
			return m.s.writeAudit(ctx, tx, "voicemail.message_deleted", box, map[string]any{"message_id": idText(msg.ID), "by": "phone"})
		})
	}, func(c *engine.Call, err error) {
		if err != nil && !errors.Is(err, ErrMessageNotFound) {
			c.Logger().Warn("voicemail could not delete a message", "err", err)
			m.say(c, func(c *engine.Call) { m.playMessage(c, false) }, m.no("error.technical"))
			return
		}
		m.s.RemoveFiles(file)
		m.s.PublishMessageDeleted(context.Background(), box.ID, msg.ID)
		m.list = append(m.list[:m.idx], m.list[m.idx+1:]...)
		m.idx--
		m.say(c, m.next, say("voicemail.message_deleted"))
	})
}

func (m *menu) forward(c *engine.Call, msg Message) {
	m.ask(c, 8, true, entryWait, func(c *engine.Call, digits string) {
		to, ok := m.snap.boxByNumber(digits)
		if !ok || !to.Enabled || to.ID == m.box.ID || !m.inScope(to) {
			m.say(c, func(c *engine.Call) { m.playMessage(c, false) }, m.no("general.invalid_choice"))
			return
		}
		from := m.box
		var file string
		var copiedID int64
		m.s.background(c, 10*time.Second, func(ctx context.Context) error {
			data, err := m.s.MessageData(ctx, msg)
			if err != nil {
				return err
			}
			return m.s.o.DB.InTx(ctx, func(tx *store.Tx) error {
				copied, f, err := m.s.CopyMessage(ctx, tx, msg, data, to, m.s.Now())
				file = f
				if err != nil {
					return err
				}
				copiedID = copied.ID
				return m.s.writeAudit(ctx, tx, "voicemail.message_forwarded", from, map[string]any{"message_id": idText(msg.ID),
					"to_box_id": idText(to.ID), "copy_id": idText(copied.ID), "by": "phone"})
			})
		}, func(c *engine.Call, err error) {
			if err != nil {
				if file != "" {
					m.s.removeFile(file)
				}
				c.Logger().Warn("voicemail could not forward a message", "err", err)
				what := "error.technical"
				if errors.Is(err, ErrBoxFull) {
					what = "voicemail.mailbox_full"
				}
				m.say(c, func(c *engine.Call) { m.playMessage(c, false) }, m.no(what))
				return
			}
			m.s.Changed()
			m.s.PublishMessageCreated(context.Background(), to.ID, copiedID)
			m.say(c, func(c *engine.Call) { m.playMessage(c, false) }, say("voicemail.message_forwarded"))
		})
	}, say("voicemail.forward_enter_box"))
}

// callBack places a call to the message's caller as the menu's extension
// would dial it: its barring, the block lists and its outbound rules. The
// sender of a message chose its number, so no phone calls an emergency
// number or a help line back, the person's own neither, nor any number
// without the data to tell. The person dials those themselves.
func (m *menu) callBack(c *engine.Call, msg Message) {
	extID := m.rightsExtension()
	u, err := m.extension(c, idText(extID))
	if err != nil {
		m.callBackRefused(c, msg, "not_reachable", m.no("error.call_failed"))
		return
	}
	dev := m.callerDev
	if dev.ID == "" {
		dev = engine.Device{ExtensionID: u.ID}
	}
	read, known := c.ReadNumber(dev, u, msg.CallerNumber)
	switch {
	case !known:
		m.callBackRefused(c, msg, "not_reachable", m.no("error.call_failed"))
		return
	case read.Emergency:
		m.callBackRefused(c, msg, "emergency", m.no("voicemail.dial_emergency"))
		return
	case read.HelpLine:
		m.callBackRefused(c, msg, "not_allowed", m.no("voicemail.dial_directly"))
		return
	}
	m.auditCallBack(c, "voicemail.call_back", msg, map[string]any{"as_extension_id": idText(extID)})
	m.stop(c)
	c.EndSegment("call_back")
	c.DialAs(dev, u, msg.CallerNumber)
}

// callBackRefused answers a call back the menu does not place: the journal
// and the audit log keep it with the reason, and the caller hears why.
func (m *menu) callBackRefused(c *engine.Call, msg Message, reason string, why any) {
	m.auditCallBack(c, "voicemail.call_back_refused", msg, map[string]any{"reason": reason})
	c.EndSegment("call_back_refused")
	c.StartSegment(SegmentKind, "")
	m.say(c, func(c *engine.Call) { m.playMessage(c, false) }, why)
}

func (m *menu) auditCallBack(c *engine.Call, action string, msg Message, extra map[string]any) {
	details := map[string]any{"message_id": idText(msg.ID)}
	for k, v := range extra {
		details[k] = v
	}
	m.auditCall(c, action, details)
}

// auditCall writes the audit entry of a call out of the menu, or of one it
// refused, with where the menu was reached from.
func (m *menu) auditCall(c *engine.Call, action string, extra map[string]any) {
	box := m.box
	details := map[string]any{"from": m.callBackFrom(), "call_id": c.Record().ID, "by": "phone"}
	if m.callerExt != 0 {
		details["caller_extension_id"] = idText(m.callerExt)
	} else if n := c.Record().From.Number; n != "" {
		details["caller_number"] = n
	} else {
		details["caller_hidden"] = true
	}
	for k, v := range extra {
		details[k] = v
	}
	m.s.background(c, 5*time.Second, func(ctx context.Context) error {
		return m.s.o.DB.InTx(ctx, func(tx *store.Tx) error {
			return m.s.writeAudit(ctx, tx, action, box, details)
		})
	}, func(c *engine.Call, err error) {
		if err != nil {
			c.Logger().Warn("voicemail could not write the audit entry of a call", "action", action, "err", err)
		}
	})
}

// dialOutAllowed reports whether the menu calls any number for this
// caller: the box has it switched on, there is an extension whose rights
// the call takes, and a caller who is not at a phone of this system opened
// the box with a PIN that is hard to guess.
func (m *menu) dialOutAllowed(c *engine.Call) bool {
	return m.box.DialOut && m.box.Kind == BoxExtension && m.rightsExtension() != 0 && (m.atOwnPhone(c) || m.pinLen >= dialOutPIN)
}

// atOwnPhone reports whether the caller is at the phone that dialled the
// menu, on a call nobody passed on since (P147a).
func (m *menu) atOwnPhone(c *engine.Call) bool {
	return m.callerExt != 0 && c.DialledBy() == idText(m.callerExt)
}

func (m *menu) askNumber(c *engine.Call) {
	m.ask(c, maxDialled, true, entryWait, func(c *engine.Call, number string) {
		if len(number) == maxDialled {
			m.rest(c) // there may be more of it
		}
		switch {
		case number == "":
			m.silence(c, func(c *engine.Call) { m.mainMenu(c) })
		case strings.Contains(number, "*"):
			// Back, as everywhere in the menu; no dial code starts here
			m.mainMenu(c)
		default:
			m.dialOut(c, number)
		}
	}, say("voicemail.dial_enter_number"))
}

// dialOut places the call as the extension would dial it: its barring, the
// block lists, the refused ranges and countries, its outbound rules and its
// limits. At a phone of this system an emergency number goes out as if that
// phone had dialled it, whoever opened the box and from wherever the call
// came. From outside neither an emergency number nor a help line is called:
// the service would see the company's address and number for a person who
// is somewhere else.
func (m *menu) dialOut(c *engine.Call, number string) {
	if m.emergencyHere(c, number) {
		return
	}
	if !m.dialOutAllowed(c) {
		m.dialOutRefused(c, "not_allowed", m.no("error.no_permission"))
		return
	}
	extID, inside := m.rightsExtension(), m.atOwnPhone(c)
	dev := engine.Device{ExtensionID: idText(extID)}
	if inside {
		dev = m.callerDev
	}
	u, err := m.extension(c, idText(extID))
	if err != nil {
		m.dialOutRefused(c, "not_reachable", m.no("error.call_failed"))
		return
	}
	read, known := c.ReadNumber(dev, u, number)
	switch {
	case !known:
		m.dialOutRefused(c, "not_reachable", m.no("error.call_failed"))
		return
	case read.Emergency:
		m.dialOutRefused(c, "emergency", m.no("voicemail.dial_emergency"))
		return
	case !inside && read.HelpLine:
		m.dialOutRefused(c, "not_allowed", m.no("error.no_permission"))
		return
	}
	m.placeDialOut(c, dev, u, number)
}

// emergencyHere places an emergency number entered at a phone of this
// system as that phone's own emergency call, with its place and its number.
// Without data to read the number with, the call goes the same way, to the
// failsafe, as a number dialled on the phone does.
func (m *menu) emergencyHere(c *engine.Call, number string) bool {
	line := c.LineExtensionID()
	if line == "" {
		return false
	}
	dev := c.Caller().Device
	u, err := m.extension(c, line)
	if err != nil {
		u = engine.Extension{ID: line}
	}
	if read, known := c.ReadNumber(dev, u, number); known && !read.Emergency {
		return false
	}
	m.placeDialOut(c, dev, u, number)
	return true
}

func (m *menu) extension(c *engine.Call, id string) (engine.Extension, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return c.Directory().Extension(ctx, id)
}

// placeDialOut dials the number as u from dev. The audit entry holds no
// dialled number: the call log has it, except a help line's, which nothing
// keeps (P86).
func (m *menu) placeDialOut(c *engine.Call, dev engine.Device, u engine.Extension, number string) {
	m.auditCall(c, "voicemail.dial_out", map[string]any{"as_extension_id": u.ID})
	m.stop(c)
	c.EndSegment("dial_out")
	c.DialAs(dev, u, number)
}

func (m *menu) dialOutRefused(c *engine.Call, reason string, why any) {
	m.auditCall(c, "voicemail.dial_out_refused", map[string]any{"reason": reason})
	c.EndSegment("dial_out_refused")
	c.StartSegment(SegmentKind, "")
	m.mainMenu(c, why)
}

func (m *menu) greetingsMenu(c *engine.Call, before ...any) {
	parts := append(before, sayWith("voicemail.greetings_menu", map[string]prompts.Value{
		"key_unavailable": key(keyGreetUnavailable), "key_busy": key(keyGreetBusy), "key_name": key(keyGreetName)}),
		sayWith("voicemail.temporary_option", map[string]prompts.Value{"key": key(keyGreetTemporary)}))
	temporary := m.box.temporaryOn(m.s.Now())
	if temporary {
		parts = append(parts, sayWith("voicemail.temporary_off_option", map[string]prompts.Value{"key": key(keyTemporaryOff)}))
	}
	parts = append(parts, sayWith("voicemail.back_to_menu", map[string]prompts.Value{"key": key(keyBack)}))
	m.ask(c, 1, false, menuWait, func(c *engine.Call, k string) {
		kinds := map[string]string{keyGreetUnavailable: GreetingUnavailable, keyGreetBusy: GreetingBusy, keyGreetName: GreetingName, keyGreetTemporary: GreetingTemporary}
		switch {
		case kinds[k] != "":
			m.silences = 0
			m.greetKind = kinds[k]
			m.askGreeting(c)
		case k == keyTemporaryOff && temporary:
			m.silences = 0
			m.temporaryOff(c)
		case k == keyBack:
			m.silences = 0
			m.mainMenu(c)
		case k == "":
			m.silence(c, func(c *engine.Call) { m.greetingsMenu(c) })
		default:
			m.greetingsMenu(c, m.no("general.invalid_choice"))
		}
	}, parts...)
}

// askGreeting has the caller speak the greeting after the tone.
func (m *menu) askGreeting(c *engine.Call, before ...any) {
	m.say(c, m.recordGreeting, append(before, say("voicemail.record_after_tone"), say("tone.beep"))...)
}

func (m *menu) recordGreeting(c *engine.Call) {
	if m.drop(); m.dropped {
		// A greeting is not recorded for keys that wait
		m.askGreeting(c, m.no("general.invalid_choice"))
		return
	}
	m.hashed, m.hashUntil = false, time.Time{}
	m.n++
	m.rec = m.s.byPhone(fmt.Sprintf("%s%s-%d", greetingPrefix, c.ID, m.n))
	err := c.StartRecording(c.Caller(), asterisk.RecordRequest{Name: m.rec, Format: RecordFormat, IfExists: "overwrite",
		TerminateOn: "#", MaxDuration: greetingLimit, MaxSilence: greetingQuiet})
	if err != nil {
		c.Logger().Warn("voicemail could not record a greeting", "err", err)
		m.greetingsMenu(c, m.no("error.technical"))
		return
	}
	m.recording = true
}

func (m *menu) greetingRecorded(c *engine.Call) {
	m.recording = false
	if !m.hashed {
		m.hashUntil = c.Now().Add(lateHash)
	}
	box, kind, name := m.box, m.greetKind, m.rec
	m.s.background(c, m.s.o.FetchTimeout+10*time.Second, func(ctx context.Context) error {
		return m.s.saveGreetingRecording(ctx, box, kind, name, 0)
	}, func(c *engine.Call, err error) {
		if err != nil {
			c.Logger().Warn("voicemail could not save a greeting", "err", err)
			m.greetingsMenu(c, m.no("error.technical"))
			return
		}
		if kind == GreetingTemporary && !m.box.temporaryOn(m.s.Now()) {
			m.box.TemporaryGreeting, m.box.TemporaryUntil = true, nil
		}
		m.greetingsMenu(c, say("voicemail.greeting_saved"))
	})
}

func (m *menu) temporaryOff(c *engine.Call) {
	box := m.box
	m.s.background(c, 5*time.Second, func(ctx context.Context) error {
		return m.s.o.DB.InTx(ctx, func(tx *store.Tx) error {
			if _, err := tx.Exec(ctx, `UPDATE voicemail_boxes SET temporary_greeting = 0 WHERE id = ?`, box.ID); err != nil {
				return err
			}
			return m.s.writeAudit(ctx, tx, "voicemail.box_updated", box, map[string]any{"temporary_greeting": false, "by": "phone"})
		})
	}, func(c *engine.Call, err error) {
		if err != nil {
			m.greetingsMenu(c, m.no("error.technical"))
			return
		}
		m.box.TemporaryGreeting = false
		m.s.Changed()
		m.s.PublishBoxUpdated(context.Background(), box.ID)
		m.greetingsMenu(c, say("general.disabled"))
	})
}

func (m *menu) settingsMenu(c *engine.Call, before ...any) {
	parts := append(before, sayWith("voicemail.settings_menu", map[string]prompts.Value{"key_pin": key(keyChangePIN)}),
		sayWith("voicemail.back_to_menu", map[string]prompts.Value{"key": key(keyBack)}))
	m.ask(c, 1, false, menuWait, func(c *engine.Call, k string) {
		switch k {
		case keyChangePIN:
			m.silences = 0
			m.askNewPIN(c)
		case keyBack:
			m.silences = 0
			m.mainMenu(c)
		case "":
			m.silence(c, func(c *engine.Call) { m.settingsMenu(c) })
		default:
			m.settingsMenu(c, m.no("general.invalid_choice"))
		}
	}, parts...)
}

// statusAllowed reports whether the menu may change the status of the
// box's extension: only on a call its own phone dialled and that reached
// the menu directly (P147a). A caller who knows the PIN but calls from
// elsewhere changes nobody's status.
func (m *menu) statusAllowed(c *engine.Call) bool {
	return m.s.statusStore() != nil && m.fromOwnExtension() && c.DialledBy() == idText(m.callerExt)
}

// statusMenu says the extension's status and lets the caller pick one.
func (m *menu) statusMenu(c *engine.Call, before ...any) {
	ext, statuses := m.callerExt, m.s.statusStore()
	var info forwarding.StatusInfo
	m.s.background(c, 5*time.Second, func(ctx context.Context) error {
		var err error
		info, err = statuses.GetStatus(ctx, m.s.o.DB, ext)
		return err
	}, func(c *engine.Call, err error) {
		if err != nil {
			c.Logger().Warn("voicemail could not read the status", "err", err)
			m.mainMenu(c, m.no("error.technical"))
			return
		}
		parts := append(before, sayWith("status.is", map[string]prompts.Value{"status": prompts.PromptValue(statusPrompt(info.Status, info.Names))}))
		m.askStatus(c, info.Names, parts...)
	})
}

func (m *menu) askStatus(c *engine.Call, names forwarding.Names, before ...any) {
	parts := before
	for _, k := range statusKeys {
		parts = append(parts, sayWith("voicemail.status_choice", map[string]prompts.Value{
			"status": prompts.PromptValue(statusPrompt(k.status, names)), "key": key(k.key)}))
	}
	parts = append(parts, sayWith("voicemail.back_to_menu", map[string]prompts.Value{"key": key(keyBack)}))
	m.ask(c, 1, false, menuWait, func(c *engine.Call, k string) {
		switch k {
		case keyBack:
			m.silences = 0
			m.mainMenu(c)
			return
		case "":
			m.silence(c, func(c *engine.Call) { m.askStatus(c, names) })
			return
		}
		for _, s := range statusKeys {
			if s.key == k {
				m.silences = 0
				m.setStatus(c, s.status, names)
				return
			}
		}
		m.askStatus(c, names, m.no("general.invalid_choice"))
	}, parts...)
}

func (m *menu) setStatus(c *engine.Call, st forwarding.Status, names forwarding.Names) {
	if !m.statusAllowed(c) {
		m.mainMenu(c, m.no("error.no_permission"))
		return
	}
	ext, statuses, callID := m.callerExt, m.s.statusStore(), c.Record().ID
	m.s.background(c, 5*time.Second, func(ctx context.Context) error {
		return statuses.SetStatusByMenu(ctx, ext, st, callID)
	}, func(c *engine.Call, err error) {
		if err != nil {
			c.Logger().Warn("voicemail could not change the status", "err", err)
			m.mainMenu(c, m.no("error.technical"))
			return
		}
		m.mainMenu(c, sayWith("status.now", map[string]prompts.Value{"status": prompts.PromptValue(statusPrompt(st, names))}))
	})
}

// statusPrompt is the prompt that names a status. A status with a name of
// its own is called the first or second own status: nothing speaks a name
// somebody typed.
func statusPrompt(st forwarding.Status, names forwarding.Names) string {
	switch {
	case st == forwarding.Away:
		return "status.away"
	case st == forwarding.DND:
		return "status.do_not_disturb"
	case st == forwarding.Custom1 && names.Custom1 == "":
		return "status.lunch"
	case st == forwarding.Custom1:
		return "status.custom_1"
	case st == forwarding.Custom2 && names.Custom2 == "":
		return "status.business_trip"
	case st == forwarding.Custom2:
		return "status.custom_2"
	}
	return "status.available"
}

func (m *menu) askNewPIN(c *engine.Call) {
	m.ask(c, MaxPINLength, true, entryWait, func(c *engine.Call, pin string) {
		if err := CheckPIN(pin, m.snap.settings.PINMinLength, m.box.Number); err != nil {
			m.settingsMenu(c, m.no("voicemail.pin_too_simple"))
			return
		}
		m.newPIN = pin
		m.ask(c, MaxPINLength, true, entryWait, func(c *engine.Call, again string) {
			pin := m.newPIN
			m.newPIN = ""
			if again != pin {
				m.settingsMenu(c, m.no("voicemail.pin_mismatch"))
				return
			}
			box := m.box
			m.s.background(c, 5*time.Second, func(ctx context.Context) error {
				hash, err := m.s.pins.Hash(pin)
				if err != nil {
					return err
				}
				return m.s.o.DB.InTx(ctx, func(tx *store.Tx) error {
					if err := setPIN(ctx, tx, box.ID, hash, m.s.Now()); err != nil {
						return err
					}
					return m.s.writeAudit(ctx, tx, "voicemail.pin_changed", box, map[string]any{"by": "phone"})
				})
			}, func(c *engine.Call, err error) {
				if err != nil {
					m.settingsMenu(c, m.no("error.technical"))
					return
				}
				m.s.PublishBoxUpdated(context.Background(), box.ID)
				m.mainMenu(c, say("voicemail.pin_changed"))
			})
		}, say("voicemail.repeat_pin"))
	}, say("voicemail.new_pin"))
}

func (m *menu) Event(c *engine.Call, leg *engine.Leg, ev asterisk.Event) {
	if leg != nil && leg == c.Caller() && leg.Gone {
		// The caller hung up: voicemail took the call.
		c.End(OutcomeVoicemail, engine.EndedByCaller, asterisk.CauseNormal)
		return
	}
	switch e := ev.(type) {
	case asterisk.RecordingFinished:
		if m.recording && e.Recording.Name == m.rec {
			m.greetingRecorded(c)
		}
		return
	case asterisk.RecordingFailed:
		if m.recording && e.Recording.Name == m.rec {
			m.recording = false
			m.greetingsMenu(c, m.no("error.technical"))
		}
		return
	}
	if key, ok := ev.(asterisk.ChannelDTMF); ok && leg == c.Caller() {
		ends := key.Digit == "#" && c.Now().Before(m.hashUntil)
		if m.hashUntil = (time.Time{}); ends {
			return
		}
		if m.recording {
			m.hashed = m.hashed || key.Digit == "#"
			return
		}
	}
	m.event(c, leg, ev)
}

func (m *menu) Timer(c *engine.Call, name string) { m.timer(c, name) }

func (m *menu) Leave(c *engine.Call) {
	m.stop(c)
	if m.recording {
		m.recording = false
		// Cancelled, and its stored file removed when the channel left
		// at the same moment (fax detection's jump).
		c.DiscardRecording(m.rec)
	}
}

// The results of a PIN check.
type pinResult int

const (
	pinWrong pinResult = iota
	pinOK
	pinLocked
)

// checkPIN checks a PIN for a box and counts a wrong one; boxID 0 is a box
// that does not exist, which is always wrong. A locked box is locked
// whatever was entered. The PIN never reaches a log.
func (s *Service) checkPIN(ctx context.Context, boxID int64, pin string) (pinResult, error) {
	if boxID == 0 {
		s.pins.Match(pinPrefix+"AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", pin)
		return pinWrong, nil
	}
	set, err := LoadSettings(ctx, s.o.DB)
	if err != nil {
		return pinWrong, err
	}
	st, err := readPIN(ctx, s.o.DB, boxID)
	if err != nil {
		return pinWrong, err
	}
	now := s.o.Now()
	if !st.locked.IsZero() && now.Before(st.locked) {
		return pinLocked, nil
	}
	free, err := takeTry(ctx, s.o.DB, boxID, set.PINMaxFailures, now)
	if err != nil {
		return pinWrong, err
	}
	if free && st.hash != "" && !st.off && s.pins.Match(st.hash, pin) {
		return pinOK, pinPassed(ctx, s.o.DB, boxID)
	}
	locked, err := lockSpent(ctx, s.o.DB, boxID, set.PINMaxFailures, time.Duration(set.PINLockoutSeconds)*time.Second, now)
	if err != nil {
		return pinWrong, err
	}
	if !free && !locked {
		return pinLocked, nil
	}
	if locked {
		b, err := GetBox(ctx, s.o.DB, boxID)
		if err == nil {
			_ = s.writeAudit(ctx, s.o.DB, "voicemail.box_locked", b, map[string]any{"failures": set.PINMaxFailures})
		}
		s.PublishBoxUpdated(ctx, boxID)
		return pinLocked, nil
	}
	return pinWrong, nil
}
