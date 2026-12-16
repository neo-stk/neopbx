package identity

import "testing"

// Each field that says where the directory is and how it is reached
// makes another server: the stored bind password goes to none of them
// (decision P151b). A field that is not part of it, such as the base DN,
// keeps the same server.
func TestEachFieldOfTheServerMakesAnotherServer(t *testing.T) {
	saved := Directory{Host: "directory.fernhill-it.example", Port: 636, Security: "ldaps", CACertificate: "-----BEGIN CERTIFICATE-----"}
	for name, change := range map[string]func(*Directory){
		"host":                  func(d *Directory) { d.Host = "directory.elsewhere.example" },
		"port":                  func(d *Directory) { d.Port = 6360 },
		"connection type":       func(d *Directory) { d.Security = "starttls" },
		"certificate check":     func(d *Directory) { d.SkipVerify = true },
		"certificate authority": func(d *Directory) { d.CACertificate = "-----BEGIN OTHER CERTIFICATE-----" },
	} {
		other := saved
		change(&other)
		if SameServer(saved, other) {
			t.Errorf("another %s counts as the same server", name)
		}
	}
	same := saved
	same.Host, same.BaseDN = "DIRECTORY.fernhill-it.example", "dc=fernhill,dc=example"
	if !SameServer(saved, same) {
		t.Error("the host in other letter case, or another base DN, counts as another server")
	}
}
