package signinproof

import (
	"errors"
	"testing"
)

// A proof comes only from the minter, handed out once, or from a server
// kind; its zero value proves nothing, and a person's own proof is good
// for their own account alone.
func TestOnlyTheMinterAndTheServerKindsMakeAProof(t *testing.T) {
	if (Proof{}).Valid() || !errors.Is(Require(Proof{}), ErrNoProof) || !errors.Is(RequireFor(Proof{}, 7), ErrNoProof) {
		t.Fatal("the zero proof passes")
	}
	if Server(Kind{}).Valid() {
		t.Fatal("a kind made outside the list passes")
	}
	if err := Require(Server(DirectorySync)); err != nil {
		t.Fatalf("a listed server kind: %v", err)
	}

	mint := Minter()
	func() {
		defer func() {
			if recover() == nil {
				t.Error("the minter was handed out twice")
			}
		}()
		Minter()
	}()
	area := mint("roles", 0)
	if err := RequireFor(area, 7); err != nil {
		t.Errorf("a proof of the check: %v", err)
	}
	if err := RequireOwnSignIn(area, 7); err != nil {
		t.Errorf("a proof of the check for a sign-in: %v", err)
	}
	// A person's own proof is good for their own account's sign-in alone
	own := mint(AreaOwnAccount, 7)
	if err := RequireOwnSignIn(own, 7); err != nil {
		t.Errorf("a person's own proof for their account's sign-in: %v", err)
	}
	if err := RequireOwnSignIn(own, 8); !errors.Is(err, ErrNoProof) {
		t.Errorf("a person's own proof for another account's sign-in: %v", err)
	}
	if err := RequireFor(own, 7); !errors.Is(err, ErrNoProof) {
		t.Errorf("a person's own proof for their account's role or state: %v", err)
	}
	if err := Require(own); !errors.Is(err, ErrNoProof) {
		t.Errorf("a person's own proof for a setting: %v", err)
	}
}

func TestTheSignInSettingsKeysAreGuarded(t *testing.T) {
	for _, k := range []string{"ldap.directory", "mail.smtp", "apps.associations", "server.public_host", "server.public_url",
		"auth.tokens_change_sign_in", "mailtemplates.de", "mailtemplates.zh-TW"} {
		if !GuardedKey(k) {
			t.Errorf("%s is not guarded", k)
		}
	}
	for _, k := range []string{"voicemail.settings", "mailtemplates.", "mail.smtp.x", "ldap.directory.released", "server.public_hostname"} {
		if GuardedKey(k) {
			t.Errorf("%s is guarded", k)
		}
	}
}
