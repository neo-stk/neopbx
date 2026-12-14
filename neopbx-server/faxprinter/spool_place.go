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
	// set-up or removal for it): the same profile's local folder
	clean := filepath.Clean(dir)
	parts := []string{"fax-printer", "NeoPBX", "Roaming", "AppData"}
	up := clean
	for _, want := range parts {
		if !strings.EqualFold(filepath.Base(up), want) {
			return SpoolFile(dir)
		}
		up = filepath.Dir(up)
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

// SpoolMove takes a printer set up under the earlier spool folder (in the
// printer's folder, so in the roaming AppData) to the local one (P140a).
type SpoolMove struct {
	// Dir is the printer's folder; New the spool file in the local AppData.
	Dir, New string
	// Printers lists the NeoPBX Fax printers with their ports.
	Printers func() []WinPrinter
	// Jobs counts the jobs in a printer's queue.
	Jobs func(printer string) (int, error)
	// Delete removes a printer with the account's own right to do so.
	Delete func(printer string) error
	Log    func(string)
}

// WinPrinter is a printer of the system and its port.
type WinPrinter struct{ Name, Port string }

// Choose returns the spool file to use now. Only with move it changes
// anything: a file waiting in the old folder is taken first, and the old
// printer goes only while its queue is empty; with printouts in it the
// program keeps using it and moves at a later start. Without move it only
// says which printer is the account's (add and remove).
func (m SpoolMove) Choose(move bool) string {
	old := SpoolFile(m.Dir)
	if strings.EqualFold(old, m.New) {
		return m.New
	}
	var oldPrinter *WinPrinter
	for _, p := range m.Printers() {
		if strings.EqualFold(p.Port, old) {
			oldPrinter = &p
			break
		}
	}
	fi, err := os.Stat(old)
	waits := err == nil && fi.Mode().IsRegular()
	if oldPrinter != nil {
		if !move {
			return old
		}
		n, err := m.Jobs(oldPrinter.Name)
		if waits || err != nil || n > 0 {
			m.log("spool: the printer moves to the local folder at a later start: printouts wait in it")
			return old
		}
		if err := m.Delete(oldPrinter.Name); err != nil {
			m.log(fmt.Sprintf("spool: the old printer stays: %v", err))
			return old
		}
	}
	if !move {
		return m.New
	}
	if waits {
		if err := moveFile(old, m.New); err != nil {
			m.log(fmt.Sprintf("spool: the printout in the old folder stays there: %v", err))
			return m.New
		}
	}
	_ = os.RemoveAll(filepath.Dir(old))
	_ = os.RemoveAll(filepath.Join(m.Dir, "taken"))
	return m.New
}

func (m SpoolMove) log(line string) {
	if m.Log != nil {
		m.Log(line)
	}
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
