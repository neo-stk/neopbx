package provisioning

import (
	"strings"
	"testing"
)

// A phone answers a page by itself only when its file also makes it refuse
// calls from anywhere but the server (#315); every other phone's file does
// not switch it on.
func TestAPhoneAnswersByHeaderOnlyForTheServer(t *testing.T) {
	c, drivers := testDrivers(t)
	// The switch, the setting that lets in the server alone, and the value
	// that would let a page interrupt a call
	settings := map[string][3]string{
		"yealink": {"features.intercom.allow = 1", "sip.trust_ctrl = 1", "features.intercom.barge = 1"},
		"snom":    {`<answer_after_policy perm="R">not_busy</answer_after_policy>`, `<filter_registrar perm="R">on</filter_registrar>`, ">always</answer_after_policy>"},
		"mitel":   {"sip allow auto answer: 1", "sip whitelist: 1", "sip intercom allow barge in: 1"},
		// AUTO_ANS_ENABLE would answer every call
		"panasonic": {`SIGNALING_AUTO_ANS_ENABLE_1="Y"`, `SIP_DETECT_SSAF_1="Y"`, "\nAUTO_ANS_ENABLE="},
	}
	others := []string{"features.intercom.allow = 1", "answer_after_policy", "allowAutoAnswer\">Yes", "EnableIntercom/Paging", "<P298>1", "auto_answer/enabled=1",
		"auto_answer_enable = 1", "ENABLE_AUTO_ANSWER_SUPPORT", "SIPAutoAnsweredAllowed", "SIGNALING_AUTO_ANS_ENABLE"}
	n := 0
	for _, v := range c.Vendors() {
		for _, m := range v.Models {
			mac := macFor(m.VendorID)
			p := richProfile(m, mac)
			for i := range p.Lines {
				p.Lines[i].AutoAnswer = false
			}
			var all strings.Builder
			for _, spec := range drivers[m.VendorID].Files(m, mac) {
				r, err := drivers[m.VendorID].Render(spec, RenderInput{Profile: &p, Model: m, MAC: mac})
				if err != nil {
					t.Fatalf("%s: %v", m.ID, err)
				}
				all.Write(r.Body)
			}
			body := all.String()
			if AnswersByHeader(m) {
				n++
				s := settings[m.VendorID]
				if !strings.Contains(body, s[0]) || !strings.Contains(body, s[1]) || strings.Contains(body, s[2]) {
					t.Errorf("%s: answers by header %v, takes the server alone %v, interrupts a call %v", m.ID, strings.Contains(body, s[0]), strings.Contains(body, s[1]), strings.Contains(body, s[2]))
				}
				continue
			}
			for _, s := range others {
				if strings.Contains(body, s) {
					t.Errorf("%s: the file has %q", m.ID, s)
				}
			}
		}
	}
	if n < 40 {
		t.Errorf("%d models answer by header", n)
	}
}
