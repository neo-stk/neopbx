package signinproof

import "testing"

// Kind is a write the server makes on its own behalf. Only the kinds below
// exist, and a test holds each one to the packages named next to it.
type Kind struct{ name string }

// The server's own writes of sign-in settings, each with its reason.
var (
	// FirstRun: the first owner and the console address, made once by the
	// setup while no account exists (console/routes/signin).
	FirstRun = Kind{"first_run"}
	// SignIn: a person's own sign-in changes their account's sign-in state:
	// a password hash brought up to date, a second factor's last step, the
	// pending second factor confirmed (console/authn).
	SignIn = Kind{"sign_in"}
	// SignOut: a session or an app sign-in ends itself; signing out always
	// works, also while viewing the console as another account
	// (console/routes/signin, console/routes/appsignin).
	SignOut = Kind{"sign_out"}
	// PasswordLink: whoever holds a password link or an app invitation,
	// made under the check or mailed to the account's own address on
	// request, sets the password or the passkey once and ends the sign-ins
	// before (console/passwordlinks, console/routes/signin,
	// console/routes/appsignin).
	PasswordLink = Kind{"password_link"}
	// EmailConfirmation: a person confirms the address the confirmation
	// mail went to (console/emailconfirm, console/routes/signin).
	EmailConfirmation = Kind{"email_confirmation"}
	// DirectorySync: the directory decides about the accounts it holds:
	// their names, address, state and the role its groups map to, as the
	// directory settings, themselves under the check, say (console/identity).
	DirectorySync = Kind{"directory_sync"}
	// ProviderSignIn: a sign-in with a provider links the account it signs
	// in to, as the provider's settings, themselves under the check, say;
	// never an account with a system role (console/identity).
	ProviderSignIn = Kind{"provider_sign_in"}
	// ProviderLogout: a provider signs out the people it signed in here,
	// with a logout token that passed every check, or by no longer taking a
	// person's refresh token; it ends sign-ins and changes nothing else
	// (console/identity).
	ProviderLogout = Kind{"provider_logout"}
	// CommandLine: root on the server, through neopbx-server's local
	// commands (owner password, accounts), already holds every right
	// (package main).
	CommandLine = Kind{"command_line"}
	// Restore: a restore puts a whole backup's database back, each row
	// written under the check of its own time, and ends every sign-in
	// after it. Only a signed-in person with backup.restore after the
	// step-up, or neopbx-server restore on the server, starts one; a
	// standby's take-over is one (package main).
	Restore = Kind{"restore"}
	// DevSeed: the development seed tool fills a throwaway database
	// (cmd/devseed).
	DevSeed = Kind{"dev_seed"}
	// MailSender: the sender and the notice switches share the mail
	// settings' row with the relay; mail.Store uses this kind only when the
	// relay stays as it is (console/mail).
	MailSender = Kind{"mail_sender"}
	// OtherMailTexts: the texts of mails that have nothing to do with
	// signing in share the row of their language with the sign-in mails';
	// mailtemplates.Save uses this kind only when no sign-in text changes
	// (mailtemplates).
	OtherMailTexts = Kind{"other_mail_texts"}
)

// Server is the proof of a write the server makes on its own behalf.
func Server(k Kind) Proof {
	if k.name == "" {
		return Proof{}
	}
	return Proof{c: &claim{server: k.name}}
}

// ForTest is a proof for a test that writes a sign-in setting directly. It
// panics outside a test binary.
func ForTest() Proof {
	if !testing.Testing() {
		panic("signinproof: ForTest outside a test")
	}
	return Proof{c: &claim{server: "test"}}
}
