//go:build !windows

package winfiles

// OwnerOnly and ReadPolicy are Windows' alone.
func OwnerOnly(string, []string) string { return "acl_error" }

// DropEntries has nothing to do elsewhere.
func DropEntries(string) error { return nil }

// ReadPolicy is Windows' alone.
func ReadPolicy(int) (string, []byte) { return "file_unchecked", nil }

// Administrator is Windows' alone.
func Administrator() bool { return false }
