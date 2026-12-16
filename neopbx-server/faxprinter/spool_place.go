package faxprinter

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// The Windows printer's spool file lives in the account's local AppData
// (P140): folder redirection moves the roaming AppData to a share, the
// local one stays on the computer, and the elevated step finds it from the
// account's profile. The printer's folder (state, held count) stays where
// the app keeps its data.

// LocalSpoolFile is the spool file for a printer folder: in the local
// AppData when the folder is the app's own in the roaming AppData, else in
// the folder itself (an app started with --profile), which the elevated
// step refuses as before.
func LocalSpoolFile(dir, roaming, local string) string {
	if roaming != "" && local != "" && strings.EqualFold(filepath.Clean(dir), filepath.Join(roaming, "NeoPBX", "fax-printer")) {
		return filepath.Join(local, "NeoPBX", "fax-printer", "spool", "printout.pdf")
	}
	// A profile's own roaming folder, also another account's (an administrator's
	// set-up or removal for it): the same profile's local folder. One outside the
	// computer's profiles (redirected to a share): the account's local folder in
	// its profile, when it is known
	clean := filepath.Clean(dir)
	parts := []string{"fax-printer", "NeoPBX", "Roaming", "AppData"}
	up := clean
	for _, want := range parts {
		if !strings.EqualFold(filepath.Base(up), want) {
			return SpoolFile(dir)
		}
		up = filepath.Dir(up)
	}
	if local != "" && !strings.EqualFold(filepath.Dir(up), filepath.Dir(filepath.Dir(filepath.Dir(local)))) {
		return filepath.Join(local, "NeoPBX", "fax-printer", "spool", "printout.pdf")
	}
	return filepath.Join(up, "AppData", "Local", "NeoPBX", "fax-printer", "spool", "printout.pdf")
}

// SpoolTaken is the folder where the spool draws the printouts it took,
// next to the spool folder.
func SpoolTaken(spool string) string {
	return filepath.Join(filepath.Dir(filepath.Dir(spool)), "taken")
}

// ForgetSpool deletes the spool and taken folders of a spool file once the
// printer is out of the system.
func ForgetSpool(spool string) error {
	for _, dir := range []string{filepath.Dir(spool), SpoolTaken(spool)} {
		if err := os.RemoveAll(dir); err != nil {
			return fmt.Errorf("faxprinter: %w", err)
		}
	}
	return nil
}

// SpoolPlace says which spool file the account's printer uses now (P140b).
// A printer set up under the earlier folder in the roaming AppData keeps
// it, and the program keeps using it exactly as before, until an
// administrator's step points that printer at the local folder (Windows'
// Set-Printer -PortName, so its queue and anything waiting in it stay).
// Only where the roaming AppData is redirected, where the old printer
// never worked, the printer is the local one from the start, and the old
// one counts as not set up.
type SpoolPlace struct {
	// Dir is the printer's folder; New the spool file in the local AppData.
	Dir, New string
	// Printers lists the NeoPBX Fax printers with their ports.
	Printers func() []WinPrinter
	// Redirected: the roaming AppData is not in the account's profile on this computer.
	Redirected bool
}

// WinPrinter is a printer of the system and its port.
type WinPrinter struct{ Name, Port string }

// Current is the spool file the printer writes to now.
func (p SpoolPlace) Current() string {
	old := SpoolFile(p.Dir)
	if strings.EqualFold(old, p.New) || p.Redirected {
		return p.New
	}
	for _, printer := range p.Printers() {
		if strings.EqualFold(printer.Port, old) {
			return old
		}
	}
	return p.New
}

// SettleSpool tidies up after the printer was pointed at the local
// folder: a printout still waiting in the old folder moves along and is
// taken first, and the old spool and taken folders go.
func SettleSpool(dir, newFile string, log func(string)) {
	old := SpoolFile(dir)
	if strings.EqualFold(old, newFile) {
		return
	}
	if fi, err := os.Stat(old); err == nil && fi.Mode().IsRegular() {
		if err := moveFile(old, newFile); err != nil {
			if log != nil {
				log(fmt.Sprintf("spool: the printout in the old folder stays there: %v", err))
			}
			return
		}
		// The account's printer from before wrote it, before the program marked its releases: it is
		// marked as released when it was written, so the next start takes it (Spool.leftByRelease)
		mark := filepath.Join(filepath.Dir(filepath.Dir(newFile)), "released")
		if _, err := os.Stat(mark); os.IsNotExist(err) {
			_ = os.WriteFile(mark, []byte(fmt.Sprintf("%d %d", 1, fi.ModTime().UnixNano())), 0o600)
		}
	}
	_ = os.RemoveAll(filepath.Dir(old))
	_ = os.RemoveAll(filepath.Join(dir, "taken"))
}

// moveFile moves a file to another folder, also onto another drive (a
// roaming AppData on a share), and never over a file that is there.
func moveFile(from, to string) error {
	if _, err := os.Stat(to); err == nil {
		return errors.New("a printout waits in the new folder too")
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	if os.Rename(from, to) == nil {
		return nil
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to+".part", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(to + ".part")
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(to + ".part")
		return err
	}
	if err := os.Rename(to+".part", to); err != nil {
		return err
	}
	in.Close()
	return os.Remove(from)
}
