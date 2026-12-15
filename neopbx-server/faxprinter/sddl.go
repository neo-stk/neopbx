package faxprinter

import (
	"regexp"
	"strconv"
	"strings"
)

// The access rights of SDDL's two-letter tokens that a printer's
// descriptor uses, as ConvertSecurityDescriptorToStringSecurityDescriptor
// writes them.
var sddlRights = map[string]uint32{
	"CC": 0x1, "DC": 0x2, "LC": 0x4, "SW": 0x8, "RP": 0x10, "WP": 0x20, "DT": 0x40, "LO": 0x80, "CR": 0x100,
	"SD": 0x10000, "RC": 0x20000, "WD": 0x40000, "WO": 0x80000,
	"GA": 0x10000000, "GX": 0x20000000, "GW": 0x40000000, "GR": 0x80000000,
}

// The rights that let a printer's holder print: PRINTER_ACCESS_USE (SW),
// and generic all or execute, which map to it.
const sddlPrints = 0x8 | 0x10000000 | 0x20000000

var sddlACE = regexp.MustCompile(`\(([^;()]*);([^;()]*);([^;()]*);[^;()]*;[^;()]*;([^;()]*)\)`)

type sddlEntry struct {
	allow       bool
	inheritOnly bool
	objects     bool
	rights      uint32
	sid         string
}

func parseSDDL(sddl string) []sddlEntry {
	var out []sddlEntry
	for _, m := range sddlACE.FindAllStringSubmatch(sddl, -1) {
		e := sddlEntry{allow: m[1] == "A", inheritOnly: strings.Contains(m[2], "IO"), objects: strings.Contains(m[2], "OI"), sid: m[4]}
		if rest, ok := strings.CutPrefix(strings.ToLower(m[3]), "0x"); ok {
			v, err := strconv.ParseUint(rest, 16, 32)
			if err != nil {
				continue
			}
			e.rights = uint32(v)
		} else {
			for i := 0; i+2 <= len(m[3]); i += 2 {
				e.rights |= sddlRights[m[3][i:i+2]]
			}
		}
		out = append(out, e)
	}
	return out
}

// OnlyAccountPrints reports whether a printer's descriptor is the
// account's of P146a as far as printing goes: the account may print to it
// and delete it, and nobody may print but the account, the system and the
// account's app containers (ALL APPLICATION PACKAGES). Windows' default
// descriptor (every account prints) and one that leaves the administrators
// their rights after a cut-off elevated step are not (P149a).
func OnlyAccountPrints(sddl, sid string) bool {
	account := false
	for _, e := range parseSDDL(sddl) {
		if !e.allow || e.inheritOnly || e.rights&sddlPrints == 0 {
			continue
		}
		switch e.sid {
		case sid:
			account = account || e.rights&0x10008 == 0x10008
		case "SY", "S-1-5-18", "AC", "S-1-15-2-1":
		default:
			return false
		}
	}
	return account
}
