//go:build !windows

package faxprinter

import "errors"

func newDrawer() (pdfDrawer, error) { return nil, errors.New("faxprinter: Windows only") }
