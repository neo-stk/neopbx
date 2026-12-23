package engine

import (
	"strings"

	"github.com/neodeskapp/neopbx/neopbx-server/asterisk"
)

// ShowName says where the name of the number or the queue a call came in
// on goes on the devices that ring: before or after the caller's name, or
// nowhere (#2663).
type ShowName string

// The places of a ShowName. "" is off.
const (
	ShowNameOff    ShowName = "off"
	ShowNameBefore ShowName = "before"
	ShowNameAfter  ShowName = "after"
)

// ShowNames are the values a setting may have.
var ShowNames = []ShowName{ShowNameOff, ShowNameBefore, ShowNameAfter}

// LineName is the name of the number or queue a call is for.
type LineName struct {
	Name string   `json:"name"`
	Show ShowName `json:"show"`
	// DepartmentID owns the number or the queue: the name shows on the
	// devices of that department only.
	DepartmentID string `json:"department_id"`
}

// lineNames are the names a ringing call may show. A queue's wins over
// that of the number the call came in on.
type lineNames struct {
	Number LineName `json:"number,omitzero"`
	Queue  LineName `json:"queue,omitzero"`
}

func (n lineNames) line() LineName {
	if n.Queue.shows() {
		return n.Queue
	}
	return n.Number
}

func (n LineName) shows() bool {
	return n.Name != "" && (n.Show == ShowNameBefore || n.Show == ShowNameAfter)
}

// ShowQueue names the queue the call waits in; the zero LineName takes the
// name off again, when the call leaves the queue without an agent.
func (c *Call) ShowQueue(n LineName) {
	if c.lineNames.Queue != n {
		c.lineNames.Queue = n
		c.dirty = true
	}
}

// ringName is shown with the name of the call's queue or number, for a
// device that rings: "Sales: Max Weber" or "Max Weber (Sales)", and "Sales"
// alone for a caller without a name. The number stays as it is, so calling
// back works. It changes nothing for a device of another department, for a
// help line, for an emergency call and for a call that may be the emergency
// service calling back.
func (c *Call) ringName(dev Device, shown asterisk.Party) (asterisk.Party, bool) {
	n := c.lineNames.line()
	if !n.shows() || c.shown != nil || c.rec.Emergency || c.helpLine || dev.ExtensionID == "" || c.MayBeCallBack() {
		return shown, false
	}
	ctx, cancel := c.e.command()
	u, err := c.Directory().Extension(ctx, dev.ExtensionID)
	cancel()
	if err != nil || u.DepartmentID != n.DepartmentID {
		return shown, false
	}
	// Asterisk reads a name between quotes when it changes on a ringing
	// phone (showTo)
	line := strings.NewReplacer(`"`, "'", `\`, "/").Replace(n.Name)
	switch {
	case shown.Name == "":
		shown.Name = line
	case n.Show == ShowNameBefore:
		shown.Name = line + ": " + shown.Name
	default:
		shown.Name += " (" + line + ")"
	}
	return shown, true
}
