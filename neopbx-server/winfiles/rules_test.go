package winfiles

import "testing"

const (
	admins = "S-1-5-32-544"
	system = "S-1-5-18"
	users  = "S-1-5-32-545"
	clara  = "S-1-5-21-1-2-3-1001"
	ben    = "S-1-5-21-1-2-3-1002"
)

func TestOnlyAnAdministratorsPolicyCounts(t *testing.T) {
	trusted := []string{admins, system}
	allow := func(sid string, rights uint32) entry { return entry{kind: entryAllow, sid: sid, rights: rights} }
	usual := []entry{allow(system, rightsAll), allow(admins, rightsAll), allow(users, 0x1200A9)}
	with := func(e entry) []entry { return append(append([]entry{}, usual...), e) }
	for name, c := range map[string]struct {
		a      access
		folder bool
		want   string
	}{
		"as an administrator writes it":  {access{owner: admins, entries: usual}, false, ""},
		"its folder in ProgramData":      {access{owner: admins, entries: with(allow(users, 0x100116))}, true, ""},
		"somebody else's file":           {access{owner: clara, entries: usual}, false, "file_owner"},
		"users may write it":             {access{owner: admins, entries: with(allow(users, rightWriteData))}, false, "file_writable"},
		"users may append":               {access{owner: admins, entries: with(allow(users, rightAppendData))}, false, "file_writable"},
		"users may take it":              {access{owner: admins, entries: with(allow(users, rightTakeOwnership))}, false, "file_writable"},
		"generic write":                  {access{owner: admins, entries: with(allow(users, rightGenericWrite))}, false, "file_writable"},
		"users may delete in the folder": {access{owner: admins, entries: with(allow(users, rightDeleteChild))}, true, "file_writable"},
		"no list at all":                 {access{owner: admins, open: true}, false, "file_writable"},
		"an entry it cannot read":        {access{owner: admins, entries: with(entry{kind: 9, sid: users, rights: 0x1})}, false, "file_writable"},
		"only for what comes inside":     {access{owner: admins, entries: with(entry{flags: entryInheritOnly, sid: users, rights: rightsAll})}, true, ""},
		"a denial":                       {access{owner: admins, entries: with(entry{kind: entryDeny, sid: users, rights: rightsAll})}, false, ""},
	} {
		if got := administratorsOnly(c.a, c.folder, trusted); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestTheLogIsTheAccountsAlone(t *testing.T) {
	mine := entry{sid: clara, rights: rightsAll}
	for name, c := range map[string]struct {
		a         access
		protected bool
		want      string
	}{
		"the folder":       {access{owner: clara, protected: true, entries: []entry{mine}}, true, ""},
		"a file in it":     {access{owner: clara, entries: []entry{mine}}, false, ""},
		"takes from above": {access{owner: clara, entries: []entry{mine}}, true, "acl_inherited"},
		"another owner":    {access{owner: ben, protected: true, entries: []entry{mine}}, true, "acl_owner"},
		"somebody else":    {access{owner: clara, protected: true, entries: []entry{mine, {sid: ben, rights: 1}}}, true, "acl_others"},
		"no list":          {access{owner: clara, protected: true, open: true}, true, "acl_others"},
		"only reading":     {access{owner: clara, protected: true, entries: []entry{{sid: clara, rights: 0x120089}}}, true, "acl_others"},
	} {
		if got := onlyMine(c.a, clara, c.protected); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestWhoCouldPutAFileIntoAFolder(t *testing.T) {
	trusted := []string{admins, system}
	readers := entry{sid: users, rights: 0x1200A9}
	for name, c := range map[string]struct {
		a    access
		want bool
	}{
		"administrators alone":    {access{owner: admins, entries: []entry{{sid: admins, rights: rightsAll}, readers}}, false},
		"as ProgramData gives it": {access{owner: admins, entries: []entry{readers, {sid: users, rights: 0x116}}}, true},
		"somebody's own folder":   {access{owner: clara, entries: []entry{readers}}, true},
		"no list":                 {access{owner: admins, open: true}, true},
		"a denial":                {access{owner: admins, entries: []entry{{kind: entryDeny, sid: users, rights: rightsAll}, readers}}, false},
	} {
		if got := othersMayAdd(c.a, trusted); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
