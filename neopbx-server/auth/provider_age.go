package auth

import "time"

// ProviderSignInDue reports whether the provider's word asks for a new sign-in
// there by now (accounts.provider_sign_in_due, zero for no).
func ProviderSignInDue(due, now time.Time) bool { return !due.IsZero() && !now.Before(due) }

// ProviderSignInStale reports whether the last sign-in at the provider is older
// than days, 0 for any age.
func ProviderSignInStale(signedInAt, now time.Time, days int) bool {
	return days > 0 && (signedInAt.IsZero() || now.Sub(signedInAt) > time.Duration(days)*24*time.Hour)
}
