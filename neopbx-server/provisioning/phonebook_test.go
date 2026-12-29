package provisioning

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"
)

// bookStore is a MemoryStore that also serves a phonebook.
type bookStore struct {
	*MemoryStore
	contacts []Contact
	of       string
	asked    []string
}

func (s *bookStore) Contacts(_ context.Context, ph Phone) ([]Contact, error) {
	s.asked = append(s.asked, ph.ID)
	return s.contacts, nil
}

func (s *bookStore) PhonebookOf(context.Context, Phone) (string, error) { return s.of, nil }

func newBookEnv(t *testing.T) (*testEnv, *bookStore) {
	e := newTestEnv(t)
	b := &bookStore{MemoryStore: e.store, of: "7-3-1", contacts: []Contact{
		{Name: "Ben Krause", Numbers: []ContactNumber{{Number: "202"}}},
		{Name: "Clara <Nord> & Co", Company: "Nordlicht", Numbers: []ContactNumber{{Kind: "work", Number: "03023125417"}, {Kind: "mobile", Number: "03023125418"}}},
	}}
	e.svc.Store = b
	e.svc.books.Now = e.clock.Now
	e.svc.Text = func(_, key string, _ map[string]any) string { return key[strings.LastIndex(key, ".")+1:] }
	return e, b
}

const (
	grandstreamUAStr = "Grandstream GRP2614 1.0.15.23 00:0b:82:aa:bb:01"
	mitelUAStr       = "Mitel 6930 SIP 6.4.0.136 00:00:5E:00:53:F4"
	audiocodesUAStr  = "AudioCodes 445HD 3.5.1.1 00:00:5E:00:53:E9"
)

// A phone's file names the phonebook in the phone's own folder, and the
// phone reads it there in its maker's format (#2664).
func TestAPhoneLoadsThePhonebookInItsMakersFormat(t *testing.T) {
	for _, tc := range []struct{ mac, model, ua, line, file, want string }{
		{"001565aabb01", "yealink-t54w", yealinkUAStr, "remote_phonebook.data.1.url = https://pbx.example.com/provisioning/", "/phonebook-7-3-1.xml\n", `<?xml version="1.0" encoding="UTF-8"?>
<YealinkIPPhoneDirectory>
  <DirectoryEntry>
    <Name>Ben Krause</Name>
    <Telephone>202</Telephone>
  </DirectoryEntry>
  <DirectoryEntry>
    <Name>Clara &lt;Nord&gt; &amp; Co</Name>
    <Telephone label="kind_work">03023125417</Telephone>
    <Telephone label="kind_mobile">03023125418</Telephone>
  </DirectoryEntry>
</YealinkIPPhoneDirectory>`},
		{"000b82aabb01", "grandstream-grp2614", grandstreamUAStr, `<item name="phonebook.download.server">pbx.example.com/provisioning/`, "</item>", `<?xml version="1.0" encoding="UTF-8"?>
<AddressBook>
  <version>1</version>
  <Contact>
    <FirstName>Ben Krause</FirstName>
    <Phone type="Work">
      <phonenumber>202</phonenumber>
      <accountindex>0</accountindex>
    </Phone>
  </Contact>
  <Contact>
    <FirstName>Clara &lt;Nord&gt; &amp; Co</FirstName>
    <Company>Nordlicht</Company>
    <Phone type="Work">
      <phonenumber>03023125417</phonenumber>
      <accountindex>0</accountindex>
    </Phone>
    <Phone type="Mobile">
      <phonenumber>03023125418</phonenumber>
      <accountindex>0</accountindex>
    </Phone>
  </Contact>
</AddressBook>`},
		{"000413aabb01", "snom-d385", snomUAStr, `<extdir_url idx="1" perm="R">https://pbx.example.com/provisioning/`, "/phonebook.xml</extdir_url>", `<?xml version="1.0" encoding="UTF-8"?>
<tbook e="2" complete="true" version="2.0">
  <contact fav="false" vip="false" blocked="false">
    <first_name>Ben Krause</first_name>
    <last_name></last_name>
    <numbers>
      <number no="202" type="extension" outgoing_id="0"></number>
    </numbers>
  </contact>
  <contact fav="false" vip="false" blocked="false">
    <first_name>Clara &lt;Nord&gt; &amp; Co</first_name>
    <last_name></last_name>
    <numbers>
      <number no="03023125417" type="business" outgoing_id="0"></number>
      <number no="03023125418" type="mobile" outgoing_id="0"></number>
    </numbers>
  </contact>
</tbook>`},
		{"00005e0053f4", "mitel-6930", mitelUAStr, "directory 1: https://pbx.example.com/provisioning/", "/phonebook-7-3-1.csv\n",
			"Ben Krause,,,,,,,,,,,,,,,,,1,1,1,202\nClara <Nord> & Co,,Nordlicht,,,,,,,,,,,,,,,2,1,1,03023125417,3,1,03023125418\n"},
		{"00005e0053e9", "audiocodes-445hd", audiocodesUAStr, "provisioning/corporate_directory_uri=https://pbx.example.com/provisioning/", "/phonebook-7-3-1.txt\n",
			"Ben Krause,202,,\nClara <Nord> & Co,03023125417,,03023125418\n"},
	} {
		e, _ := newBookEnv(t)
		ph := e.phone(tc.mac, tc.model, "17")
		files, err := e.svc.Preview(context.Background(), e.set, ph)
		if err != nil {
			t.Fatal(err)
		}
		all := ""
		for _, f := range files {
			all += f.Content
		}
		token := e.svc.Tokens.For(ph.ID, ph.TokenGeneration)
		if !strings.Contains(all, tc.line+ph.ID+"/"+redactedPassword+tc.file) || strings.Contains(all, token) {
			t.Errorf("%s: the preview names no phonebook, or shows the phone's token", tc.model)
		}
		got := e.get(e.own(ph, PhonebookFile, tc.ua))
		if got.status != 200 || got.body != tc.want {
			t.Errorf("%s: %d\n%s", tc.model, got.status, got.body)
		}
		if f := e.lastFetch(); f.Reason != ReasonPhonebook || f.File != PhonebookFile || f.PhoneID != ph.ID {
			t.Errorf("%s: the fetch log says %+v", tc.model, f)
		}
		if e.reload(ph.ID).LastFetch != nil {
			t.Errorf("%s: the phonebook counts as the phone's last fetch of its files", tc.model)
		}
		if n := len(e.audits); n == 0 || e.audits[n-1].Action != "phone.config_fetched" || e.audits[n-1].Details["file"] != PhonebookFile {
			t.Errorf("%s: audits %+v", tc.model, e.audits)
		}
	}
}

// The phonebook goes to the phone alone: every way around its credentials
// gets the one refusal, and the store is not even asked.
func TestOnlyThePhoneReadsItsPhonebook(t *testing.T) {
	for name, change := range map[string]func(e *testEnv, ph *Phone, r *PhoneRequest){
		"wrong token":     func(_ *testEnv, _ *Phone, r *PhoneRequest) { r.Token = "x" + r.Token[1:] },
		"another phone's": func(e *testEnv, _ *Phone, r *PhoneRequest) { r.Token = e.svc.Tokens.For("999", 0) },
		"MAC path":        func(_ *testEnv, _ *Phone, r *PhoneRequest) { r.PhoneID, r.Token = "", "" },
		"another name":    func(_ *testEnv, _ *Phone, r *PhoneRequest) { r.File = "phonebook-x.xml" },
		"browser":         func(_ *testEnv, _ *Phone, r *PhoneRequest) { r.UserAgent = "Mozilla/5.0" },
		"another MAC": func(_ *testEnv, _ *Phone, r *PhoneRequest) {
			r.UserAgent = "Yealink SIP-T54W 96.86.0.100 00:15:65:aa:bb:02"
		},
		"plain HTTP":      func(_ *testEnv, _ *Phone, r *PhoneRequest) { r.Secure = false },
		"closed window":   func(e *testEnv, _ *Phone, r *PhoneRequest) { e.clock.Add(48 * time.Hour); r.Address = "198.51.100.9" },
		"untrusted proxy": func(e *testEnv, _ *Phone, r *PhoneRequest) { e.clock.Add(48 * time.Hour); r.Proxied = true },
		"certificate missing": func(e *testEnv, ph *Phone, _ *PhoneRequest) {
			ph.CertifiedMAC = ph.MAC
			if err := e.store.UpdatePhone(context.Background(), *ph); err != nil {
				e.t.Fatal(err)
			}
		},
		"setting off": func(e *testEnv, _ *Phone, _ *PhoneRequest) { e.set.Phonebook = false },
		"device off": func(e *testEnv, _ *Phone, _ *PhoneRequest) {
			e.store.AddDevice(Device{ID: "17", Username: "dev-17", Password: "p", Extension: "201"})
		},
		"a phonebook of its own": func(e *testEnv, ph *Phone, _ *PhoneRequest) {
			ph.Settings.Phonebook = &PhonebookSet{Name: "Other", URL: "https://book.example.net/b.xml"}
			if err := e.store.UpdatePhone(context.Background(), *ph); err != nil {
				e.t.Fatal(err)
			}
		},
		"URL renewed": func(e *testEnv, ph *Phone, _ *PhoneRequest) {
			ph.TokenGeneration++
			if err := e.store.UpdatePhone(context.Background(), *ph); err != nil {
				e.t.Fatal(err)
			}
		},
	} {
		e, b := newBookEnv(t)
		ph := e.phone("001565aabb01", "yealink-t54w", "17")
		req := e.own(ph, PhonebookFile, yealinkUAStr)
		change(e, &ph, &req)
		if got := e.get(req); got.status != 404 || got.body != refusal {
			t.Errorf("%s: %d %q", name, got.status, got.body)
		}
		if len(b.asked) != 0 {
			t.Errorf("%s: the contacts were read", name)
		}
	}
}

func TestAPhoneLoadsItsPhonebookAFewTimesAMinute(t *testing.T) {
	e, b := newBookEnv(t)
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	for range phonebooksPerMinute {
		if got := e.get(e.own(ph, PhonebookFile, yealinkUAStr)); got.status != 200 {
			t.Fatalf("%d", got.status)
		}
	}
	if got := e.get(e.own(ph, PhonebookFile, yealinkUAStr)); got.status != 429 || got.header.Get("Retry-After") == "" || len(b.asked) != phonebooksPerMinute {
		t.Errorf("one more: %d, read %d times", got.status, len(b.asked))
	}
	// Its files are not held back, and a minute later the phonebook is not
	if got := e.get(e.own(ph, "001565aabb01.cfg", yealinkUAStr)); got.status != 200 {
		t.Errorf("the configuration: %d", got.status)
	}
	e.clock.Add(time.Minute)
	if got := e.get(e.own(ph, PhonebookFile, yealinkUAStr)); got.status != 200 {
		t.Errorf("a minute later: %d", got.status)
	}
}

// What a phone loaded goes with its person (#2664): a Yealink phone gets
// another address for each, and none while it may show nothing; a
// Grandstream phone, whose own contacts the list becomes, loads the empty
// one. A phone people take turns at asks as often as its maker allows.
func TestAPhonebookGoesWithItsPerson(t *testing.T) {
	for _, tc := range []struct {
		name, mac, model, of string
		shared               *Shared
		want, not            []string
	}{
		{"a Yealink phone", "001565aabb01", "yealink-t54w", "7-3-1", nil,
			[]string{"/phonebook-7-3-1.xml\n", "features.remote_phonebook.enable = 1\n", "flash_time = 21600\n", "enter_update_enable = 1\n"}, nil},
		{"with another person", "001565aabb01", "yealink-t54w", "7-4-1", nil, []string{"/phonebook-7-4-1.xml\n"}, nil},
		{"shared", "001565aabb01", "yealink-t54w", "8-5-1", &Shared{Person: true}, []string{"/phonebook-8-5-1.xml\n", "flash_time = 3600\n"}, nil},
		{"with nobody", "001565aabb01", "yealink-t54w", "", &Shared{},
			[]string{"remote_phonebook.data.1.url = %NULL%\n", "features.remote_phonebook.enable = 0\n"}, []string{"phonebook-"}},
		{"a Grandstream phone with nobody", "000b82aabb01", "grandstream-grp2614", "", &Shared{},
			[]string{`"phonebook.download.mode">EnabledUseHTTPS<`, `"phonebook.download.interval">5<`}, []string{"phonebook.xml"}},
		{"a GXV3370, which takes two hours at least", "000b82aabb01", "grandstream-gxv3370", "8-5-1", &Shared{Person: true},
			[]string{`"phonebook.download.interval">120<`}, nil},
		{"a Snom phone", "000413aabb01", "snom-d385", "7-3-1", nil, []string{"/phonebook.xml</extdir_url>", `<extdir_interval idx="1" perm="R">21600<`}, nil},
		{"a Snom phone with nobody", "000413aabb01", "snom-d385", "", &Shared{}, []string{"/phonebook.xml</extdir_url>", `<extdir_interval idx="1" perm="R">3600<`}, nil},
		{"a Snom phone whose last firmware loads none", "000413aabb01", "snom-d345", "7-3-1", nil, nil, []string{"extdir", "phonebook"}},
		{"a Mitel phone with another person", "00005e0053f4", "mitel-6930", "7-4-1", nil, []string{"/phonebook-7-4-1.csv\n", "directory 1 enabled: 1\n"}, nil},
		{"a Mitel phone with nobody", "00005e0053f4", "mitel-6930", "", &Shared{}, []string{"directory 1:\n", "directory 1 enabled: 0\n"}, []string{"/phonebook"}},
		{"a shared AudioCodes phone, which nobody can tell of a logout", "00005e0053e9", "audiocodes-445hd", "8-5-1", &Shared{Person: true},
			[]string{"provisioning/corporate_directory_uri=\n", "lync/corporate_directory/enabled=0\n"}, []string{"phonebook"}},
	} {
		e, b := newBookEnv(t)
		b.of = tc.of
		e.store.AddDevice(Device{ID: "17", DepartmentID: 1, Username: "dev-17", Password: "sip-pass-17", Name: "Anna Fischer", Extension: "201", Enabled: true, Shared: tc.shared})
		files, err := e.svc.Preview(context.Background(), e.set, e.phone(tc.mac, tc.model, "17"))
		if err != nil {
			t.Fatal(err)
		}
		all := ""
		for _, f := range files {
			all += f.Content
		}
		for _, want := range tc.want {
			if !strings.Contains(all, want) {
				t.Errorf("%s: no %q", tc.name, want)
			}
		}
		for _, not := range tc.not {
			if strings.Contains(all, not) {
				t.Errorf("%s: %q is there", tc.name, not)
			}
		}
	}
}

// The audit log has a line for each list that went out, not for each time
// a phone asked, and the fetch log one an hour.
func TestThePhonebooksLoadsDoNotFillTheLogs(t *testing.T) {
	e, b := newBookEnv(t)
	ph := e.phone("001565aabb01", "yealink-t54w", "17")
	req := e.own(ph, PhonebookFile, yealinkUAStr)
	logs := func(what string, audits, fetches int) {
		t.Helper()
		_, n, err := e.store.Fetches(context.Background(), FetchFilter{AllDepartments: true}, 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(e.audits) != audits || n != fetches {
			t.Errorf("%s: %d audit entries and %d fetches, want %d and %d", what, len(e.audits), n, audits, fetches)
		}
	}
	for range 3 * phonebooksPerMinute {
		e.get(req)
	}
	logs("a phone that asks all the time", 1, 2) // the load, and that it was too often
	e.clock.Add(5 * time.Minute)
	e.get(req)
	logs("the same list", 1, 2)
	e.clock.Add(time.Hour)
	e.get(req)
	logs("an hour later", 1, 3)
	b.contacts = b.contacts[:1]
	e.get(req)
	logs("another list", 2, 4)
	req.Address = "192.0.2.11"
	e.clock.Add(48 * time.Hour)
	e.get(req)
	e.get(req)
	logs("refused elsewhere", 3, 5)
}

// Whoever has a phone's URL cannot try models and MAC addresses out on the
// phonebook, and a phone that asks for it with another program locks nobody
// out.
func TestGuessesAtThePhonebookCount(t *testing.T) {
	for _, tc := range []struct {
		ua     string
		status int
	}{
		{"Yealink SIP-T46U 108.86.0.20 00:15:65:aa:bb:01", 404},
		{"Yealink SIP-T54W 96.86.0.100 00:15:65:aa:bb:02", 404},
		{"Mozilla/5.0", 200},
	} {
		e, _ := newBookEnv(t)
		ph := e.phone("001565aabb01", "yealink-t54w", "17")
		for range 30 {
			e.get(e.own(ph, PhonebookFile, tc.ua))
		}
		if got := e.get(e.own(ph, "001565aabb01.cfg", yealinkUAStr)); got.status != tc.status {
			t.Errorf("after 30 requests as %q the phone's file answers %d, want %d", tc.ua, got.status, tc.status)
		}
	}
}

// What the makers' text formats cannot carry is left out or takes a place of its
// own, and a phone gets no more entries than it keeps.
func TestAPhonebookFitsItsMakersFormat(t *testing.T) {
	odd := []Contact{{Name: "Meyer, \"Lu\"\nAnna", Company: "A, B", Numbers: []ContactNumber{{"work", "1"}, {"work", "2"}, {"work", "3"}, {"home", "4"}, {"other", "5"}}},
		{Name: "Nobody"}}
	if got, want := mitelPhonebook(odd), "Meyer Lu Anna,,A B,,,,,,,,,,,,,,,4,1,1,1,2,1,2,7,1,3,4,1,4\n"; got != want {
		t.Errorf("Mitel:\n%s\nwant\n%s", got, want)
	}
	if got, want := audiocodesPhonebook(odd), "Meyer Lu Anna,1,4,\nMeyer Lu Anna,2,,\nMeyer Lu Anna,3,,\nMeyer Lu Anna,5,,\n"; got != want {
		t.Errorf("AudioCodes:\n%s\nwant\n%s", got, want)
	}
	if mitelPhonebook(nil) != "" || audiocodesPhonebook(nil) != "" {
		t.Error("an empty phonebook has a line")
	}
	for _, tc := range []struct {
		mac, model, ua, entry string
		most                  int
	}{
		{"000413aabb01", "snom-d385", snomUAStr, "<contact ", 1000}, {"00005e0053f4", "mitel-6930", mitelUAStr, "\n", MaxContacts},
		{"00005e0053e9", "audiocodes-445hd", audiocodesUAStr, "\n", 700}, {"001565aabb01", "yealink-t54w", yealinkUAStr, "<DirectoryEntry>", MaxContacts},
	} {
		e, b := newBookEnv(t)
		b.contacts = slices.Repeat(b.contacts[:1], MaxContacts)
		got := e.get(e.own(e.phone(tc.mac, tc.model, "17"), PhonebookFile, tc.ua))
		if n := strings.Count(got.body, tc.entry); got.status != 200 || n != tc.most {
			t.Errorf("%s: %d with %d entries, want %d", tc.model, got.status, n, tc.most)
		}
	}
}
