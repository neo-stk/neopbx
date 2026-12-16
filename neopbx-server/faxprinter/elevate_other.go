//go:build !windows

package faxprinter

import (
	"errors"
	"fmt"
	"os"
)

var errWindowsOnly = errors.New("faxprinter: Windows printers are Windows only")

type noSpooler struct{}

func newSpooler() stepSpooler { return noSpooler{} }

func (noSpooler) Printers() ([]stepPrinter, error)        { return nil, errWindowsOnly }
func (noSpooler) Descriptor(string) (string, error)       { return "", errWindowsOnly }
func (noSpooler) SetDescriptor(string, string) error      { return errWindowsOnly }
func (noSpooler) PortExists(string) (bool, error)         { return false, errWindowsOnly }
func (noSpooler) AddPort(string) error                    { return errWindowsOnly }
func (noSpooler) DeletePort(string) error                 { return errWindowsOnly }
func (noSpooler) AddPrinter(string, string, string) error { return errWindowsOnly }
func (noSpooler) SetPort(string, string) error            { return errWindowsOnly }
func (noSpooler) Jobs(string) ([]stepJob, error)          { return nil, errWindowsOnly }
func (noSpooler) DeleteJob(string, uint32) error          { return errWindowsOnly }
func (noSpooler) DeletePrinter(string) error              { return errWindowsOnly }

type noAccount struct{}

func newStepAccount() stepAccount { return noAccount{} }

func (noAccount) Profile(string) (string, error)      { return "", errWindowsOnly }
func (noAccount) User(string) (string, error)         { return "", errWindowsOnly }
func (noAccount) PlainFolders(string, []string) error { return errWindowsOnly }

func elevatedStep(AdminStep) stepOutcome { return failed(errWindowsOnly) }

// RunAdminStep is Windows' administrator's step; elsewhere there is none.
func RunAdminStep([]string) int {
	fmt.Fprintln(os.Stderr, errWindowsOnly)
	return StepRefused
}
