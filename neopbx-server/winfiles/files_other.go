//go:build !windows

package winfiles

// OwnerOnly and ReadPolicy are Windows' alone.
func OwnerOnly(string, []string) string { return "acl_error" }

// ReadPolicy is Windows' alone.
func ReadPolicy(int) (string, []byte) { return "file_unchecked", nil }

// Administrator is Windows' alone.
func Administrator() bool { return false }
