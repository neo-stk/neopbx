package calling

import "testing"

func TestFromUserHintOfALineSetUpByHand(t *testing.T) {
	line := func(change func(*Trunk)) *FromUserHint {
		tr := Trunk{TemplateID: GenericTemplate, MainNumber: "+493023125000", Settings: GenericSettings{Mode: "register", Host: "voip.easybell.de",
			Username: "00493023125000", AuthUsername: "K12345678", CallerIDMode: "from"}}
		if change != nil {
			change(&tr)
		}
		return FromUserHintFor(tr)
	}
	for name, tc := range map[string]struct {
		change func(*Trunk)
		want   *FromUserHint
	}{
		"easybell":                   {nil, &FromUserHint{"easybell", "K12345678", "pai", true}},
		"the user name alone":        {func(t *Trunk) { t.Settings.AuthUsername = "" }, &FromUserHint{"easybell", "00493023125000", "pai", true}},
		"its header will do":         {func(t *Trunk) { t.Settings.CallerIDMode = "ppi" }, &FromUserHint{"easybell", "K12345678", "", true}},
		"the main number":            {func(t *Trunk) { t.Settings.Host, t.Settings.CallerIDMode = "tel.voip.inexio.net", "ppi" }, &FromUserHint{"inexio", "+493023125000", "", false}},
		"no header is known":         {func(t *Trunk) { t.Settings.Host = "voice.at.telecom5.net" }, &FromUserHint{"Telecom5", "K12345678", "", false}},
		"it has one":                 {func(t *Trunk) { t.Settings.FromUser = "fernhill" }, nil},
		"no sign-in":                 {func(t *Trunk) { t.Settings.Mode = "address" }, nil},
		"a server no template knows": {func(t *Trunk) { t.Settings.Host = "sip.carrier.example" }, nil},
		"from a template":            {func(t *Trunk) { t.TemplateID = "easybell-sip-trunk" }, nil},
	} {
		got := line(tc.change)
		if (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
			t.Errorf("%s: %+v, want %+v", name, got, tc.want)
		}
	}
}
