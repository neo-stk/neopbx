package discordfake

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// The chat of a voice channel: the messages the bot writes and edits, the
// buttons under them, presses by people with roles, and what Discord refuses.

// PermSendMessages is the permission to write into a channel's chat.
const PermSendMessages = 1 << 11

// The fake server's roles people can have.
const (
	RoleSupport = "1400000000000000002" // may be mentioned
	RoleSilent  = "1400000000000000003" // may not
)

// Role is a role of a server.
type Role struct {
	ID, Name             string
	Mentionable, Managed bool
	Position             int
}

func defaultRoles() []Role {
	return []Role{{ID: RoleSupport, Name: "Support team", Mentionable: true, Position: 3}, {ID: RoleSilent, Name: "Visitors", Position: 2},
		{ID: botRoleID, Name: "NeoPBX test", Managed: true, Position: 1}}
}

// Button is a button under a message.
type Button struct {
	ID    string `json:"custom_id"`
	Label string `json:"label"`
	Style int    `json:"style"`
}

// Message is a message of the bot as it stands now.
type Message struct {
	ID, Channel, Content string
	Buttons              []Button
	// Pings are the roles the message notified when it was written.
	Pings []string
	// Contents is every content it had, the first one first.
	Contents []string
	// Raw is the last body the bot sent.
	Raw json.RawMessage
}

// Answer is how the bot answered a press.
type Answer struct {
	Type int
	// Text is a message, Private when only the person who pressed sees it.
	Text    string
	Private bool
	After   time.Duration
}

type press struct {
	at      time.Time
	message string
	answer  chan Answer
}

type chat struct {
	seq      int
	messages []*Message
	presses  map[string]*press
	// limited answers that many of the next writes with 429.
	limited int
	held    chan struct{}
}

// Messages are the bot's messages, the oldest first.
func (f *Fake) Messages() []Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Message, 0, len(f.chat.messages))
	for _, m := range f.chat.messages {
		c := *m
		c.Buttons, c.Contents, c.Pings = slices.Clone(m.Buttons), slices.Clone(m.Contents), slices.Clone(m.Pings)
		out = append(out, c)
	}
	return out
}

// LimitWrites answers the bot's next n messages and edits with 429, to be
// tried again after a moment.
func (f *Fake) LimitWrites(n int) {
	f.mu.Lock()
	f.chat.limited = n
	f.mu.Unlock()
}

// HoldWrites lets the bot's messages and edits wait until release: a Discord
// that is slow.
func (f *Fake) HoldWrites() (release func()) {
	held := make(chan struct{})
	f.mu.Lock()
	f.chat.held = held
	f.mu.Unlock()
	return func() {
		f.mu.Lock()
		if f.chat.held == held {
			f.chat.held = nil
			close(held)
		}
		f.mu.Unlock()
	}
}

// Press lets a person with roles press a button under a message, as Discord
// tells the bot, and waits for its answer; one that takes longer than three
// seconds is none, as in Discord.
func (f *Fake) Press(messageID, buttonID, userID string, roles ...string) (Answer, error) {
	return f.PressWith(messageID, buttonID, userID, roles, nil)
}

// PressWith is Press with a last change to the interaction, for one that is
// not what it seems.
func (f *Fake) PressWith(messageID, buttonID, userID string, roles []string, change func(map[string]any)) (Answer, error) {
	f.mu.Lock()
	f.chat.seq++
	id := fmt.Sprintf("17000000000000%05d", f.chat.seq)
	token := "fake-interaction-token-" + id
	channel := ""
	for _, m := range f.chat.messages {
		if m.ID == messageID {
			channel = m.Channel
		}
	}
	p := &press{at: time.Now(), message: messageID, answer: make(chan Answer, 1)}
	f.chat.presses[id+"/"+token] = p
	gws := f.gatewaysLocked()
	f.mu.Unlock()
	if roles == nil {
		roles = []string{}
	}
	d := map[string]any{"id": id, "application_id": AppID, "type": 3, "token": token, "version": 1, "guild_id": GuildID, "channel_id": channel,
		"member":  map[string]any{"user": map[string]any{"id": userID, "username": "someone"}, "roles": roles, "permissions": "0"},
		"message": map[string]any{"id": messageID, "channel_id": channel}, "data": map[string]any{"component_type": 2, "id": 2, "custom_id": buttonID}}
	if change != nil {
		change(d)
	}
	for _, g := range gws {
		g.dispatch("INTERACTION_CREATE", d)
	}
	select {
	case a := <-p.answer:
		return a, nil
	case <-time.After(3 * time.Second):
		return Answer{}, fmt.Errorf("the bot did not answer the press of %s within three seconds", buttonID)
	}
}

// serveChat answers the REST calls of messages and interactions; it reports
// false for others.
func (f *Fake) serveChat(w http.ResponseWriter, r *http.Request, parts []string) bool {
	switch {
	case len(parts) == 4 && parts[0] == "interactions" && parts[3] == "callback" && r.Method == http.MethodPost:
		f.answered(w, r, parts[1]+"/"+parts[2])
	case len(parts) >= 3 && parts[0] == "channels" && parts[2] == "messages" && (r.Method == http.MethodPost && len(parts) == 3 || r.Method == http.MethodPatch && len(parts) == 4):
		f.write(w, r, parts)
	default:
		return false
	}
	return true
}

type messageBody struct {
	Content  *string `json:"content"`
	Mentions *struct {
		Parse []string `json:"parse"`
		Roles []string `json:"roles"`
	} `json:"allowed_mentions"`
	Flags      int `json:"flags"`
	Components *[]struct {
		Type       int      `json:"type"`
		Components []Button `json:"components"`
	} `json:"components"`
}

func (b messageBody) buttons() []Button {
	out := []Button{}
	if b.Components != nil {
		for _, row := range *b.Components {
			out = append(out, row.Components...)
		}
	}
	return out
}

// write is a new message or an edit, with the limits of Discord's
// documentation.
func (f *Fake) write(w http.ResponseWriter, r *http.Request, parts []string) {
	raw, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	held := f.chat.held
	f.mu.Unlock()
	if held != nil {
		select {
		case <-held:
		case <-r.Context().Done():
			return
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.chat.limited > 0 {
		f.chat.limited--
		writeJSON(w, 429, map[string]any{"message": "You are being rate limited.", "retry_after": 0.05, "global": false})
		return
	}
	guild := ""
	for id := range f.guilds {
		if f.channel(id, parts[1]) != nil {
			guild = id
		}
	}
	if guild == "" {
		writeJSON(w, 404, map[string]any{"code": 10003, "message": "Unknown Channel"})
		return
	}
	perms := f.botPerms(guild, parts[1])
	if perms&PermViewChannel == 0 || perms&PermConnect == 0 {
		writeJSON(w, 403, map[string]any{"code": 50001, "message": "Missing Access"})
		return
	}
	var b messageBody
	if json.Unmarshal(raw, &b) != nil || b.Content != nil && len([]rune(*b.Content)) > 2000 {
		writeJSON(w, 400, map[string]any{"code": 50035, "message": "Invalid Form Body"})
		return
	}
	seen := map[string]bool{}
	for _, x := range b.buttons() {
		if x.ID == "" || len(x.ID) > 100 || len([]rune(x.Label)) > 80 || seen[x.ID] {
			writeJSON(w, 400, map[string]any{"code": 50035, "message": "Invalid Form Body"})
			return
		}
		seen[x.ID] = true
	}
	var m *Message
	if r.Method == http.MethodPost {
		if perms&PermSendMessages == 0 {
			writeJSON(w, 403, map[string]any{"code": 50013, "message": "Missing Permissions"})
			return
		}
		f.chat.seq++
		m = &Message{ID: fmt.Sprintf("16000000000001%05d", f.chat.seq), Channel: parts[1], Pings: f.pings(b)}
		f.chat.messages = append(f.chat.messages, m)
	} else {
		for _, x := range f.chat.messages {
			if x.ID == parts[3] && x.Channel == parts[1] {
				m = x
			}
		}
		if m == nil {
			writeJSON(w, 404, map[string]any{"code": 10008, "message": "Unknown Message"})
			return
		}
	}
	if b.Content != nil {
		m.Content = *b.Content
		m.Contents = append(m.Contents, m.Content)
	}
	if b.Components != nil {
		m.Buttons = b.buttons()
	}
	m.Raw = raw
	writeJSON(w, 200, map[string]any{"id": m.ID, "channel_id": m.Channel, "content": m.Content})
}

// pings are the roles a new message notifies: named in the content, allowed
// by the message, and roles that may be mentioned.
func (f *Fake) pings(b messageBody) []string {
	var out []string
	if b.Content == nil {
		return nil
	}
	all := b.Mentions == nil || slices.Contains(b.Mentions.Parse, "roles")
	if (b.Mentions == nil || slices.Contains(b.Mentions.Parse, "everyone")) && strings.Contains(*b.Content, "@everyone") {
		out = append(out, "everyone")
	}
	for _, r := range f.roles {
		if strings.Contains(*b.Content, "<@&"+r.ID+">") && r.Mentionable && (all || slices.Contains(b.Mentions.Roles, r.ID)) {
			out = append(out, r.ID)
		}
	}
	return out
}

func (f *Fake) answered(w http.ResponseWriter, r *http.Request, key string) {
	var b struct {
		Type int         `json:"type"`
		Data messageBody `json:"data"`
	}
	_ = json.NewDecoder(r.Body).Decode(&b)
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.chat.presses[key]
	if p == nil || time.Since(p.at) > 3*time.Second {
		writeJSON(w, 404, map[string]any{"code": 10062, "message": "Unknown interaction"})
		return
	}
	delete(f.chat.presses, key)
	a := Answer{Type: b.Type, Private: b.Data.Flags&64 != 0, After: time.Since(p.at)}
	if b.Data.Content != nil {
		a.Text = *b.Data.Content
	}
	if b.Type == 7 {
		for _, m := range f.chat.messages {
			if m.ID == p.message && b.Data.Components != nil {
				m.Buttons = b.Data.buttons()
			}
		}
	}
	p.answer <- a
	w.WriteHeader(http.StatusNoContent)
}

func (f *Fake) rolesJSON(g *Guild) []map[string]any {
	out := []map[string]any{{"id": g.ID, "name": "@everyone", "permissions": "0", "position": 0}}
	for _, r := range f.roles {
		perms := "0"
		if r.ID == botRoleID {
			perms = fmt.Sprint(g.BotPerms)
		}
		out = append(out, map[string]any{"id": r.ID, "name": r.Name, "permissions": perms, "position": r.Position, "managed": r.Managed, "mentionable": r.Mentionable})
	}
	return out
}

// RemoveRole deletes a role of the server, as an admin there would.
func (f *Fake) RemoveRole(guild, role string) {
	f.mu.Lock()
	f.roles = slices.DeleteFunc(f.roles, func(r Role) bool { return r.ID == role })
	gws := f.gatewaysLocked()
	f.mu.Unlock()
	for _, g := range gws {
		g.dispatch("GUILD_ROLE_DELETE", map[string]any{"guild_id": guild, "role_id": role})
	}
}
