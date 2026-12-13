package auth

import "time"

func ProviderSignInStale(signedInAt, now time.Time, days int) bool {
	return days > 0 && (signedInAt.IsZero() || now.Sub(signedInAt) > time.Duration(days)*24*time.Hour)
}
