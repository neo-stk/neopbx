package auth

import (
	"slices"
	"sort"
)

// Permission is one thing an account may do, named with dots
// ("extension.edit"). Every permission the server checks is in
// Permissions; a route names one with d.RequirePermission or asks the
// account's grants (console/access) for one in a department.
type Permission struct {
	Name string
	// Section is the console section the permission belongs to, the key
	// panel access counts it under ("" for none: metrics.view).
	Section string
	// System marks a permission that counts only from a system role
	// (owner, system admin, a custom role based on system admin). A
	// department role never holds it, whatever its overrides say.
	System bool
	// About says in English what it allows, for docs/accounts.md and the
	// API's permission list.
	About string
}

// Permissions is every permission, in the order of docs/accounts.md. Later
// parts use these names; a new one goes here, into a role's defaults and
// into the docs in the same change.
var Permissions = []Permission{
	{"account.view", "users", false, "See the accounts of a department."},
	{"account.create", "users", false, "Add accounts to a department."},
	{"account.edit", "users", false, "Change accounts: names, contact, status, password links, second factor."},
	{"account.delete", "users", false, "Delete accounts."},
	{"account.sessions", "users", false, "See and end other people's sessions."},
	{"account.impersonate", "users", true, "Sign in as another account (step-up first)."},
	{"department.view", "departments", false, "See departments and their members."},
	{"department.create", "departments", true, "Add departments."},
	{"department.edit", "departments", false, "Change a department's settings."},
	{"department.delete", "departments", true, "Delete empty departments."},
	{"department.members", "departments", false, "Add and remove members of a department."},
	{"role.view", "roles", false, "See roles and their permissions."},
	{"role.assign", "roles", false, "Give department roles up to one's own rank."},
	{"role.edit", "roles", true, "Change role permissions, panel access and custom roles."},
	{"extension.view", "extensions", false, "See extensions."},
	{"extension.edit", "extensions", false, "Add and change extensions."},
	{"extension.delete", "extensions", false, "Delete extensions."},
	{"door.edit", "extensions", false, "Set up door stations: the code, the camera and who may open the door; also needed to give an extension of a door's list to somebody or to set up a phone for it."},
	{"device.view", "phones", false, "See phones and other devices."},
	{"device.edit", "phones", false, "Add, change, provision and restart devices."},
	{"presence.view", "", false, "See the status and presence of others."},
	{"status.edit", "", false, "Set the status of others."},
	{"forwarding.edit", "", false, "Change the forwarding, exceptions and status schedule of others."},
	{"officehours.view", "office_hours", false, "See office hours and holidays."},
	{"officehours.edit", "office_hours", false, "Change office hours and holidays."},
	{"officehours.override", "office_hours", false, "Switch a department to open, closed or break by hand."},
	{"ringgroup.view", "ring_groups", false, "See ring groups."},
	{"ringgroup.edit", "ring_groups", false, "Change ring groups."},
	{"queue.view", "queues", false, "See queues, their agents and the wallboard."},
	{"queue.edit", "queues", false, "Change queues."},
	{"queue.agents", "queues", false, "Log agents in and out of queues."},
	{"ivr.view", "receptionists", false, "See digital receptionists."},
	{"ivr.edit", "receptionists", false, "Change digital receptionists."},
	{"callflow.view", "call_flows", false, "See call flows."},
	{"callflow.edit", "call_flows", false, "Change call flows."},
	{"prompt.view", "prompts", false, "See prompts and prompt sets."},
	{"prompt.edit", "prompts", false, "Upload and change prompts."},
	{"phonebook.view", "phonebook", false, "See the company phonebook."},
	{"phonebook.edit", "phonebook", false, "Change the company phonebook."},
	{"lookup.search", "phonebook", false, "Search lookup providers and add contacts."},
	{"trunk.view", "trunks", false, "See trunks and bridges."},
	{"trunk.edit", "trunks", true, "Add and change trunks and bridges."},
	{"number.view", "numbers", false, "See numbers (DIDs)."},
	{"number.edit", "numbers", false, "Assign and change numbers."},
	{"route.view", "call_rules", false, "See inbound and outbound rules."},
	{"route.edit", "call_rules", false, "Change inbound and outbound rules."},
	{"parking.view", "parking", false, "See parking slots and the calls parked on them."},
	{"parking.edit", "parking", false, "Add and change parking slots."},
	{"conference.view", "conferences", false, "See conference rooms and who is in them."},
	{"conference.edit", "conferences", false, "Add and change conference rooms and their PINs."},
	{"conference.moderate", "conferences", false, "Mute, remove and call in people, lock and end conferences."},
	{"call.view", "live_calls", false, "See the calls of others, live and in the log."},
	{"call.control", "live_calls", false, "Pick up, transfer, divert, park and end the calls of others."},
	{"call.listen", "live_calls", false, "Listen, whisper and barge in."},
	{"recording.view", "recordings", false, "Play and download the recordings of others."},
	{"recording.delete", "recordings", false, "Delete recordings."},
	{"recording.edit", "recordings", false, "Change recording rules: which calls are recorded and how."},
	{"voicemail.view", "voicemail", false, "Listen to the voicemail of others and shared boxes."},
	{"voicemail.edit", "voicemail", false, "Change voicemail boxes and greetings of others."},
	{"fax.view", "fax", false, "See received and sent faxes of others."},
	{"fax.send", "fax", false, "Send faxes from the console."},
	{"fax.edit", "fax", false, "Change fax boxes of a department."},
	{"report.view", "reports", false, "Run call, queue and chat reports."},
	{"report.schedule", "reports", false, "Schedule reports by mail."},
	{"chat.view", "chat", false, "See shared chats and conversations of the department."},
	{"chat.edit", "chat", false, "Change chat channels, live chat and SMS settings."},
	{"meeting.view", "meetings", false, "See video meetings."},
	{"meeting.edit", "meetings", false, "Change meeting settings."},
	{"discord.view", "discord", false, "See Discord channels and who is in them."},
	{"discord.edit", "discord", false, "Add and change Discord channels and who may call into them; end calls into them."},
	{"discord.use", "", false, "Call into Discord channels that let one's department in."},
	{"integration.view", "integrations", true, "See webhooks, lookup providers, LDAP and OIDC."},
	{"integration.edit", "integrations", true, "Change webhooks, lookup providers, LDAP and OIDC."},
	{"token.create", "tokens", false, "Make API tokens with one's own permissions."},
	{"token.manage", "tokens", true, "See and revoke everyone's API tokens."},
	{"audit.view", "audit", false, "Read the audit log."},
	{"log.view", "logs", true, "Read the event and activity logs."},
	{"backup.view", "backup", true, "See backups and their schedule."},
	{"backup.run", "backup", true, "Make backups and download them without keys, and change the schedule."},
	{"backup.restore", "backup", true, "Make and download backups with keys, upload backups and restore them, and manage backup targets."},
	{"server.config", "settings", true, "Change the server's settings, security and updates."},
	{"theme.manage", "settings", true, "Install, activate and remove theme packages, directories and trusted keys."},
	{"theme.department", "departments", false, "Pick and configure the department theme shown after sign-in."},
	{"server.ssh", "settings", true, "Switch SSH on the VM image on, which gives root on the machine."},
	{"metrics.view", "", true, "Read GET /metrics."},
}

var permissionIndex = func() map[string]Permission {
	m := make(map[string]Permission, len(Permissions))
	for _, p := range Permissions {
		if _, dup := m[p.Name]; dup {
			panic("auth: permission " + p.Name + " twice")
		}
		m[p.Name] = p
	}
	return m
}()

// Lookup is the permission of that name.
func Lookup(name string) (Permission, bool) {
	p, ok := permissionIndex[name]
	return p, ok
}

// AllPermissionNames is every permission's name, sorted.
func AllPermissionNames() []string {
	out := make([]string, 0, len(Permissions))
	for _, p := range Permissions {
		out = append(out, p.Name)
	}
	sort.Strings(out)
	return out
}

// Set is a set of permission names.
type Set map[string]bool

// NewSet makes a set of names.
func NewSet(names ...string) Set {
	s := Set{}
	for _, n := range names {
		s[n] = true
	}
	return s
}

// Has reports whether the set holds name.
func (s Set) Has(name string) bool { return s[name] }

// Names lists the set, sorted.
func (s Set) Names() []string {
	out := make([]string, 0, len(s))
	for n, ok := range s {
		if ok {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// Clone copies the set.
func (s Set) Clone() Set {
	out := make(Set, len(s))
	for n, ok := range s {
		if ok {
			out[n] = true
		}
	}
	return out
}

// Intersect keeps only the names other holds too.
func (s Set) Intersect(other Set) Set {
	out := Set{}
	for n, ok := range s {
		if ok && other[n] {
			out[n] = true
		}
	}
	return out
}

// departmentPermissions is every permission a department role may hold.
func departmentPermissions() []string {
	var out []string
	for _, p := range Permissions {
		if !p.System {
			out = append(out, p.Name)
		}
	}
	return out
}

// without is names minus drop.
func without(names []string, drop ...string) []string {
	var out []string
	for _, n := range names {
		if !slices.Contains(drop, n) {
			out = append(out, n)
		}
	}
	return out
}
