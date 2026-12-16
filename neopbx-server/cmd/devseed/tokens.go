package main

import (
	"context"
	"github.com/neodeskapp/neopbx/neopbx-server/console/signinproof"

	"github.com/neodeskapp/neopbx/neopbx-server/console/auditlog"
	"github.com/neodeskapp/neopbx/neopbx-server/console/authn"
	"github.com/neodeskapp/neopbx/neopbx-server/console/store"
)

// seedTokensChangeSignIn lets API tokens change single sign-on, the
// directory connection and the mail relay (decision P148), as on a server
// that is set up by script: the contract cases change them with a token.
func seedTokensChangeSignIn(ctx context.Context, s *seeder, tx *store.Tx) (string, error) {
	if err := store.PutConfigProved(ctx, tx, signinproof.Server(signinproof.DevSeed), authn.KeyTokensChangeSignIn, "1", s.now); err != nil {
		return "", err
	}
	if err := auditlog.Write(ctx, tx, actor, auditlog.Entry{Action: "devseed.api_tokens_seeded", TargetType: "server_config",
		Details: map[string]any{"api_tokens_change_sign_in": true}}); err != nil {
		return "", err
	}
	return "API tokens may change sign-in and mail server settings", nil
}
