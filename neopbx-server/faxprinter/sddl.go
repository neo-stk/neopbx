package faxprinter

import (
	"fmt"
	"strconv"
	"strings"
)

// The access rights of SDDL's two-letter tokens, as
// ConvertSecurityDescriptorToStringSecurityDescriptor writes them: the
// standard and directory-service rights, the generic ones, and the file and
// registry shorthands Windows writes when an entry's mask equals one of them
// exactly.
var sddlRights = map[string]uint32{
	"CC": 0x1, "DC": 0x2, "LC": 0x4, "SW": 0x8, "RP": 0x10, "WP": 0x20, "DT": 0x40, "LO": 0x80, "CR": 0x100,
	"SD": 0x10000, "RC": 0x20000, "WD": 0x40000, "WO": 0x80000,
	"GA": 0x10000000, "GX": 0x20000000, "GW": 0x40000000, "GR": 0x80000000,
	"FA": 0x1F01FF, "FR": 0x120089, "FW": 0x120116, "FX": 0x1200A0,
	"KA": 0xF003F, "KR": 0x20019, "KW": 0x20006, "KX": 0x20019,
}

// The rights that let a holder change who may print (P146c (4)): write the
// access list (WD), take ownership (WO), and generic all, which holds both.
const sddlChanges = 0x40000 | 0x80000 | 0x10000000

// The rights that let a printer's holder print: PRINTER_ACCESS_USE (SW),
// and every generic right, since Windows maps generic all, execute, read
// and write of a printer to rights that hold it (PRINTER_READ and the rest
// carry PRINTER_ACCESS_USE).
const sddlPrints = 0x8 | 0xF0000000

// inheritOnly reads an entry's flags as Windows writes them, two letters
// each (OI, CI, NP, IO, ID): an entry only for what is created inside the
// printer (its documents) has IO among them. Flags it does not know make the
// entry count as one that applies.
func inheritOnly(flags string) bool {
	if len(flags)%2 != 0 {
		return false
	}
	for i := 0; i < len(flags); i += 2 {
		if flags[i:i+2] == "IO" {
			return true
		}
	}
	return false
}

type sddlEntry struct {
	kind        string
	inheritOnly bool
	rights      uint32
	sid         string
}

// parseSDDL reads the DACL of a descriptor in SDDL: its entries, and false
// when any part of it cannot be read (a reader that fails closed).
func parseSDDL(sddl string) ([]sddlEntry, bool) {
	i := strings.Index(sddl, "D:")
	if i < 0 {
		return nil, false
	}
	rest := sddl[i+2:]
	// The DACL's flags (P, AI, AR, NO_ACCESS_CONTROL) come before its first entry
	for len(rest) > 0 && rest[0] != '(' {
		if strings.HasPrefix(rest, "S:") {
			break
		}
		rest = rest[1:]
	}
	var out []sddlEntry
	for strings.HasPrefix(rest, "(") {
		// An entry ends at its own closing parenthesis; a conditional entry holds more inside
		depth, end := 0, -1
		for j, c := range rest {
			if c == '(' {
				depth++
			} else if c == ')' {
				depth--
				if depth == 0 {
					end = j
					break
				}
			}
		}
		if end < 0 {
			return nil, false
		}
		fields := strings.SplitN(rest[1:end], ";", 7)
		if len(fields) < 6 {
			return nil, false
		}
		e := sddlEntry{kind: fields[0], inheritOnly: inheritOnly(fields[1]), sid: fields[5]}
		mask := fields[2]
		if hex, ok := strings.CutPrefix(strings.ToLower(mask), "0x"); ok {
			v, err := strconv.ParseUint(hex, 16, 32)
			if err != nil {
				return nil, false
			}
			e.rights = uint32(v)
		} else {
			if len(mask)%2 != 0 {
				return nil, false
			}
			for k := 0; k < len(mask); k += 2 {
				r, known := sddlRights[mask[k:k+2]]
				if !known {
					return nil, false
				}
				e.rights |= r
			}
		}
		out = append(out, e)
		rest = rest[end+1:]
	}
	if rest != "" && !strings.HasPrefix(rest, "S:") {
		return nil, false
	}
	return out, true
}

// OnlyAccountPrints reports whether a printer's descriptor is the
// account's of P146a as far as printing goes: the account may print to it
// and delete it, and nobody may print but the account, the system and the
// account's app containers (ALL APPLICATION PACKAGES, a package or one of
// its capabilities). Windows' default
// descriptor (every account prints) and one that leaves the administrators
// their rights after a cut-off elevated step are not (P149a). A descriptor
// it cannot read whole, and any entry other than a plain allow or deny
// (an object or conditional entry) for anyone else, count as "another may
// print".
func OnlyAccountPrints(sddl, sid string) bool {
	entries, ok := parseSDDL(sddl)
	if !ok {
		return false
	}
	// Nobody but the account, the administrators and the system may change who prints (P146c (4)): an
	// owner or an entry that could give another account the right to print makes it not the account's
	changer := func(s string) bool {
		switch s {
		case sid, "SY", "S-1-5-18", "BA", "S-1-5-32-544":
			return false
		}
		return true
	}
	if owner, ok := sddlOwner(sddl); ok && changer(owner) {
		return false
	}
	others := func(s string) bool {
		switch s {
		case sid, "SY", "S-1-5-18", "AC", "S-1-15-2-1":
			return false
		}
		// An app container (S-1-15-2-) or one of its capabilities (S-1-15-3-; Windows adds its printing
		// capability to new printers) counts only within an app container, whose access Windows also
		// checks against its account: it lets no other account print
		return !strings.HasPrefix(s, "S-1-15-2-") && !strings.HasPrefix(s, "S-1-15-3-")
	}
	account := false
	for _, e := range entries {
		if e.inheritOnly {
			continue
		}
		switch e.kind {
		case "D":
			continue
		case "A":
			if e.rights&sddlChanges != 0 && changer(e.sid) {
				return false
			}
			if e.rights&sddlPrints == 0 {
				continue
			}
			if e.sid == sid {
				account = account || e.rights&0x10008 == 0x10008
			} else if others(e.sid) {
				return false
			}
		default:
			if others(e.sid) {
				return false
			}
		}
	}
	return account
}

// sddlOwner is the descriptor's owner (O:), when it names one.
func sddlOwner(sddl string) (string, bool) {
	rest, ok := strings.CutPrefix(sddl, "O:")
	if !ok {
		return "", false
	}
	end := len(rest)
	for _, mark := range []string{"G:", "D:", "S:"} {
		if i := strings.Index(rest, mark); i >= 0 && i < end {
			end = i
		}
	}
	return rest[:end], end > 0
}

// sddlWithOwner is the descriptor with another owner (O:), added when it
// names none.
func sddlWithOwner(sddl, owner string) string {
	if old, ok := sddlOwner(sddl); ok {
		return "O:" + owner + sddl[len("O:")+len(old):]
	}
	return "O:" + owner + sddl
}

// aceSDDL writes one entry of an access list as SDDL with the full SID,
// never an alias: Windows writes the computer's own Administrator as LA,
// which a check by SID would take for someone else. An entry other than a
// plain allow or deny carries no SID this reads (its layout differs), so
// it stands for nobody known (S-1-0-0) and counts as another's.
func aceSDDL(kind, flags uint8, mask uint32, sid string) string {
	var f strings.Builder
	for _, b := range []struct {
		bit  uint8
		name string
	}{{0x1, "OI"}, {0x2, "CI"}, {0x4, "NP"}, {0x8, "IO"}, {0x10, "ID"}} {
		if flags&b.bit != 0 {
			f.WriteString(b.name)
		}
	}
	switch kind {
	case 0:
		return fmt.Sprintf("(A;%s;0x%x;;;%s)", f.String(), mask, sid)
	case 1:
		return fmt.Sprintf("(D;%s;0x%x;;;%s)", f.String(), mask, sid)
	}
	return fmt.Sprintf("(XA;%s;0x%x;;;S-1-0-0)", f.String(), mask)
}

// setsOwner says whether a descriptor's owner is written with its access
// list: only by a step with the administrators' rights. Windows refuses the
// administrators as owner to the account's own rights, so the account's own
// set-up writes the access list alone and its printer keeps its owner until
// an administrator's step (#1983).
func setsOwner(hasOwner, raised bool) bool { return hasOwner && raised }
