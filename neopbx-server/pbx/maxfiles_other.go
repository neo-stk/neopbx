//go:build !unix

package pbx

func fileLimit() uint64 { return 0 }
