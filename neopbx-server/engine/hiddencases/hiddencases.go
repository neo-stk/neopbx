// Package hiddencases holds what a line can say about a caller and whether
// it hides them. The engine (engine.hidesNumber) and the line entry of the
// dial plan (astconf.hiddenCaller) each read it; the tests of both take
// these cases, so the two agree.
package hiddencases

// Case is one call from a line.
type Case struct {
	What string
	// Headers are the SIP headers next to an ordinary call's.
	Headers map[string]string
	// Hidden: the caller withholds their number.
	Hidden bool
}

const known = `"Max Weber" <sip:04066969123@carrier-a.example>`

// All are the cases.
var All = []Case{
	{"an anonymous From", map[string]string{"From": `"Anonymous" <sip:anonymous@anonymous.invalid>;tag=1`}, true},
	{"an anonymous From without a name", map[string]string{"From": `<sip:Anonymous@carrier-a.example>;tag=1`}, true},
	{"an anonymous From with parameters of the user", map[string]string{"From": `<sip:anonymous;x=1@carrier-a.example>;tag=1`}, true},
	{"a From at anonymous.invalid", map[string]string{"From": `<sip:c8oqz84zk7z@anonymous.invalid;user=phone>;tag=1`}, true},
	{"a From at anonymous.invalid with a port", map[string]string{"From": `<sip:+494066969123@anonymous.invalid:5060>;tag=1`}, true},
	{"a From at an invalid host without a user", map[string]string{"From": `<sip:anonymous.invalid>;tag=1`}, true},
	{"a From over TLS at anonymous.invalid", map[string]string{"From": `<sips:04066969123@anonymous.invalid>;tag=1`}, true},
	{"a display name that says so", map[string]string{"From": `Anonymous <sip:04066969123@carrier-a.example>;tag=1`}, true},
	{"Privacy: id", map[string]string{"From": known + ";tag=1", "Privacy": "id"}, true},
	{"Privacy with more than one value", map[string]string{"From": known + ";tag=1", "Privacy": "user;id;critical"}, true},
	{"Privacy: header", map[string]string{"From": known + ";tag=1", "Privacy": "Header"}, true},
	{"Privacy with a value nobody knows", map[string]string{"From": known + ";tag=1", "Privacy": "full"}, true},
	{"Remote-Party-ID", map[string]string{"From": known + ";tag=1", "Remote-Party-ID": known + `;party=calling;screen=yes;privacy=full`}, true},
	{"Remote-Party-ID for the number", map[string]string{"From": known + ";tag=1", "Remote-Party-ID": `<sip:04066969123@carrier-a.example>;Privacy="uri"`}, true},
	{"an asserted caller anonymous", map[string]string{"From": known + ";tag=1", "P-Asserted-Identity": `<sip:Anonymous@carrier-a.example>`}, true},
	{"a remote party anonymous", map[string]string{"From": known + ";tag=1", "Remote-Party-ID": `<sip:anonymous@carrier-a.example>;privacy=off`}, true},

	{"nothing", map[string]string{"From": known + ";tag=1"}, false},
	{"Privacy: none", map[string]string{"From": known + ";tag=1", "Privacy": "none"}, false},
	{"Privacy: session", map[string]string{"From": known + ";tag=1", "Privacy": "session"}, false},
	{"Privacy about the redirections", map[string]string{"From": known + ";tag=1", "Privacy": "history;critical"}, false},
	{"a name that begins like it", map[string]string{"From": `"Anonymous Bakery" <sip:04066969123@carrier-a.example>;tag=1`}, false},
	{"a user that begins like it", map[string]string{"From": `<sip:anonymous2@carrier-a.example>;tag=1`}, false},
	{"a host that only holds the word", map[string]string{"From": `<sip:04066969123@sip.invalid.example>;tag=1`}, false},
	{"a host that begins like it", map[string]string{"From": `<sip:04066969123@sip.invalid-carrier.example>;tag=1`}, false},
	{"an asserted caller that begins like it", map[string]string{"From": known + ";tag=1", "P-Asserted-Identity": `<sip:anonymous2@carrier-a.example>`}, false},
	{"Remote-Party-ID that shows the number", map[string]string{"From": known + ";tag=1", "Remote-Party-ID": known + `;party=calling;screen=yes;privacy=off`}, false},
}
