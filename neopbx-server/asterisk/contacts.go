package asterisk

import (
	"crypto/md5"
	"encoding/hex"
	"maps"
)

// ListedContact is one contact of Asterisk's own list. Asterisk cuts long
// addresses off there, so Key names it: ContactKey of its address.
type ListedContact struct {
	Resource string
	Key      string
	Status   ContactStatus
}

// ContactKey is what "pjsip show contacts" prints of the hash Asterisk names
// a contact by.
func ContactKey(uri string) string {
	sum := md5.Sum([]byte(uri))
	return hex.EncodeToString(sum[:])[:10]
}

// Contacts keeps the contacts of the endpoints from ContactStatusChange
// events and Asterisk's list (ContactsListed). Asterisk tells only changes,
// and brings the contacts it had back from its database when it starts, so
// after a connection only the list has them all. The zero value is empty. It
// is not safe for concurrent use.
type Contacts struct {
	byResource map[string]map[string]ContactStatus
	listed     bool
	// failed: the list kept failing, so only the events count. An endpoint they
	// told of keeps its entry, also without a contact.
	failed bool
}

// Forget empties the record: a new connection may have missed changes.
func (c *Contacts) Forget() { *c = Contacts{} }

// Listed reports whether the record has Asterisk's list, or goes on without it
// (Fail).
func (c *Contacts) Listed() bool { return c.listed }

// Note takes a change.
func (c *Contacts) Note(ev ContactStatusChange) {
	res, key := ev.Endpoint.Resource, ContactKey(ev.Contact.URI)
	if ev.Contact.Status == ContactRemoved && c.listed {
		delete(c.byResource[res], key)
		if len(c.byResource[res]) == 0 {
			delete(c.byResource, res)
			if c.failed {
				c.keep(res)
			}
		}
		return
	}
	// Until the list is there a removed contact stays as removed: the list
	// may be older than the change
	c.set(res, key, ev.Contact.Status)
}

func (c *Contacts) set(res, key string, st ContactStatus) {
	c.keep(res)
	c.byResource[res][key] = st
}

// keep makes the entry of an endpoint.
func (c *Contacts) keep(res string) {
	if c.byResource == nil {
		c.byResource = map[string]map[string]ContactStatus{}
	}
	if c.byResource[res] == nil {
		c.byResource[res] = map[string]ContactStatus{}
	}
}

// Fail goes on without Asterisk's list, which kept failing: the events have to
// do until a list comes after all, and online, the endpoints that are.
func (c *Contacts) Fail(online []ListedContact) {
	for _, l := range online {
		c.keep(l.Resource)
	}
	for _, all := range c.byResource {
		maps.DeleteFunc(all, func(_ string, st ContactStatus) bool { return st == ContactRemoved })
	}
	c.listed, c.failed = true, true
}

// Unsure reports whether nothing is known about an endpoint's contacts: the
// list failed, the endpoint was not online then and no event told of them.
func (c *Contacts) Unsure(resource string) bool {
	_, told := c.byResource[resource]
	return c.failed && !told
}

// List takes Asterisk's list. What an event told since the connection is
// newer and stays.
func (c *Contacts) List(contacts []ListedContact) {
	for _, l := range contacts {
		if _, told := c.byResource[l.Resource][l.Key]; !told {
			c.set(l.Resource, l.Key, l.Status)
		}
	}
	for res, all := range c.byResource {
		for key, st := range all {
			if st == ContactRemoved {
				delete(all, key)
			}
		}
		if len(all) == 0 {
			delete(c.byResource, res)
		}
	}
	c.listed, c.failed = true, false
}

// Drop forgets an endpoint's contacts.
func (c *Contacts) Drop(resource string) { delete(c.byResource, resource) }

// DropFunc forgets the contacts of the endpoints gone is true for.
func (c *Contacts) DropFunc(gone func(resource string) bool) {
	maps.DeleteFunc(c.byResource, func(res string, _ map[string]ContactStatus) bool { return gone(res) })
}

// Unchecked reports whether an endpoint has a contact Asterisk has not
// checked yet: a new registration before the answer to the first OPTIONS, or
// one from before Asterisk's restart. Asterisk calls the endpoint offline, but
// dials it (#125, #3064). A contact that is unreachable or removed does not
// count.
func (c *Contacts) Unchecked(resource string) bool {
	for _, st := range c.byResource[resource] {
		if st == ContactUnknown || st == ContactNonQualified {
			return true
		}
	}
	return false
}

// Unreached reports whether an endpoint has a contact that did not answer
// Asterisk, or was not asked yet.
func (c *Contacts) Unreached(resource string) bool {
	for _, st := range c.byResource[resource] {
		if st == ContactUnreachable || st == ContactUnknown {
			return true
		}
	}
	return false
}

// Unreachable reports whether an endpoint has a contact that did not answer
// Asterisk, which refuses to dial it from then on.
func (c *Contacts) Unreachable(resource string) bool {
	for _, st := range c.byResource[resource] {
		if st == ContactUnreachable {
			return true
		}
	}
	return false
}

// Refused reports whether Asterisk refuses to dial an endpoint: it has contacts,
// and none of them answered the last check or is still to be checked.
func (c *Contacts) Refused(resource string) bool {
	refused := false
	for _, st := range c.byResource[resource] {
		switch st {
		case ContactUnreachable:
			refused = true
		case ContactRemoved:
		default:
			return false
		}
	}
	return refused
}

// AllUnchecked are the endpoints Unchecked is true for.
func (c *Contacts) AllUnchecked() []string {
	var out []string
	for res := range c.byResource {
		if c.Unchecked(res) {
			out = append(out, res)
		}
	}
	return out
}

// Reachable reports whether a contact of the endpoint answered its last check.
func (c *Contacts) Reachable(resource string) bool {
	for _, st := range c.byResource[resource] {
		if st == ContactReachable {
			return true
		}
	}
	return false
}
