package access

import (
	"context"
	"slices"
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/auth"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// section is a console section of panel access: the permission its read
// level stands for and the one its write level stands for. Every
// permission names its section in auth.Permissions.
type section struct {
	Key, Read, Write string
}

// sections is the catalog of panel access, in the console's order.
// The keys are stored in roles and accounts: keep them and their meaning.
var sections = []section{
	{"users", "account.view", "account.edit"},
	{"departments", "department.view", "department.edit"},
	{"roles", "role.view", "role.edit"},
	{"extensions", "extension.view", "extension.edit"},
	{"phones", "device.view", "device.edit"},
	{"office_hours", "officehours.view", "officehours.edit"},
	{"ring_groups", "ringgroup.view", "ringgroup.edit"},
	{"queues", "queue.view", "queue.edit"},
	{"receptionists", "ivr.view", "ivr.edit"},
	{"call_flows", "callflow.view", "callflow.edit"},
	{"prompts", "prompt.view", "prompt.edit"},
	{"phonebook", "phonebook.view", "phonebook.edit"},
	{"trunks", "trunk.view", "trunk.edit"},
	{"numbers", "number.view", "number.edit"},
	{"call_rules", "route.view", "route.edit"},
	{"parking", "parking.view", "parking.edit"},
	{"conferences", "conference.view", "conference.edit"},
	{"live_calls", "call.view", "call.control"},
	{"recordings", "recording.view", "recording.delete"},
	{"voicemail", "voicemail.view", "voicemail.edit"},
	{"fax", "fax.view", "fax.send"},
	{"reports", "report.view", "report.schedule"},
	{"chat", "chat.view", "chat.edit"},
	{"meetings", "meeting.view", "meeting.edit"},
	{"discord", "discord.view", "discord.edit"},
	{"integrations", "integration.view", "integration.edit"},
	{"tokens", "token.create", "token.create"},
	{"audit", "audit.view", ""},
	{"logs", "log.view", ""},
	{"backup", "backup.view", "backup.run"},
	{"settings", "server.config", "server.config"},
}

var sectionByKey = func() map[string]section {
	m := map[string]section{}
	for _, s := range sections {
		m[s.Key] = s
	}
	return m
}()

// ValidSection reports whether key is a section of panel access.
func ValidSection(key string) bool {
	_, ok := sectionByKey[key]
	return ok
}

// SectionKeys lists the sections in order.
func SectionKeys() []string {
	out := make([]string, len(sections))
	for i, s := range sections {
		out[i] = s.Key
	}
	return out
}

// NavArea is one area on the console's left rail (phone, supervisor, admin).
// An area appears only when the account may open at least one entry in it.
type NavArea struct {
	ID      string     `json:"id"`
	Icon    string     `json:"icon"`
	Text    string     `json:"text"`
	Href    string     `json:"href"`
	Entries []NavEntry `json:"entries"`
}

// NavEntry is one entry in an area's flat menu list.
type NavEntry struct {
	ID       string   `json:"id"`
	Href     string   `json:"href"`
	Text     string   `json:"text"`
	Keywords string   `json:"keywords"`
	Tabs     []NavTab `json:"tabs"`
}

// NavTab is a sub-page of an entry, shown as a tab under the page title (or
// in the vertical section list on Settings).
type NavTab struct {
	ID       string `json:"id"`
	Href     string `json:"href"`
	Text     string `json:"text"`
	Keywords string `json:"keywords"`
}

// Translate gives a text of the person's language for a key.
type Translate func(key string) string

type navCheck struct {
	permission     string
	panel          string
	href           string
	supervisorOnly bool
}

type navTabDef struct {
	id, href, textKey, keywords string
	permission, panel           string
	supervisorOnly              bool
	// anyOf grants visibility when any candidate passes; the first passing
	// candidate with a non-empty href supplies the tab's landing address.
	anyOf []navCheck
}

type navEntryDef struct {
	id, href, textKey, keywords string
	permission, panel           string
	queueSupervisor             bool
	// anyOf grants visibility for a flat entry when any candidate passes.
	anyOf []navCheck
	// areaHome is prepended to an area only when at least one other entry
	// of that area is visible.
	areaHome bool
	tabs     []navTabDef
}

type navAreaDef struct {
	id, icon, textKey string
	entries           []navEntryDef
}

// navigation is the console's three areas (Phone, Supervisor, Admin), each
// entry in its flat list, and each entry's sub-pages as tabs.
var navigation = []navAreaDef{
	{
		id: "phone", icon: "phone", textKey: "server.nav.area_phone",
		entries: []navEntryDef{
			{id: "phone-caller", href: "/phone", textKey: "server.nav.area_phone", keywords: "dial pad caller softphone"},
			{id: "phone-chat", href: "/phone/chat/manage", textKey: "server.nav.chat", keywords: "chat messages groups sms"},
			{id: "phone-meetings", href: "/phone/meetings", textKey: "server.nav.meetings", keywords: "video room conference"},
			{id: "phone-queues", href: "/phone/queues", textKey: "server.nav.my_queues", keywords: "agent break login"},
			{id: "phone-status", href: "/phone/status", textKey: "server.nav.my_status", keywords: "forwarding rules dnd pin"},
			{id: "phone-voicemail", href: "/phone/voicemail/manage", textKey: "server.nav.my_voicemail", keywords: "voicemail greetings pin mailbox"},
			{id: "phone-recordings", href: "/phone/recordings", textKey: "server.nav.recordings", keywords: "audio listen"},
			{id: "phone-transcripts", href: "/phone/transcripts", textKey: "server.nav.transcripts", keywords: "speech summary search"},
			{id: "phone-calls", href: "/phone/calls", textKey: "server.nav.call_log", keywords: "history cdr export"},
			{id: "phone-click-to-call", href: "/phone/click-to-call", textKey: "server.nav.click_to_call", keywords: "browser extension pair"},
		},
	},
	{
		id: "supervisor", icon: "supervisor", textKey: "server.nav.area_supervisor",
		entries: []navEntryDef{
			{
				id: "live", href: "/supervisor/live", textKey: "server.nav.entry_live",
				keywords: "live calls queues agents switchboard parking statuses", queueSupervisor: true,
				anyOf: []navCheck{
					{permission: "call.view", panel: "live_calls"},
					{permission: "queue.view", panel: "queues"},
					{permission: "parking.view", panel: "parking"},
					{permission: "presence.view", supervisorOnly: true},
				},
			},
			{id: "wallboard", href: "/supervisor/wallboard", textKey: "server.nav.wallboard", keywords: "kiosk screen display queue", permission: "queue.view", panel: "queues", queueSupervisor: true},
			{
				id: "calls", textKey: "server.nav.entry_calls", keywords: "call log history cdr recordings transcripts faxes fax boxes",
				tabs: []navTabDef{
					{
						id: "call-log", href: "/supervisor/calls", textKey: "server.nav.call_log", keywords: "history cdr export recordings transcripts speech summary",
						anyOf: []navCheck{
							{permission: "call.view", panel: "live_calls"},
							{permission: "recording.view", panel: "recordings"},
							{permission: "voicemail.view", panel: "voicemail"},
						},
					},
					{
						id: "faxes", href: "/supervisor/calls/faxes", textKey: "server.nav.faxes", keywords: "fax pdf send receive",
						anyOf: []navCheck{
							{permission: "fax.view", panel: "fax"},
							// fax.edit is no level of the fax panel; Has still
							// follows the panel's cap
							{permission: "fax.edit"},
						},
					},
					{
						// The boxes are a view of the fax page: one row of tabs
						// for the entry, no second row on the page (#1548)
						id: "fax-boxes", href: "/supervisor/calls/faxes?tab=boxes", textKey: "server.nav.fax_boxes", keywords: "fax box mailbox members numbers",
						anyOf: []navCheck{
							{permission: "fax.view", panel: "fax"},
							{permission: "fax.edit"},
						},
					},
				},
			},
			{id: "reports", href: "/supervisor/reports", textKey: "server.nav.reports", keywords: "statistics analytics schedule csv", permission: "report.view", panel: "reports"},
		},
	},
	{
		id: "admin", icon: "admin", textKey: "server.nav.area_admin",
		entries: []navEntryDef{
			{id: "admin-home", href: "/admin", textKey: "server.nav.entry_home", keywords: "overview start status dashboard", areaHome: true},
			{
				id: "people", textKey: "server.nav.entry_people", keywords: "users accounts extensions departments roles phonebook",
				tabs: []navTabDef{
					{id: "users", href: "/admin/people", textKey: "server.nav.entry_people", keywords: "users accounts login members extensions reachable offline devices voicemail forwarding", permission: "account.view", panel: "users"},
					{id: "departments", href: "/admin/people/departments", textKey: "server.nav.departments", keywords: "groups teams companies", permission: "department.view", panel: "departments"},
					{id: "roles", href: "/admin/people/roles", textKey: "server.nav.roles", keywords: "permissions access", permission: "role.view", panel: "roles"},
					{id: "phonebook", href: "/admin/people/phonebook", textKey: "server.nav.phonebook", keywords: "contacts directory", permission: "phonebook.edit", panel: "phonebook"},
				},
			},
			{
				id: "incoming-calls", textKey: "server.nav.entry_incoming_calls", keywords: "did numbers routing ivr menus office hours queues ring groups voicemail",
				tabs: []navTabDef{
					{id: "numbers", href: "/admin/incoming-calls", textKey: "server.nav.numbers", keywords: "did inbound phone numbers", permission: "number.view", panel: "numbers"},
					{id: "office-hours", href: "/admin/incoming-calls/office-hours", textKey: "server.nav.office_hours", keywords: "schedules holidays business hours", permission: "officehours.view", panel: "office_hours"},
					{id: "menus", href: "/admin/incoming-calls/menus", textKey: "server.nav.menus", keywords: "ivr digital receptionists auto attendant", permission: "ivr.view", panel: "receptionists"},
					{id: "ring-groups", href: "/admin/incoming-calls/ring-groups", textKey: "server.nav.ring_groups", keywords: "hunt group", permission: "ringgroup.view", panel: "ring_groups"},
					{id: "queues", href: "/admin/incoming-calls/queues", textKey: "server.nav.queues", keywords: "call centre agents wait", permission: "queue.edit", panel: "queues"},
					{id: "call-flows", href: "/admin/incoming-calls/call-flows", textKey: "server.nav.call_flows", keywords: "flow designer routing", permission: "callflow.view", panel: "call_flows"},
					{id: "announcements", href: "/admin/incoming-calls/announcements", textKey: "server.nav.announcements", keywords: "prompts audio greetings music on hold moh", permission: "prompt.view", panel: "prompts"},
					{id: "shared-voicemail", href: "/admin/incoming-calls/voicemail", textKey: "server.nav.shared_voicemail", keywords: "mailboxes voicemail boxes", permission: "voicemail.view", panel: "voicemail"},
				},
			},
			{
				id: "lines", textKey: "server.nav.entry_lines", keywords: "trunks sip providers outbound call rules emergency sites bridges",
				tabs: []navTabDef{
					{id: "providers", href: "/admin/lines", textKey: "server.nav.providers", keywords: "sip trunks carrier lines", permission: "trunk.view", panel: "trunks"},
					{id: "outgoing-rules", href: "/admin/lines/outgoing-rules", textKey: "server.nav.outgoing_rules", keywords: "call rules outbound inbound blocked", permission: "route.view", panel: "call_rules"},
					{id: "emergency", href: "/admin/lines/emergency", textKey: "server.nav.emergency", keywords: "112 911 110 emergency route", permission: "route.view", panel: "call_rules"},
					{id: "dial-codes", href: "/admin/lines/dial-codes", textKey: "server.nav.dial_codes", keywords: "feature codes star codes status away pickup park voicemail listen whisper barge", permission: "route.view", panel: "call_rules"},
					{id: "sites", href: "/admin/lines/sites", textKey: "server.nav.sites_links", keywords: "remote sites sbc gateway bridges links inter-pbx other phone systems", permission: "trunk.view", panel: "trunks"},
				},
			},
			{
				id: "devices", textKey: "server.nav.entry_devices", keywords: "desk phones provisioning hot desking paging parking conference rooms",
				tabs: []navTabDef{
					{id: "desk-phones", href: "/admin/devices", textKey: "server.nav.desk_phones", keywords: "phones provisioning yealink snom fanvil", permission: "device.view", panel: "phones"},
					{id: "hot-desking", href: "/admin/devices/hot-desking", textKey: "server.nav.hot_desking", keywords: "shared desk login", permission: "device.view", panel: "phones"},
					{id: "rooms", href: "/admin/devices/rooms", textKey: "server.nav.rooms_and_doors", keywords: "extensions without a person meeting room door station lobby number plan", permission: "extension.view", panel: "extensions"},
					{id: "paging", href: "/admin/devices/paging", textKey: "server.nav.paging", keywords: "paging groups intercom broadcast", permission: "ringgroup.view", panel: "ring_groups"},
					{id: "parking-slots", href: "/admin/devices/parking", textKey: "server.nav.parking_slots", keywords: "parking lots slots", permission: "parking.edit", panel: "parking"},
					{id: "conference-rooms", href: "/admin/devices/conferences", textKey: "server.nav.conference_rooms", keywords: "audio conference bridge pin", permission: "conference.view", panel: "conferences"},
				},
			},
			{
				id: "messaging", textKey: "server.nav.entry_messaging", keywords: "team chat live chat widget sms meetings",
				tabs: []navTabDef{
					{id: "team-chat", href: "/admin/messaging", textKey: "server.nav.team_chat", keywords: "chat settings retention quick replies", permission: "chat.edit", panel: "chat"},
					{id: "live-chat", href: "/admin/messaging/live-chat", textKey: "server.nav.live_chat", keywords: "website widget visitors", permission: "chat.edit", panel: "chat"},
					{id: "sms", href: "/admin/messaging/sms", textKey: "server.nav.sms", keywords: "text messages provider", permission: "chat.edit", panel: "chat"},
					{id: "meetings-admin", href: "/admin/messaging/meetings", textKey: "server.nav.meetings", keywords: "video meetings sfu", permission: "meeting.edit", panel: "meetings"},
					{id: "discord", href: "/admin/messaging/discord", textKey: "server.nav.discord", keywords: "discord voice channels bot dial in", permission: "discord.view", panel: "discord"},
				},
			},
			{
				id: "settings", textKey: "server.nav.settings", keywords: "options configuration system server",
				tabs: []navTabDef{
					{id: "settings-server", href: "/admin/settings/server", textKey: "server.nav.settings_server", keywords: "general appearance branding calling", permission: "server.config", panel: "settings"},
					{id: "settings-network", href: "/admin/settings/network", textKey: "server.nav.settings_network", keywords: "sip ports media tls certificates asterisk phone engine", permission: "server.config", panel: "settings"},
					{
						id: "settings-security", href: "/admin/settings/security", textKey: "server.nav.settings_security", keywords: "sign-in passkeys sso oidc ldap directory attack protection passwords call limits sessions",
						anyOf: []navCheck{
							{permission: "server.config", panel: "settings", href: "/admin/settings/security"},
							{permission: "integration.view", panel: "integrations", href: "/admin/settings/security"},
						},
					},
					{id: "settings-mail", href: "/admin/settings/mail", textKey: "server.nav.settings_mail", keywords: "smtp email outbox fax", permission: "server.config", panel: "settings"},
					{
						id: "settings-recording", href: "/admin/settings/recording", textKey: "server.nav.settings_recording", keywords: "recordings rules speech transcription",
						anyOf: []navCheck{
							{permission: "server.config", panel: "settings", href: "/admin/settings/recording"},
							{permission: "recording.edit", panel: "recordings", href: "/admin/settings/recording"},
						},
					},
					{
						id: "settings-backup", href: "/admin/settings/backup", textKey: "server.nav.settings_backup", keywords: "backups restore updates storage alerts mail texts standby",
						anyOf: []navCheck{
							{permission: "backup.view", panel: "backup", href: "/admin/settings/backup"},
							{permission: "server.config", panel: "settings", href: "/admin/settings/backup"},
						},
					},
					{
						id: "settings-integrations", href: "/admin/settings/integrations", textKey: "server.nav.settings_integrations", keywords: "webhooks lookup providers api tokens developer mcp click to call",
						anyOf: []navCheck{
							{permission: "integration.view", panel: "integrations", href: "/admin/settings/integrations"},
							{permission: "token.create", panel: "tokens", href: "/admin/settings/integrations"},
							{permission: "server.config", panel: "settings", href: "/admin/settings/integrations"},
						},
					},
					{
						id: "settings-logs", href: "/admin/settings/logs", textKey: "server.nav.settings_logs", keywords: "audit log event log retention",
						anyOf: []navCheck{
							{permission: "audit.view", panel: "audit", href: "/admin/settings/logs"},
							{permission: "log.view", panel: "logs", href: "/admin/settings/logs"},
						},
					},
				},
			},
		},
	},
}

// panelPages ties each console address prefix to its panel access section.
// Longest matching prefix wins (as in web-ui session.svelte.ts sectionAt).
var panelPages = []PanelPage{
	// Admin > People
	{Path: "/admin/people", Section: "users"},
	{Prefix: "/admin/people/users", Section: "users"},
	{Prefix: "/admin/people/departments", Section: "departments"},
	{Prefix: "/admin/people/roles", Section: "roles"},
	{Prefix: "/admin/people/phonebook", Section: "phonebook"},
	// Admin > Incoming calls
	{Path: "/admin/incoming-calls", Section: "numbers"},
	{Prefix: "/admin/incoming-calls/numbers", Section: "numbers"},
	{Prefix: "/admin/incoming-calls/office-hours", Section: "office_hours"},
	{Prefix: "/admin/incoming-calls/menus", Section: "receptionists"},
	{Prefix: "/admin/incoming-calls/ring-groups", Section: "ring_groups"},
	{Prefix: "/admin/incoming-calls/queues", Section: "queues"},
	{Prefix: "/admin/incoming-calls/call-flows", Section: "call_flows"},
	{Prefix: "/admin/incoming-calls/announcements", Section: "prompts"},
	{Prefix: "/admin/incoming-calls/voicemail", Section: "voicemail"},
	// Admin > Lines
	{Path: "/admin/lines", Section: "trunks"},
	{Prefix: "/admin/lines/providers", Section: "trunks"},
	{Prefix: "/admin/lines/outgoing-rules", Section: "call_rules"},
	{Prefix: "/admin/lines/emergency", Section: "call_rules"},
	{Prefix: "/admin/lines/dial-codes", Section: "call_rules"},
	{Prefix: "/admin/lines/sites", Section: "trunks"},
	{Prefix: "/admin/lines/links", Section: "trunks"},
	// Admin > Devices (base prefix covers /admin/devices, /phones/[id], /[id]/keys, /hot-desking)
	{Prefix: "/admin/devices", Section: "phones"},
	{Prefix: "/admin/devices/rooms", Section: "extensions"},
	{Prefix: "/admin/devices/paging", Section: "ring_groups"},
	{Prefix: "/admin/devices/parking", Section: "parking"},
	{Prefix: "/admin/devices/conferences", Section: "conferences"},
	// Admin > Messaging
	{Prefix: "/admin/messaging", Section: "chat"},
	{Prefix: "/admin/messaging/meetings", Section: "meetings"},
	{Prefix: "/admin/messaging/discord", Section: "discord"},
	// Admin > Settings (multi-panel sections enforce per-group panel access in the page)
	{Prefix: "/admin/settings/server", Section: "settings"},
	{Prefix: "/admin/settings/network", Section: "settings"},
	{Prefix: "/admin/settings/mail", Section: "settings"},
	// Supervisor (Live and Calls combine multiple panel-controlled views,
	// so each section enforces its own panel access.)
	{Prefix: "/supervisor/wallboard", Section: "queues"},
	{Prefix: "/supervisor/calls/faxes", Section: "fax"},
	{Prefix: "/supervisor/reports", Section: "reports"},
}

func checkAllowed(g *Grants, permission, panel string) bool {
	if permission != "" && !g.Has(permission) {
		return false
	}
	if panel != "" && g.PanelLevel(panel) == LevelNone {
		return false
	}
	return true
}

// HasSupervisorRole reports whether g holds any live-supervision or
// department-calls permission beyond plain-user presence/directory viewing.
func HasSupervisorRole(g *Grants) bool {
	for _, c := range []navCheck{
		{permission: "call.view", panel: "live_calls"},
		{permission: "queue.view", panel: "queues"},
		{permission: "parking.view", panel: "parking"},
		{permission: "recording.view", panel: "recordings"},
		{permission: "fax.view", panel: "fax"},
		{permission: "report.view", panel: "reports"},
		{permission: "status.edit"},
		{permission: "forwarding.edit"},
	} {
		if checkAllowed(g, c.permission, c.panel) {
			return true
		}
	}
	return false
}

func checkMatch(g *Grants, c navCheck) bool {
	if c.supervisorOnly && !HasSupervisorRole(g) {
		return false
	}
	return checkAllowed(g, c.permission, c.panel)
}

func tabVisible(g *Grants, td navTabDef) (string, bool) {
	if len(td.anyOf) > 0 {
		for _, c := range td.anyOf {
			if checkMatch(g, c) {
				href := c.href
				if href == "" {
					href = td.href
				}
				return href, true
			}
		}
		return "", false
	}
	if td.supervisorOnly && !HasSupervisorRole(g) {
		return "", false
	}
	if !checkAllowed(g, td.permission, td.panel) {
		return "", false
	}
	return td.href, true
}

func entryVisible(g *Grants, e navEntryDef, supervisesQueue bool) bool {
	if e.queueSupervisor && supervisesQueue {
		return true
	}
	if len(e.anyOf) > 0 {
		for _, c := range e.anyOf {
			if checkMatch(g, c) {
				return true
			}
		}
		return false
	}
	return checkAllowed(g, e.permission, e.panel)
}

// AccountNav is the navigation and panel policy of the console's first
// load. A person whose extension supervises a queue also gets Live and
// Wallboard and may open the wallboard pages, unless their panel access
// hides queues. The owner gets no panel policy.
func AccountNav(ctx context.Context, db store.Querier, grants *Grants, translate Translate) ([]NavArea, *PanelPolicy, error) {
	if grants.Owner {
		return Nav(grants, translate), nil, nil
	}
	policy := Panel(grants)
	var supervisesQueue bool
	if grants.ActsForSelf() && grants.allowed("queue.view") && !grants.Has("queue.view") {
		err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM extensions e
			JOIN queue_supervisors s ON s.extension_id = e.id WHERE e.account_id = ?)`, grants.AccountID).Scan(&supervisesQueue)
		if err != nil {
			return nil, nil, err
		}
	}
	if supervisesQueue {
		policy.Pages = slices.DeleteFunc(policy.Pages, func(page PanelPage) bool {
			return page.Prefix == "/supervisor/wallboard"
		})
	}
	return nav(grants, translate, supervisesQueue), &policy, nil
}

// Nav builds the navigation the account sees: each area with at least one
// visible entry, each entry with its visible tabs. Texts come from t.
func Nav(g *Grants, t Translate) []NavArea {
	return nav(g, t, false)
}

func nav(g *Grants, t Translate, supervisesQueue bool) []NavArea {
	out := []NavArea{}
	for _, a := range navigation {
		var home *navEntryDef
		entries := []NavEntry{}
		for i := range a.entries {
			e := a.entries[i]
			if e.areaHome {
				cp := e
				home = &cp
				continue
			}
			if len(e.tabs) > 0 {
				tabs := []NavTab{}
				for _, td := range e.tabs {
					href, ok := tabVisible(g, td)
					if !ok {
						continue
					}
					tabs = append(tabs, NavTab{
						ID:       td.id,
						Href:     href,
						Text:     t(td.textKey),
						Keywords: td.keywords,
					})
				}
				if len(tabs) == 0 {
					continue
				}
				entries = append(entries, NavEntry{
					ID:       e.id,
					Href:     tabs[0].Href,
					Text:     t(e.textKey),
					Keywords: e.keywords,
					Tabs:     tabs,
				})
				continue
			}
			if !entryVisible(g, e, supervisesQueue) {
				continue
			}
			entries = append(entries, NavEntry{
				ID:       e.id,
				Href:     e.href,
				Text:     t(e.textKey),
				Keywords: e.keywords,
				Tabs:     []NavTab{},
			})
		}
		if len(entries) == 0 {
			continue
		}
		if home != nil {
			entries = append([]NavEntry{{
				ID:       home.id,
				Href:     home.href,
				Text:     t(home.textKey),
				Keywords: home.keywords,
				Tabs:     []NavTab{},
			}}, entries...)
		}
		out = append(out, NavArea{
			ID:      a.id,
			Icon:    a.icon,
			Text:    t(a.textKey),
			Href:    entries[0].Href,
			Entries: entries,
		})
	}
	return out
}

// NavKeys lists every language key Nav uses, for the language file test.
func NavKeys() []string {
	seen := map[string]bool{}
	var out []string
	add := func(k string) {
		if k != "" && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, a := range navigation {
		add(a.textKey)
		for _, e := range a.entries {
			add(e.textKey)
			for _, td := range e.tabs {
				add(td.textKey)
			}
		}
	}
	return out
}

// PanelPolicy is the panel access policy as the bootstrap answers it.
type PanelPolicy struct {
	Sections map[string]Level `json:"sections"`
	Pages    []PanelPage      `json:"pages"`
	Catalog  []CatalogEntry   `json:"catalog"`
}

// PanelPage ties a console address to its section: Path exact or Prefix
// with its sub-pages.
type PanelPage struct {
	Path    string `json:"path,omitempty"`
	Prefix  string `json:"prefix,omitempty"`
	Section string `json:"section"`
}

// CatalogEntry is a section with the permissions its levels stand for.
type CatalogEntry struct {
	Key   string  `json:"key"`
	Read  *string `json:"read"`
	Write *string `json:"write"`
}

// Panel is the account's panel access policy.
func Panel(g *Grants) PanelPolicy {
	p := PanelPolicy{Sections: map[string]Level{}}
	for _, s := range sections {
		p.Sections[s.Key] = g.PanelLevel(s.Key)
		e := CatalogEntry{Key: s.Key}
		if s.Read != "" {
			r := s.Read
			e.Read = &r
		}
		if s.Write != "" {
			w := s.Write
			e.Write = &w
		}
		p.Catalog = append(p.Catalog, e)
	}
	p.Pages = make([]PanelPage, len(panelPages))
	copy(p.Pages, panelPages)
	return p
}

// SectionOf is the section of a permission, "" for none.
func SectionOf(permission string) string {
	p, _ := auth.Lookup(permission)
	return p.Section
}

// KeyForPage converts a hyphenated id into a server.nav key suffix.
func KeyForPage(id string) string {
	return "server.nav." + strings.ReplaceAll(id, "-", "_")
}
