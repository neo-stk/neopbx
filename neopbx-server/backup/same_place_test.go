package backup

import (
	"testing"

	"github.com/neodeskapp/neopbx/neopbx-server/backup/target"
)

// The stored password goes to nobody else, and never less protected.
func TestTheStoredSecretsStayWithTheirServer(t *testing.T) {
	smb := target.Settings{Kind: target.KindSMB, Host: "nas.example", Port: 445, Share: "Backups", User: "pbx", Domain: "FERNHILL"}
	ftp := target.Settings{Kind: target.KindFTP, Host: "nas.example", Port: 21, User: "pbx", TLS: target.TLSExplicit}
	for name, c := range map[string]struct {
		have   target.Settings
		change func(*target.Settings)
		same   bool
	}{
		"nothing":            {smb, func(*target.Settings) {}, true},
		"share and folder":   {smb, func(s *target.Settings) { s.Share, s.Folder = "Other", "pbx" }, true},
		"usual port":         {smb, func(s *target.Settings) { s.Port = 0 }, true},
		"upper case":         {smb, func(s *target.Settings) { s.Host, s.Domain = "NAS.example", "fernhill" }, true},
		"host":               {smb, func(s *target.Settings) { s.Host = "other.example" }, false},
		"port":               {smb, func(s *target.Settings) { s.Port = 1445 }, false},
		"user":               {smb, func(s *target.Settings) { s.User = "other" }, false},
		"domain":             {smb, func(s *target.Settings) { s.Domain = "OTHER" }, false},
		"kind":               {smb, func(s *target.Settings) { s.Kind = target.KindSFTP }, false},
		"FTP folder":         {ftp, func(s *target.Settings) { s.Folder = "pbx" }, true},
		"FTP host":           {ftp, func(s *target.Settings) { s.Host = "other.example" }, false},
		"FTP user":           {ftp, func(s *target.Settings) { s.User = "other" }, false},
		"FTP other TLS":      {ftp, func(s *target.Settings) { s.TLS, s.Port = target.TLSImplicit, 21 }, false},
		"FTP without TLS":    {ftp, func(s *target.Settings) { s.TLS, s.AllowedNetworks = target.TLSNone, []string{"192.0.2.0/24"} }, false},
		"FTP usual settings": {ftp, func(s *target.Settings) { s.TLS, s.Port = "", 0 }, true},
	} {
		next := c.have
		c.change(&next)
		if got := samePlace(c.have, next); got != c.same {
			t.Errorf("%s: %v", name, got)
		}
	}
	one, two := target.Settings{Kind: target.KindFTP, HostKey: "AA"}, target.Settings{Kind: target.KindFTP}
	one.HostKey = "11:22:33:44:55:66:77:88:99:00:11:22:33:44:55:66:77:88:99:00:11:22:33:44:55:66:77:88:99:00:11:22"
	two.HostKey = "sha256 Fingerprint=1122334455667788990011223344556677889900112233445566778899001122"
	if !sameTrust(one, two) || sameTrust(one, target.Settings{Kind: target.KindFTP}) {
		t.Error("one fingerprint in two spellings is one, and none is another")
	}
}
