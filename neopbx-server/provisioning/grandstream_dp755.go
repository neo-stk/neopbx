package provisioning

import (
	"strconv"
	"strings"
)

// The DP755 (firmware 1.0.3.27) takes 20 accounts and 10 handsets. Unlike
// the DP750 and DP752, each account has its own SIP settings, and the
// account's Account Assignment names the handsets it rings on (Ringing
// Mode P27080 onwards, HS N P31700 onwards). NeoPBX gives account N to one
// handset only, so a handset never rings or calls with another handset's
// login. Its settings come from the DP755 configuration template, read by
// setting name, because the numbers follow no pattern past account 2.

// dp755Accounts are the template's twenty accounts ("Account N / General
// Settings", "SIP Settings", "Audio Settings").
var dp755Accounts = []grandstreamAccount{
	{active: 271, label: 270, server: 47, user: 35, auth: 36, password: 34, display: 3, register: 31, transport: 130, expiry: 32, domain: 2311, chain: 2367, srtp: 183, voicemail: 33, opus: 123,
		codec: []int{57, 58, 59, 60, 61, 62, 46, 98}},
	{active: 401, label: 417, server: 402, user: 404, auth: 405, password: 406, display: 407, register: 410, transport: 448, expiry: 412, domain: 2411, chain: 2467, srtp: 443, voicemail: 426, opus: 123,
		codec: []int{451, 452, 453, 454, 455, 456, 457, 458}},
	{active: 501, label: 517, server: 502, user: 504, auth: 505, password: 506, display: 507, register: 510, transport: 548, expiry: 512, domain: 2511, chain: 2567, srtp: 543, voicemail: 526, opus: 123,
		codec: []int{551, 552, 553, 554, 555, 556, 557, 558}},
	{active: 601, label: 617, server: 602, user: 604, auth: 605, password: 606, display: 607, register: 610, transport: 648, expiry: 612, domain: 2611, chain: 2667, srtp: 643, voicemail: 626, opus: 123,
		codec: []int{651, 652, 653, 654, 655, 656, 657, 658}},
	{active: 1701, label: 1717, server: 1702, user: 1704, auth: 1705, password: 1706, display: 1707, register: 1710, transport: 1748, expiry: 1712, domain: 2711, chain: 2767, srtp: 1743, voicemail: 1726, opus: 123,
		codec: []int{1751, 1752, 1753, 1754, 1755, 1756, 1757, 1758}},
	{active: 1801, label: 1817, server: 1802, user: 1804, auth: 1805, password: 1806, display: 1807, register: 1810, transport: 1848, expiry: 1812, domain: 2811, chain: 2867, srtp: 1843, voicemail: 1826, opus: 123,
		codec: []int{1851, 1852, 1853, 1854, 1855, 1856, 1857, 1858}},
	{active: 50601, label: 50617, server: 50602, user: 50604, auth: 50605, password: 50606, display: 50607, register: 50610, transport: 50648, expiry: 50612, domain: 51611, chain: 51667, srtp: 50643, voicemail: 50626, opus: 123,
		codec: []int{50651, 50652, 50653, 50654, 50655, 50656, 50657, 50658}},
	{active: 50701, label: 50717, server: 50702, user: 50704, auth: 50705, password: 50706, display: 50707, register: 50710, transport: 50748, expiry: 50712, domain: 51711, chain: 51767, srtp: 50743, voicemail: 50726, opus: 123,
		codec: []int{50751, 50752, 50753, 50754, 50755, 50756, 50757, 50758}},
	{active: 50801, label: 50817, server: 50802, user: 50804, auth: 50805, password: 50806, display: 50807, register: 50810, transport: 50848, expiry: 50812, domain: 51811, chain: 51867, srtp: 50843, voicemail: 50826, opus: 123,
		codec: []int{50851, 50852, 50853, 50854, 50855, 50856, 50857, 50858}},
	{active: 50901, label: 50917, server: 50902, user: 50904, auth: 50905, password: 50906, display: 50907, register: 50910, transport: 50948, expiry: 50912, domain: 51911, chain: 51967, srtp: 50943, voicemail: 50926, opus: 123,
		codec: []int{50951, 50952, 50953, 50954, 50955, 50956, 50957, 50958}},
	{active: 51001, label: 51017, server: 51002, user: 51004, auth: 51005, password: 51006, display: 51007, register: 51010, transport: 51048, expiry: 51012, domain: 52011, chain: 52067, srtp: 51043, voicemail: 51026, opus: 123,
		codec: []int{51051, 51052, 51053, 51054, 51055, 51056, 51057, 51058}},
	{active: 51101, label: 51117, server: 51102, user: 51104, auth: 51105, password: 51106, display: 51107, register: 51110, transport: 51148, expiry: 51112, domain: 52111, chain: 52167, srtp: 51143, voicemail: 51126, opus: 123,
		codec: []int{51151, 51152, 51153, 51154, 51155, 51156, 51157, 51158}},
	{active: 51201, label: 51217, server: 51202, user: 51204, auth: 51205, password: 51206, display: 51207, register: 51210, transport: 51248, expiry: 51212, domain: 52211, chain: 52267, srtp: 51243, voicemail: 51226, opus: 123,
		codec: []int{51251, 51252, 51253, 51254, 51255, 51256, 51257, 51258}},
	{active: 51301, label: 51317, server: 51302, user: 51304, auth: 51305, password: 51306, display: 51307, register: 51310, transport: 51348, expiry: 51312, domain: 52311, chain: 52367, srtp: 51343, voicemail: 51326, opus: 123,
		codec: []int{51351, 51352, 51353, 51354, 51355, 51356, 51357, 51358}},
	{active: 51401, label: 51417, server: 51402, user: 51404, auth: 51405, password: 51406, display: 51407, register: 51410, transport: 51448, expiry: 51412, domain: 52411, chain: 52467, srtp: 51443, voicemail: 51426, opus: 123,
		codec: []int{51451, 51452, 51453, 51454, 51455, 51456, 51457, 51458}},
	{active: 51501, label: 51517, server: 51502, user: 51504, auth: 51505, password: 51506, display: 51507, register: 51510, transport: 51548, expiry: 51512, domain: 52511, chain: 52567, srtp: 51543, voicemail: 51526, opus: 123,
		codec: []int{51551, 51552, 51553, 51554, 51555, 51556, 51557, 51558}},
	{active: 30901, label: 30917, server: 30902, user: 30904, auth: 30905, password: 30906, display: 30907, register: 30910, transport: 30948, expiry: 30912, domain: 31311, chain: 31367, srtp: 30943, voicemail: 30926, opus: 123,
		codec: []int{30951, 30952, 30953, 30954, 30955, 30956, 30957, 30958}},
	{active: 31001, label: 31017, server: 31002, user: 31004, auth: 31005, password: 31006, display: 31007, register: 31010, transport: 31048, expiry: 31012, domain: 31411, chain: 31467, srtp: 31043, voicemail: 31026, opus: 123,
		codec: []int{31051, 31052, 31053, 31054, 31055, 31056, 31057, 31058}},
	{active: 31101, label: 31117, server: 31102, user: 31104, auth: 31105, password: 31106, display: 31107, register: 31110, transport: 31148, expiry: 31112, domain: 31511, chain: 31567, srtp: 31143, voicemail: 31126, opus: 123,
		codec: []int{31151, 31152, 31153, 31154, 31155, 31156, 31157, 31158}},
	{active: 31201, label: 31217, server: 31202, user: 31204, auth: 31205, password: 31206, display: 31207, register: 31210, transport: 31248, expiry: 31212, domain: 31611, chain: 31667, srtp: 31243, voicemail: 31226, opus: 123,
		codec: []int{31251, 31252, 31253, 31254, 31255, 31256, 31257, 31258}},
}

// dp755AccountReset are each account's settings NeoPBX does not use but
// writes at every fetch, so that what someone set by hand on account N
// does not move with the account to another person's handset (#1252):
// Secondary SIP Server, Outbound Proxy, Backup Outbound Proxy, Dial Plan
// Prefix, Dial Plan, Accept Incoming SIP from Proxy Only, Check SIP User
// ID for Incoming INVITE and Authenticate Incoming INVITE, read off the
// DP755 1.0.3.27 template like dp755Accounts.
var dp755AccountReset = [][8]int{
	{2312, 48, 2333, 66, 290, 2347, 258, 2346},
	{2412, 403, 2433, 419, 459, 2447, 449, 2446},
	{2512, 503, 2533, 519, 559, 2547, 549, 2546},
	{2612, 603, 2633, 619, 659, 2647, 649, 2646},
	{2712, 1703, 2733, 1719, 1759, 2747, 1749, 2746},
	{2812, 1803, 2833, 1819, 1859, 2847, 1849, 2846},
	{51612, 50603, 51633, 50619, 50659, 51647, 50649, 51646},
	{51712, 50703, 51733, 50719, 50759, 51747, 50749, 51746},
	{51812, 50803, 51833, 50819, 50859, 51847, 50849, 51846},
	{51912, 50903, 51933, 50919, 50959, 51947, 50949, 51946},
	{52012, 51003, 52033, 51019, 51059, 52047, 51049, 52046},
	{52112, 51103, 52133, 51119, 51159, 52147, 51149, 52146},
	{52212, 51203, 52233, 51219, 51259, 52247, 51249, 52246},
	{52312, 51303, 52333, 51319, 51359, 52347, 51349, 52346},
	{52412, 51403, 52433, 51419, 51459, 52447, 51449, 52446},
	{52512, 51503, 52533, 51519, 51559, 52547, 51549, 52546},
	{31312, 30903, 31333, 30919, 30959, 31347, 30949, 31346},
	{31412, 31003, 31433, 31019, 31059, 31447, 31049, 31446},
	{31512, 31103, 31533, 31119, 31159, 31547, 31149, 31546},
	{31612, 31203, 31633, 31219, 31259, 31647, 31249, 31646},
}

// dp755ResetValues are the values: no other server or proxy, the
// template's dial plan without a prefix, with the codes of the call forwards
// (#3187): *21* alone, and #21, #61 and #68, which switch them off. #31 stays
// out: it starts a code that hides the number. The two incoming checks, Accept
// Incoming SIP from Proxy Only and Check SIP User ID for Incoming INVITE,
// stay off, Grandstream's defaults, which no other Grandstream file
// NeoPBX writes changes: read literally, the guide rejects a call whose
// Request-URI does not name the SIP server, and Asterisk sends calls to
// the base's own address; whether either can be on is #1384.
// Authenticate Incoming INVITE stays off, its template default: on, the
// handset would challenge NeoPBX's own INVITEs, which Asterisk does not
// answer for a call to a device.
var dp755ResetValues = [8]string{"", "", "", "", `{ x+ | \+x+ | *x+ | *xx*x+ | *xx* | #[26]1 | #68 }`, "0", "0", "0"}

// dp755RingingMode is account 1's Ringing Mode: 1 to 10 ring one handset,
// 103 rings every handset the account is assigned to (none here).
const (
	dp755RingingMode = 27080
	dp755Assigned    = 31700
	dp755HandsetName = 27020
	dp755Parallel    = 103
)

// dp755 writes the accounts and binds each to its handset: account N
// rings on and calls from the handset of line N and no other.
func (c *grandstreamConfig) dp755(m *Model, p *Profile, codecs []string, warn func(string, ...any)) {
	if len(p.Lines) > len(dp755Accounts) {
		warn("the %s holds %d accounts; the rest are left out", m.Name, len(dp755Accounts))
	}
	lines := p.Lines[:min(len(p.Lines), len(dp755Accounts))]
	q := *p
	q.Lines = make([]Line, len(lines))
	for i, l := range lines {
		// The DP755 sets auto answer per handset, not per account
		l.AutoAnswer = false
		q.Lines[i] = l
		if lines[i].AutoAnswer {
			warn("line %d: set auto answer on the handset", i+1)
		}
	}
	c.numberedAccounts(m, &q, codecs, dp755Accounts[:min(m.Lines, len(dp755Accounts))], warn)
	for a := range min(m.Lines, len(dp755Accounts)) {
		for i, param := range dp755AccountReset[a] {
			c.number(param, dp755ResetValues[i])
		}
		hs := 0
		if a < len(lines) {
			hs = lines[a].Handset
		}
		mode := dp755Parallel
		if hs > 0 {
			mode = hs
		}
		c.integer(dp755RingingMode+a, mode)
		for h := 1; h <= m.DECTHandsets; h++ {
			// HS h of account a+1: the template's handset blocks are 20
			// numbers apart
			c.integer(dp755Assigned+20*(h-1)+a, gsBit(h == hs))
		}
	}
	// Every handset gets a name, so a handset without a line or with a
	// name too long no longer shows the name of whoever had it before:
	// the template's own HS N then
	names := map[int]string{}
	for _, l := range lines {
		if l.Handset < 1 || l.Handset > m.DECTHandsets {
			continue
		}
		label := firstString(l.Label, l.Extension)
		if len(label) > 10 || strings.TrimSpace(label) != label {
			warn("handset %d's name does not fit the 10 characters the base takes; it shows HS %d", l.Handset, l.Handset)
			continue
		}
		names[l.Handset] = label
	}
	for h := 1; h <= m.DECTHandsets; h++ {
		name := names[h]
		if name == "" {
			name = "HS" + strconv.Itoa(h)
		}
		c.number(dp755HandsetName+h-1, name)
	}
	warn("pair the handsets on the base; NeoPBX gives each paired handset its account")
}
