//go:build !linux

package pluginhost

import "errors"

func probeExecutableMemory() error { return nil }

func enableMDWE() error { return errors.New("PR_SET_MDWE is Linux-only") }
