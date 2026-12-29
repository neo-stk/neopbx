// Package discordcalls is the phone system's side of Discord voice
// channels (docs/discord.md): the bots an admin connects, the channels
// callers can dial, who gets in, and the glue between the call engine
// (engine/discord.go) and the bot (package discord).
package discordcalls

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/neodeskapp/neopbx/neopbx-server/announcements"
	"github.com/neodeskapp/neopbx/neopbx-server/calling"
	"github.com/neodeskapp/neopbx/neopbx-server/console/access"
	"github.com/neodeskapp/neopbx/neopbx-server/console/httpx"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
	"github.com/neodeskapp/neopbx/neopbx-server/engine"
	"github.com/neodeskapp/neopbx/neopbx-server/music"
	"github.com/neodeskapp/neopbx/neopbx-server/numbering"
)

// KindDiscordChannel is the kind of a channel's internal number and of
// the destination that sends calls to it.
const KindDiscordChannel = string(engine.DestinationDiscordChannel)

func init() {
	// A channel is a destination: numbers from outside, inbound rules
	// and menus may send calls there.
	calling.RegisterDestinationKind(calling.DestinationKind{Name: KindDiscordChannel,
		Department: func(ctx context.Context, q store.Querier, id int64) (int64, error) {
			var dept int64
			err := q.QueryRow(ctx, `SELECT department_id FROM discord_channels WHERE id = ?`, id).Scan(&dept)
			if errors.Is(err, sql.ErrNoRows) {
				return 0, calling.ErrDestinationInvalid
			}
			return dept, err
		}, Departments: calling.DepartmentsIn("discord_channels")})
	calling.RegisterNumberNames(KindDiscordChannel, "discord_channels")
	calling.RegisterDestinationColumns(calling.DestinationColumns{Table: "discord_channels", KindColumn: "fallback_kind", IDColumn: "fallback_id",
		OnRelease: calling.ReleaseClear, Department: "department_id", Owner: KindDiscordChannel})
	announcements.RegisterUse(func(ctx context.Context, q store.Querier, add func(string, announcements.Use)) error {
		list, _, err := List(ctx, q, access.Scope{All: true}, 1_000_000, 0)
		for _, x := range list {
			dept, _ := parseID(x.DepartmentID)
			seen := map[string]bool{}
			for _, key := range []string{x.Welcome, x.SoundJoin, x.SoundLeave, x.SoundRing} {
				if !seen[key] {
					seen[key] = true
					add(key, announcements.Use{Kind: KindDiscordChannel, ID: x.ID, Name: x.Name, DepartmentID: dept})
				}
			}
		}
		return err
	})
	music.RegisterUse(func(ctx context.Context, q store.Querier, class string) ([]string, error) {
		list, _, err := List(ctx, q, access.Scope{All: true}, 1_000_000, 0)
		var out []string
		for _, x := range list {
			if x.MusicClass == class {
				out = append(out, KindDiscordChannel+":"+x.Name)
			}
		}
		return out, err
	})
}

func problem(status int, code string) error { return &calling.Problem{Status: status, Code: code} }

// The refusals of the package. Each code has the text api_errors.<code>.
var (
	ErrBotNotFound      = problem(http.StatusNotFound, "discord_bot_not_found")
	ErrChannelNotFound  = problem(http.StatusNotFound, "discord_channel_not_found")
	ErrTokenInvalid     = problem(http.StatusBadRequest, "discord_token_invalid")
	ErrUserToken        = problem(http.StatusBadRequest, "discord_user_token")
	ErrTokenRefused     = problem(http.StatusBadRequest, "discord_token_refused")
	ErrUnreachable      = problem(http.StatusBadGateway, "discord_unreachable")
	ErrNameInvalid      = problem(http.StatusBadRequest, "discord_name_invalid")
	ErrChannelTaken     = problem(http.StatusConflict, "discord_channel_taken")
	ErrChannelInvalid   = problem(http.StatusBadRequest, "discord_channel_invalid")
	ErrCallerInvalid    = problem(http.StatusBadRequest, "discord_caller_invalid")
	ErrMaxMinutes       = problem(http.StatusBadRequest, "discord_max_minutes_invalid")
	ErrAloneSeconds     = problem(http.StatusBadRequest, "discord_alone_seconds_invalid")
	ErrWelcome          = problem(http.StatusBadRequest, announcements.ErrInvalid.Code)
	ErrWaiting          = problem(http.StatusBadRequest, "discord_waiting_invalid")
	ErrMusicClass       = problem(http.StatusBadRequest, "music_class_invalid")
	ErrRole             = problem(http.StatusBadRequest, "discord_role_invalid")
	ErrDepartments      = problem(http.StatusBadRequest, "discord_departments_invalid")
	ErrBotOff           = problem(http.StatusConflict, "discord_bot_off")
	ErrNobodyInChannel  = problem(http.StatusConflict, "discord_channel_empty")
	ErrPINInvalid       = problem(http.StatusBadRequest, "pin_invalid")
	ErrPINSimple        = problem(http.StatusBadRequest, "pin_too_simple")
	ErrSecretMissing    = errors.New("discordcalls: no server secret")
	errChannelNotLoaded = errors.New("discordcalls: no such channel")
)

// Refusals lists the refusals above that the API answers.
var Refusals = []error{ErrBotNotFound, ErrChannelNotFound, ErrTokenInvalid, ErrUserToken, ErrTokenRefused, ErrUnreachable,
	ErrNameInvalid, ErrChannelTaken, ErrChannelInvalid, ErrCallerInvalid, ErrMaxMinutes, ErrAloneSeconds, ErrWelcome, ErrWaiting, ErrMusicClass, ErrRole, ErrDepartments, ErrBotOff,
	ErrNobodyInChannel, ErrPINInvalid, ErrPINSimple}

// Limits.
const (
	// DefaultMaxMinutes is the longest call into a channel unless the
	// admin sets another: calls from outside cost money.
	DefaultMaxMinutes = 180
	MaxMaxMinutes     = 24 * 60
	MaxAloneSeconds   = 3600
	MaxCallers        = 200
	MaxNameLength     = 80
)

// Bot is a connected bot as the API answers it: never its token.
type Bot struct {
	ID            string     `json:"id"`
	Name          string     `json:"name"`
	UserID        string     `json:"user_id"`
	ApplicationID string     `json:"application_id"`
	CreatedAt     httpx.Time `json:"created_at"`
	UpdatedAt     httpx.Time `json:"updated_at"`

	token string
}

// Channel is a channel callers can dial.
type Channel struct {
	ID           string `json:"id"`
	DepartmentID string `json:"department_id"`
	BotID        string `json:"bot_id"`
	GuildID      string `json:"guild_id"`
	GuildName    string `json:"guild_name"`
	ChannelID    string `json:"channel_id"`
	ChannelName  string `json:"channel_name"`
	Number       string `json:"number"`
	Name         string `json:"name"`
	// InsideEveryone lets people of every department in; else
	// InsideDepartmentIDs lists them. Either way a person needs the
	// permission discord.use.
	InsideEveryone      bool     `json:"inside_everyone"`
	InsideDepartmentIDs []string `json:"inside_department_ids"`
	// OutsideAnyone lets every caller from outside in whose number is
	// shown. Else OutsidePeople lets a person's own mobile number in, and
	// Callers lists other numbers that may call in (E.164).
	OutsideAnyone  bool     `json:"outside_anyone"`
	OutsidePeople  bool     `json:"outside_people"`
	Callers        []string `json:"callers"`
	HasPIN         bool     `json:"has_pin"`
	ShowCallerName bool     `json:"show_caller_name"`
	MaxMinutes     int      `json:"max_minutes"`
	// AloneSeconds is how long a caller stays with nobody from Discord in
	// the channel, 0 without end.
	AloneSeconds int `json:"alone_seconds"`
	// Fallback takes a call that came without a call flow when the channel
	// cannot be reached or nobody is there; nil ends it.
	Fallback *calling.Destination `json:"fallback"`
	// Welcome is what a caller hears first: WelcomeStandard, HearNothing or
	// the key of an announcement.
	Welcome string `json:"welcome"`
	// Waiting is what a caller hears until they enter: WaitMusic (of
	// MusicClass, "" for the server's), WaitRinging or HearNothing.
	Waiting    string `json:"waiting"`
	MusicClass string `json:"music_class"`
	// MuteHint says how to mute oneself.
	MuteHint bool `json:"mute_hint"`
	// Message writes about each call into the voice channel's own chat.
	// PingRole is the role of the server it notifies, "" none.
	Message  bool   `json:"message"`
	PingRole string `json:"ping_role"`
	// ControlRole is who may press the buttons under it; the server's id is
	// everyone in the server, "" nobody.
	ControlRole string `json:"control_role"`
	// ShowNumber writes the caller's number into the message.
	ShowNumber bool `json:"show_number"`
	// The sounds people in the channel hear when a caller joins, leaves, or
	// rings there first (a call flow's step): SoundStandard, HearNothing or
	// the key of an announcement.
	SoundJoin  string     `json:"sound_join"`
	SoundLeave string     `json:"sound_leave"`
	SoundRing  string     `json:"sound_ring"`
	CreatedAt  httpx.Time `json:"created_at"`
	UpdatedAt  httpx.Time `json:"updated_at"`

	pin string
}

// ChannelInput is what a create or update may set; nil keeps what the
// channel has. An empty PIN removes it.
type ChannelInput struct {
	DepartmentID        *string   `json:"department_id"`
	BotID               *string   `json:"bot_id"`
	GuildID             *string   `json:"guild_id"`
	ChannelID           *string   `json:"channel_id"`
	Number              *string   `json:"number"`
	Name                *string   `json:"name"`
	InsideEveryone      *bool     `json:"inside_everyone"`
	InsideDepartmentIDs *[]string `json:"inside_department_ids"`
	OutsideAnyone       *bool     `json:"outside_anyone"`
	OutsidePeople       *bool     `json:"outside_people"`
	Callers             *[]string `json:"callers"`
	PIN                 *string   `json:"pin"`
	ShowCallerName      *bool     `json:"show_caller_name"`
	MaxMinutes          *int      `json:"max_minutes"`
	AloneSeconds        *int      `json:"alone_seconds"`
	// Fallback: missing keeps it, null removes it.
	Fallback   json.RawMessage `json:"fallback"`
	Welcome    *string         `json:"welcome"`
	Waiting    *string         `json:"waiting"`
	MusicClass *string         `json:"music_class"`
	MuteHint   *bool           `json:"mute_hint"`

	Message     *bool   `json:"message"`
	PingRole    *string `json:"ping_role"`
	ControlRole *string `json:"control_role"`
	ShowNumber  *bool   `json:"show_number"`
	SoundJoin   *string `json:"sound_join"`
	SoundLeave  *string `json:"sound_leave"`
	SoundRing   *string `json:"sound_ring"`
}

// What callers hear.
const (
	WelcomeStandard = "standard"
	WaitMusic       = "music"
	WaitRinging     = engine.DiscordRinging
	HearNothing     = engine.DiscordSilent
	SoundStandard   = engine.DiscordStandard
)

// Hears is what the engine plays to callers.
func Hears(welcome, waiting, musicClass string, muteHint bool) engine.DiscordHears {
	if welcome == WelcomeStandard {
		welcome = ""
	}
	if waiting == WaitMusic {
		waiting = ""
	}
	return engine.DiscordHears{Welcome: welcome, Waiting: waiting, MusicClass: musicClass, NoMuteHint: !muteHint}
}

// ValidWelcome reports whether a welcome may be w; that the announcement
// exists is announcements.Check's to say.
func ValidWelcome(w string) bool {
	_, own := announcements.ParseKey(w)
	return own || w == WelcomeStandard || w == HearNothing
}

// ValidSound reports whether a sound in Discord may be v; that the
// announcement exists is announcements.Check's to say.
func ValidSound(v string) bool {
	_, own := announcements.ParseKey(v)
	return own || v == SoundStandard || v == HearNothing
}

// ValidWaiting reports whether a caller may hear w while waiting.
func ValidWaiting(w string) bool { return w == WaitMusic || w == WaitRinging || w == HearNothing }

var reMusicClass = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,39}$`)

func idText(id int64) string { return strconv.FormatInt(id, 10) }

func parseID(v string) (int64, bool) {
	id, err := strconv.ParseInt(v, 10, 64)
	return id, err == nil && id > 0
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// snowflake checks a Discord id.
func snowflake(v string) bool {
	if len(v) < 15 || len(v) > 21 {
		return false
	}
	_, err := strconv.ParseUint(v, 10, 64)
	return err == nil
}

// ListBots lists the bots by name.
func ListBots(ctx context.Context, q store.Querier) ([]Bot, error) {
	rows, err := q.Query(ctx, `SELECT id, name, token, user_id, application_id, created_at, updated_at FROM discord_bots ORDER BY name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Bot{}
	for rows.Next() {
		var b Bot
		var id int64
		if err := rows.Scan(&id, &b.Name, &b.token, &b.UserID, &b.ApplicationID, &b.CreatedAt, &b.UpdatedAt); err != nil {
			return nil, err
		}
		b.ID = idText(id)
		out = append(out, b)
	}
	return out, rows.Err()
}

// GetBot reads one bot.
func GetBot(ctx context.Context, q store.Querier, id int64) (Bot, error) {
	var b Bot
	err := q.QueryRow(ctx, `SELECT name, token, user_id, application_id, created_at, updated_at FROM discord_bots WHERE id = ?`, id).
		Scan(&b.Name, &b.token, &b.UserID, &b.ApplicationID, &b.CreatedAt, &b.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return b, ErrBotNotFound
	}
	b.ID = idText(id)
	return b, err
}

func checkName(name string) error {
	if strings.TrimSpace(name) == "" || len([]rune(name)) > MaxNameLength || strings.ContainsAny(name, "\r\n\t") {
		return ErrNameInvalid
	}
	return nil
}

// CreateBot saves a bot with its sealed token.
func CreateBot(ctx context.Context, tx *store.Tx, b Bot, sealedToken string, now time.Time) (int64, error) {
	if err := checkName(b.Name); err != nil {
		return 0, err
	}
	return tx.Insert(ctx, `INSERT INTO discord_bots (name, token, user_id, application_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		b.Name, sealedToken, b.UserID, b.ApplicationID, store.TimeValue(now), store.TimeValue(now))
}

// UpdateBot renames a bot and, when sealedToken is not "", replaces its
// token and ids.
func UpdateBot(ctx context.Context, tx *store.Tx, b Bot, sealedToken string, now time.Time) error {
	if err := checkName(b.Name); err != nil {
		return err
	}
	id, _ := parseID(b.ID)
	var res sql.Result
	var err error
	if sealedToken != "" {
		res, err = tx.Exec(ctx, `UPDATE discord_bots SET name = ?, token = ?, user_id = ?, application_id = ?, updated_at = ? WHERE id = ?`,
			b.Name, sealedToken, b.UserID, b.ApplicationID, store.TimeValue(now), id)
	} else {
		res, err = tx.Exec(ctx, `UPDATE discord_bots SET name = ?, updated_at = ? WHERE id = ?`, b.Name, store.TimeValue(now), id)
	}
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrBotNotFound
	}
	return nil
}

// DeleteBot removes a bot and every channel it serves; it returns the
// channels that went.
func DeleteBot(ctx context.Context, tx *store.Tx, id int64) ([]Channel, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM discord_channels WHERE bot_id = ?`, id)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var cid int64
		if err := rows.Scan(&cid); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, cid)
	}
	rows.Close()
	var gone []Channel
	for _, cid := range ids {
		ch, err := Get(ctx, tx, cid)
		if err != nil {
			return nil, err
		}
		if _, err := DeleteChannel(ctx, tx, cid); err != nil {
			return nil, err
		}
		gone = append(gone, ch)
	}
	res, err := tx.Exec(ctx, `DELETE FROM discord_bots WHERE id = ?`, id)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrBotNotFound
	}
	return gone, nil
}

const channelColumns = `c.id, c.department_id, c.bot_id, c.guild_id, c.guild_name, c.channel_id, c.channel_name, c.number, c.name,
	c.inside_everyone, c.outside_anyone, c.outside_people, c.pin, c.show_caller_name, c.max_minutes, c.alone_seconds, c.fallback_kind, c.fallback_id,
	c.welcome, c.waiting, c.music_class, c.mute_hint,
	c.message, c.ping_role, c.control_role, c.show_number, c.sound_join, c.sound_leave, c.sound_ring,
	c.created_at, c.updated_at`

func scanChannel(row interface{ Scan(...any) error }) (Channel, error) {
	var x Channel
	var id, dept, bot int64
	var everyone, anyone, people, show, hint, message, number int
	var fallback calling.Destination
	err := row.Scan(&id, &dept, &bot, &x.GuildID, &x.GuildName, &x.ChannelID, &x.ChannelName, &x.Number, &x.Name,
		&everyone, &anyone, &people, &x.pin, &show, &x.MaxMinutes, &x.AloneSeconds, &fallback.Kind, &fallback.ID,
		&x.Welcome, &x.Waiting, &x.MusicClass, &hint,
		&message, &x.PingRole, &x.ControlRole, &number, &x.SoundJoin, &x.SoundLeave, &x.SoundRing, &x.CreatedAt, &x.UpdatedAt)
	if !fallback.IsZero() {
		x.Fallback = &fallback
	}
	x.ID, x.DepartmentID, x.BotID = idText(id), idText(dept), idText(bot)
	x.InsideEveryone, x.OutsideAnyone, x.OutsidePeople, x.ShowCallerName = everyone == 1, anyone == 1, people == 1, show == 1
	x.HasPIN, x.MuteHint, x.Message, x.ShowNumber = x.pin != "", hint == 1, message == 1, number == 1
	x.InsideDepartmentIDs, x.Callers = []string{}, []string{}
	return x, err
}

// lists fills the channels' department and caller lists.
func lists(ctx context.Context, q store.Querier, chans []Channel) error {
	if len(chans) == 0 {
		return nil
	}
	index := map[string]*Channel{}
	for i := range chans {
		index[chans[i].ID] = &chans[i]
	}
	rows, err := q.Query(ctx, `SELECT channel_id, department_id FROM discord_channel_departments ORDER BY channel_id, department_id`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var ch, dept int64
		if err := rows.Scan(&ch, &dept); err != nil {
			rows.Close()
			return err
		}
		if c := index[idText(ch)]; c != nil {
			c.InsideDepartmentIDs = append(c.InsideDepartmentIDs, idText(dept))
		}
	}
	rows.Close()
	rows, err = q.Query(ctx, `SELECT channel_id, number FROM discord_channel_callers ORDER BY channel_id, number`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var ch int64
		var number string
		if err := rows.Scan(&ch, &number); err != nil {
			return err
		}
		if c := index[idText(ch)]; c != nil {
			c.Callers = append(c.Callers, number)
		}
	}
	return rows.Err()
}

// List lists the channels in scope by number.
func List(ctx context.Context, q store.Querier, scope access.Scope, limit, offset int) ([]Channel, int, error) {
	cond, args := scope.SQL("c.department_id")
	var total int
	if err := q.QueryRow(ctx, `SELECT COUNT(*) FROM discord_channels c WHERE `+cond, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count channels: %w", err)
	}
	rows, err := q.Query(ctx, `SELECT `+channelColumns+` FROM discord_channels c WHERE `+cond+
		` ORDER BY length(c.number), c.number LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("list channels: %w", err)
	}
	out := []Channel{}
	for rows.Next() {
		x, err := scanChannel(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		out = append(out, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return out, total, lists(ctx, q, out)
}

// Get reads one channel.
func Get(ctx context.Context, q store.Querier, id int64) (Channel, error) {
	x, err := scanChannel(q.QueryRow(ctx, `SELECT `+channelColumns+` FROM discord_channels c WHERE c.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrChannelNotFound
	}
	if err != nil {
		return x, err
	}
	list := []Channel{x}
	err = lists(ctx, q, list)
	return list[0], err
}

// NewChannel is a channel with the defaults: closed from outside but for
// people's own mobile numbers, no names on Discord, three hours at most, a
// message about each call and a soft sound when a caller joins or leaves.
func NewChannel() Channel {
	return Channel{OutsidePeople: true, MaxMinutes: DefaultMaxMinutes, Welcome: WelcomeStandard, Waiting: WaitMusic, MuteHint: true,
		Message: true, SoundJoin: SoundStandard, SoundLeave: SoundStandard, SoundRing: HearNothing,
		InsideDepartmentIDs: []string{}, Callers: []string{}}
}

// Apply sets what in names. It answers the PIN to set: nil keeps it, ""
// removes it.
func Apply(ctx context.Context, q store.Querier, x *Channel, in ChannelInput) (*string, error) {
	set := func(dst *string, src *string) {
		if src != nil {
			*dst = strings.TrimSpace(*src)
		}
	}
	set(&x.DepartmentID, in.DepartmentID)
	set(&x.BotID, in.BotID)
	server := x.GuildID
	set(&x.GuildID, in.GuildID)
	if x.GuildID != server {
		// Roles belong to one server
		x.PingRole, x.ControlRole = "", ""
	}
	set(&x.PingRole, in.PingRole)
	set(&x.ControlRole, in.ControlRole)
	set(&x.SoundJoin, in.SoundJoin)
	set(&x.SoundLeave, in.SoundLeave)
	set(&x.SoundRing, in.SoundRing)
	if in.Message != nil {
		x.Message = *in.Message
	}
	if in.ShowNumber != nil {
		x.ShowNumber = *in.ShowNumber
	}
	set(&x.ChannelID, in.ChannelID)
	set(&x.Number, in.Number)
	set(&x.Name, in.Name)
	if in.InsideEveryone != nil {
		x.InsideEveryone = *in.InsideEveryone
	}
	if in.InsideDepartmentIDs != nil {
		x.InsideDepartmentIDs = append([]string{}, (*in.InsideDepartmentIDs)...)
	}
	if in.OutsideAnyone != nil {
		x.OutsideAnyone = *in.OutsideAnyone
	}
	if in.OutsidePeople != nil {
		x.OutsidePeople = *in.OutsidePeople
	}
	if in.ShowCallerName != nil {
		x.ShowCallerName = *in.ShowCallerName
	}
	if in.MaxMinutes != nil {
		x.MaxMinutes = *in.MaxMinutes
	}
	set(&x.Welcome, in.Welcome)
	set(&x.Waiting, in.Waiting)
	set(&x.MusicClass, in.MusicClass)
	if in.MuteHint != nil {
		x.MuteHint = *in.MuteHint
	}
	if in.AloneSeconds != nil {
		x.AloneSeconds = *in.AloneSeconds
	}
	if len(in.Fallback) > 0 {
		x.Fallback = nil
		var d *calling.Destination
		if json.Unmarshal(in.Fallback, &d) != nil {
			return nil, calling.ErrDestinationInvalid
		}
		if d != nil && !d.IsZero() {
			x.Fallback = d
		}
	}
	if in.Callers != nil {
		plan, err := calling.Plan(ctx, q)
		if err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		x.Callers = []string{}
		for _, raw := range *in.Callers {
			e, err := plan.Dialled(raw, "")
			if err != nil || !numbering.ValidE164(e) {
				return nil, ErrCallerInvalid
			}
			if !seen[e] {
				seen[e] = true
				x.Callers = append(x.Callers, e)
			}
		}
		sort.Strings(x.Callers)
	}
	if in.PIN == nil {
		return nil, nil
	}
	pin := strings.TrimSpace(*in.PIN)
	if pin != "" {
		if err := checkPIN(pin); err != nil {
			return nil, err
		}
	}
	return &pin, nil
}

// checkPIN takes 4 to 12 digits that are not all the same or a plain run.
func checkPIN(pin string) error {
	if len(pin) < 4 || len(pin) > 12 || strings.Trim(pin, "0123456789") != "" {
		return ErrPINInvalid
	}
	same, up, down := true, true, true
	for i := 1; i < len(pin); i++ {
		same = same && pin[i] == pin[0]
		up = up && pin[i] == pin[i-1]+1
		down = down && pin[i] == pin[i-1]-1
	}
	if same || up || down {
		return ErrPINSimple
	}
	return nil
}

// check checks a channel before it is saved.
func check(ctx context.Context, q store.Querier, x Channel, dept int64) error {
	if err := checkName(x.Name); err != nil {
		return err
	}
	if _, found, err := access.GetDepartment(ctx, q, dept); err != nil {
		return err
	} else if !found {
		return calling.ErrDepartmentInvalid
	}
	if err := calling.CheckInternalNumber(ctx, q, x.Number, dept); err != nil {
		return err
	}
	if !snowflake(x.GuildID) || !snowflake(x.ChannelID) {
		return ErrChannelInvalid
	}
	bot, ok := parseID(x.BotID)
	if !ok {
		return ErrBotNotFound
	}
	if _, err := GetBot(ctx, q, bot); err != nil {
		return err
	}
	if x.MaxMinutes < 0 || x.MaxMinutes > MaxMaxMinutes {
		return ErrMaxMinutes
	}
	if x.AloneSeconds < 0 || x.AloneSeconds > MaxAloneSeconds {
		return ErrAloneSeconds
	}
	if !ValidWelcome(x.Welcome) {
		return ErrWelcome
	}
	if !ValidSound(x.SoundJoin) || !ValidSound(x.SoundLeave) || !ValidSound(x.SoundRing) {
		return ErrWelcome
	}
	if x.PingRole != "" && (!snowflake(x.PingRole) || x.PingRole == x.GuildID) || x.ControlRole != "" && !snowflake(x.ControlRole) {
		return ErrRole
	}
	if err := announcements.Check(ctx, q, dept, x.Welcome, x.SoundJoin, x.SoundLeave, x.SoundRing); errors.Is(err, announcements.ErrInvalid) {
		return ErrWelcome
	} else if err != nil {
		return err
	}
	if !ValidWaiting(x.Waiting) {
		return ErrWaiting
	}
	if x.MusicClass != "" && !reMusicClass.MatchString(x.MusicClass) {
		return ErrMusicClass
	}
	if x.Fallback != nil {
		if x.Fallback.Kind == KindDiscordChannel && x.Fallback.ID == x.ID {
			return calling.ErrDestinationInvalid
		}
		if err := calling.CheckDestination(ctx, q, x.Fallback, dept); err != nil {
			return err
		}
	}
	if len(x.Callers) > MaxCallers {
		return ErrCallerInvalid
	}
	multi, err := access.MultiCompany(ctx, q)
	if err != nil {
		return err
	}
	if multi && x.InsideEveryone {
		// In multi-company mode "everyone" would reach other companies.
		return ErrDepartments
	}
	seen := map[string]bool{}
	for _, v := range x.InsideDepartmentIDs {
		id, ok := parseID(v)
		if !ok || seen[v] {
			return ErrDepartments
		}
		seen[v] = true
		if _, found, err := access.GetDepartment(ctx, q, id); err != nil {
			return err
		} else if !found {
			return ErrDepartments
		}
		if multi && id != dept {
			return ErrDepartments
		}
	}
	return nil
}

// CreateChannel saves a channel with its hashed PIN and takes its number.
func CreateChannel(ctx context.Context, tx *store.Tx, x Channel, pinHash *string, now time.Time) (int64, error) {
	dept, ok := parseID(x.DepartmentID)
	if !ok {
		return 0, calling.ErrDepartmentInvalid
	}
	if err := check(ctx, tx, x, dept); err != nil {
		return 0, err
	}
	if _, taken, err := calling.Lookup(ctx, tx, x.Number); err != nil {
		return 0, err
	} else if taken {
		return 0, calling.ErrNumberTaken
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM discord_channels WHERE channel_id = ?`, x.ChannelID).Scan(&n); err != nil {
		return 0, err
	}
	if n > 0 {
		return 0, ErrChannelTaken
	}
	pin := ""
	if pinHash != nil {
		pin = *pinHash
	}
	bot, _ := parseID(x.BotID)
	fallback := fallbackOf(x)
	id, err := tx.Insert(ctx, `INSERT INTO discord_channels (department_id, bot_id, guild_id, guild_name, channel_id, channel_name, number, name,
		inside_everyone, outside_anyone, outside_people, pin, show_caller_name, max_minutes, alone_seconds, fallback_kind, fallback_id,
		welcome, waiting, music_class, mute_hint, message, ping_role, control_role, show_number, sound_join, sound_leave, sound_ring, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		dept, bot, x.GuildID, x.GuildName, x.ChannelID, x.ChannelName, x.Number, x.Name, boolInt(x.InsideEveryone),
		boolInt(x.OutsideAnyone), boolInt(x.OutsidePeople),
		pin, boolInt(x.ShowCallerName), x.MaxMinutes, x.AloneSeconds, fallback.Kind, fallback.ID,
		x.Welcome, x.Waiting, x.MusicClass, boolInt(x.MuteHint),
		boolInt(x.Message), x.PingRole, x.ControlRole, boolInt(x.ShowNumber), x.SoundJoin, x.SoundLeave, x.SoundRing, store.TimeValue(now), store.TimeValue(now))
	if err != nil {
		return 0, err
	}
	if err := saveLists(ctx, tx, id, x); err != nil {
		return 0, err
	}
	if err := calling.Reserve(ctx, tx, x.Number, KindDiscordChannel, id, dept, func() time.Time { return now }); err != nil {
		return 0, err
	}
	return id, nil
}

func fallbackOf(x Channel) calling.Destination {
	if x.Fallback == nil {
		return calling.Destination{}
	}
	return *x.Fallback
}

func saveLists(ctx context.Context, tx *store.Tx, id int64, x Channel) error {
	if _, err := tx.Exec(ctx, `DELETE FROM discord_channel_departments WHERE channel_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM discord_channel_callers WHERE channel_id = ?`, id); err != nil {
		return err
	}
	for _, v := range x.InsideDepartmentIDs {
		dept, _ := parseID(v)
		if _, err := tx.Exec(ctx, `INSERT INTO discord_channel_departments (channel_id, department_id) VALUES (?, ?)`, id, dept); err != nil {
			return err
		}
	}
	for _, number := range x.Callers {
		if _, err := tx.Exec(ctx, `INSERT INTO discord_channel_callers (channel_id, number) VALUES (?, ?)`, id, number); err != nil {
			return err
		}
	}
	return nil
}

// UpdateChannel saves a channel and moves its number with it. pinHash nil
// keeps the PIN, "" removes it.
func UpdateChannel(ctx context.Context, tx *store.Tx, x Channel, pinHash *string, now time.Time) error {
	id, ok := parseID(x.ID)
	if !ok {
		return ErrChannelNotFound
	}
	dept, ok := parseID(x.DepartmentID)
	if !ok {
		return calling.ErrDepartmentInvalid
	}
	if err := check(ctx, tx, x, dept); err != nil {
		return err
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM discord_channels WHERE channel_id = ? AND id <> ?`, x.ChannelID, id).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrChannelTaken
	}
	if err := calling.Move(ctx, tx, KindDiscordChannel, id, x.Number, dept); err != nil {
		return err
	}
	pin := x.pin
	if pinHash != nil {
		pin = *pinHash
	}
	bot, _ := parseID(x.BotID)
	fallback := fallbackOf(x)
	res, err := tx.Exec(ctx, `UPDATE discord_channels SET department_id = ?, bot_id = ?, guild_id = ?, guild_name = ?, channel_id = ?,
		channel_name = ?, number = ?, name = ?, inside_everyone = ?, outside_anyone = ?, outside_people = ?, pin = ?, show_caller_name = ?, max_minutes = ?,
		alone_seconds = ?, fallback_kind = ?, fallback_id = ?, welcome = ?, waiting = ?, music_class = ?, mute_hint = ?,
		message = ?, ping_role = ?, control_role = ?, show_number = ?, sound_join = ?, sound_leave = ?, sound_ring = ?, updated_at = ? WHERE id = ?`,
		dept, bot, x.GuildID, x.GuildName, x.ChannelID, x.ChannelName, x.Number, x.Name, boolInt(x.InsideEveryone),
		boolInt(x.OutsideAnyone), boolInt(x.OutsidePeople), pin, boolInt(x.ShowCallerName), x.MaxMinutes,
		x.AloneSeconds, fallback.Kind, fallback.ID, x.Welcome, x.Waiting, x.MusicClass, boolInt(x.MuteHint),
		boolInt(x.Message), x.PingRole, x.ControlRole, boolInt(x.ShowNumber), x.SoundJoin, x.SoundLeave, x.SoundRing, store.TimeValue(now), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrChannelNotFound
	}
	return saveLists(ctx, tx, id, x)
}

// DeleteChannel removes a channel, frees its number and lets go of the
// references to it (numbers from outside, rules, menus).
func DeleteChannel(ctx context.Context, tx *store.Tx, id int64) (calling.Released, error) {
	rel, err := calling.ReleaseDestination(ctx, tx, calling.Destination{Kind: KindDiscordChannel, ID: idText(id)})
	if err != nil {
		return rel, err
	}
	res, err := tx.Exec(ctx, `DELETE FROM discord_channels WHERE id = ?`, id)
	if err != nil {
		return rel, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return rel, ErrChannelNotFound
	}
	return rel, calling.Release(ctx, tx, KindDiscordChannel, id)
}

// UsesServer reports whether one of the departments has a channel in the
// Discord server guild. With several companies on this server a Discord
// server belongs to the companies somebody with integration.edit made a
// channel in it for: only there may a department's own admin list its voice
// channels and add more. It asks for the Discord server alone, as every bot
// in it can serve a channel.
func UsesServer(ctx context.Context, q store.Querier, guild string, departments access.Scope) (bool, error) {
	cond, args := departments.SQL("department_id")
	var n int
	err := q.QueryRow(ctx, `SELECT COUNT(*) FROM discord_channels WHERE guild_id = ? AND `+cond, append([]any{guild}, args...)...).Scan(&n)
	return n > 0, err
}

// insideAllowed reports whether people of dept may use the channel, apart
// from their permission.
func (x Channel) insideAllowed(dept int64, multi bool) bool {
	if multi {
		ch, _ := parseID(x.DepartmentID)
		if dept != ch {
			return false
		}
	}
	return x.InsideEveryone || slices.Contains(x.InsideDepartmentIDs, idText(dept)) || x.DepartmentID == idText(dept) && len(x.InsideDepartmentIDs) == 0
}
