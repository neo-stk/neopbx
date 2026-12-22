package phonefarm

import (
	"encoding/hex"
	"net"
	"strings"
	"testing"
)

// The sample request and IPv4 response of RFC 5769 (sections 2.1 and 2.2):
// the farm takes the request, whose user name is "evtj:h6vY", and refuses
// it when a byte changed or the password is another one.
func TestICECheckOfRFC5769(t *testing.T) {
	req, err := hex.DecodeString(strings.Join(strings.Fields(`000100582112a442b7e7a701bc34d686fa87dfae
802200105354554e207465737420636c69656e74 002400046e0001ff 80290008932ff9b151263b36
000600096576746a3a68367659202020 000800149aeaa70cbfd8cb56781ef2b5b2d3f249c1b571a2 80280004e57a3bcf`), ""))
	if err != nil {
		t.Fatal(err)
	}
	from := &net.UDPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 32853}
	login := iceLogin{ufrag: "evtj", pwd: "VOkJxbRl1RmTxUk/WvJxBt"}
	answer, nominated, ok := login.answerCheck(req, from)
	if !ok || nominated {
		t.Fatalf("the sample request: ok %v, nominated %v", ok, nominated)
	}
	// The mapped address of the sample response
	if want := "002000080001a147e112a643"; !strings.Contains(hex.EncodeToString(answer), want) {
		t.Errorf("the answer %x does not hold %s", answer, want)
	}
	if _, _, ok := (iceLogin{ufrag: "evtj", pwd: "wrong"}).answerCheck(req, from); ok {
		t.Error("a request signed with another password was taken")
	}
	if _, _, ok := (iceLogin{ufrag: "else", pwd: login.pwd}).answerCheck(req, from); ok {
		t.Error("a request for another user was taken")
	}
	// The farm's own checks and answers carry valid signatures.
	own := newICELogin()
	id := [12]byte{1, 2, 3}
	answer, nominated, ok = login.answerCheck(login.check(own, id, true), from)
	if !ok || !nominated {
		t.Fatalf("the farm's own check: ok %v, nominated %v", ok, nominated)
	}
	if got, ok := login.answered(answer); !ok || got != id {
		t.Errorf("the answer to the farm's check: ok %v, transaction %x", ok, got)
	}
	if _, ok := own.answered(answer); ok {
		t.Error("an answer signed with another password was taken")
	}
	req[30] ^= 1
	if _, _, ok := login.answerCheck(req, from); ok {
		t.Error("a changed request was taken")
	}
}
