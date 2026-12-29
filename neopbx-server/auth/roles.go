package auth

import "regexp"

// The built-in roles. Owner and system admin are system roles, held on
// the account and valid in every department. The other four are
// department roles, held through a membership and valid in that
// department only.
const (
	RoleOwner        = "owner"
	RoleSystemAdmin  = "system_admin"
	RoleManager      = "manager"
	RoleGroupAdmin   = "group_admin"
	RoleReceptionist = "receptionist"
	RoleUser         = "user"
)

// Role is a built-in role.
type Role struct {
	Key string
	// System says the role is held on the account, not in a department.
	System bool
	// Rank orders the roles: an account may give a role only below its
	// own rank in that department (owner may give every role), and may
	// manage only accounts whose rank is below its own.
	Rank int
	// Defaults are the permissions the role has before overrides.
	Defaults []string
	// Ceiling is every permission the role may hold: an override that
	// grants one outside it is refused, and panel access never lifts a
	// section above what these allow.
	Ceiling []string
	// Fixed roles take no overrides (owner holds everything).
	Fixed bool
}

// adminOnly are the department permissions that only manager and group
// admin may be given. door.edit is one no department role has by default:
// whoever holds it decides who gets into the building, themselves included
// (#1197).
var adminOnly = []string{
	"account.create", "account.edit", "account.delete", "account.sessions",
	"role.assign", "department.edit", "department.members",
	"call.listen", "recording.delete", "audit.view", "fax.edit", "door.edit", "theme.department",
}

var all = func() []string {
	out := make([]string, 0, len(Permissions))
	for _, p := range Permissions {
		out = append(out, p.Name)
	}
	return out
}()

// Roles are the built-in roles from the highest rank down. The defaults of
// the department roles are nested: each holds everything the ones below it hold,
// so whoever may give one gives nothing they do not have (access.CanAssign).
var Roles = []Role{
	{Key: RoleOwner, System: true, Rank: 100, Defaults: all, Ceiling: all, Fixed: true},
	{Key: RoleSystemAdmin, System: true, Rank: 90,
		// backup.restore is the owner's: a backup with keys holds the server
		// secret, and a restore replaces every account, the owner too (#263).
		// server.ssh too: SSH on the VM image gives root on the machine (#820)
		Defaults: without(all, "recording.view", "recording.delete", "report.view", "report.schedule", "call.listen", "backup.restore", "server.ssh"),
		Ceiling:  all},
	{Key: RoleManager, Rank: 40, Ceiling: departmentPermissions(), Defaults: []string{
		"account.view", "account.create", "account.edit", "account.delete", "account.sessions",
		"department.view", "department.edit", "department.members", "theme.department", "role.view", "role.assign",
		"extension.view", "extension.edit", "extension.delete", "device.view", "device.edit",
		"presence.view", "status.edit", "forwarding.edit", "officehours.view", "officehours.edit", "officehours.override",
		"ringgroup.view", "ringgroup.edit", "queue.view", "queue.edit", "queue.agents",
		"ivr.view", "ivr.edit", "callflow.view", "callflow.edit", "prompt.view", "prompt.edit",
		"phonebook.view", "phonebook.edit", "lookup.search", "trunk.view", "number.view", "number.edit", "route.view", "route.edit",
		"parking.view", "parking.edit", "conference.view", "conference.edit", "conference.moderate",
		"call.view", "call.control", "call.listen", "recording.view", "recording.delete", "recording.edit",
		"voicemail.view", "voicemail.edit", "fax.view", "fax.send", "fax.edit", "report.view", "report.schedule",
		"chat.view", "chat.edit", "meeting.view", "meeting.edit", "discord.view", "discord.edit", "discord.use",
		"token.create", "audit.view",
	}},
	{Key: RoleGroupAdmin, Rank: 30, Ceiling: departmentPermissions(), Defaults: []string{
		"account.view", "account.create", "account.edit", "account.delete", "account.sessions",
		"department.view", "department.edit", "department.members", "theme.department", "role.view", "role.assign",
		"extension.view", "extension.edit", "extension.delete", "device.view", "device.edit",
		"presence.view", "status.edit", "officehours.view", "officehours.edit", "officehours.override",
		"ringgroup.view", "ringgroup.edit", "queue.view", "queue.edit",
		"ivr.view", "ivr.edit", "callflow.view", "callflow.edit", "prompt.view", "prompt.edit",
		"phonebook.view", "phonebook.edit", "lookup.search", "trunk.view", "number.view", "number.edit",
		"route.view", "route.edit", "parking.view", "parking.edit", "conference.view", "conference.edit",
		"conference.moderate", "call.view", "call.control", "fax.view", "fax.send", "fax.edit", "chat.view", "chat.edit",
		"meeting.view", "discord.view", "discord.edit", "discord.use", "token.create", "audit.view",
	}},
	{Key: RoleReceptionist, Rank: 20, Ceiling: without(departmentPermissions(), adminOnly...), Defaults: []string{
		"account.view", "department.view", "presence.view", "status.edit",
		"officehours.view", "officehours.override", "phonebook.view", "phonebook.edit", "lookup.search",
		"queue.view", "parking.view", "conference.view", "conference.moderate",
		"call.view", "call.control", "fax.view", "fax.send", "chat.view", "meeting.view", "discord.use",
	}},
	{Key: RoleUser, Rank: 10, Ceiling: without(departmentPermissions(), adminOnly...), Defaults: []string{
		"presence.view", "phonebook.view", "chat.view", "meeting.view", "discord.use",
	}},
}

// BuiltIn is the built-in role of that key.
func BuiltIn(key string) (Role, bool) {
	for _, r := range Roles {
		if r.Key == key {
			return r, true
		}
	}
	return Role{}, false
}

// customKey is the form of a custom role's key: lower-case letters,
// digits and underscores, 2 to 40 long, starting with a letter.
var customKey = regexp.MustCompile(`^[a-z][a-z0-9_]{1,39}$`)

// ValidCustomKey reports whether key may name a custom role: the form
// above and not a built-in role's key.
func ValidCustomKey(key string) bool {
	if !customKey.MatchString(key) {
		return false
	}
	_, builtIn := BuiltIn(key)
	return !builtIn
}

// ValidBase reports whether a custom role may be based on the built-in
// role key: any but owner.
func ValidBase(key string) bool {
	r, ok := BuiltIn(key)
	return ok && !r.Fixed
}
