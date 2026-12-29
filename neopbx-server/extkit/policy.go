package extkit

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// ErrPermissionBlocked is returned when a package requests an immutable
// hard-blocked capability.
var ErrPermissionBlocked = errors.New("extkit: permission is permanently blocked")

// ErrPermissionUnknown is returned when a package requests an unknown
// permission name.
var ErrPermissionUnknown = errors.New("extkit: unknown permission")

// BlockedPermissionError names the blocked capability and why it is off-limits.
type BlockedPermissionError struct {
	Permission string
}

func (e *BlockedPermissionError) Error() string {
	return fmt.Sprintf("%s: %s", ErrPermissionBlocked.Error(), e.Permission)
}

func (e *BlockedPermissionError) Is(target error) bool { return target == ErrPermissionBlocked }

// blockedPrefixes cannot be requested or granted to any plugin, even by an owner.
var blockedPrefixes = []string{
	"emergency.",
	"secret.",
	"secrets.",
}

// blockedExact lists individual capabilities that are permanently off-limits.
var blockedExact = map[string]bool{
	"audit.write":        true,
	"audit.delete":       true,
	"auth.bypass":        true,
	"account.impersonate": true,
	"role.edit":          true,
	"role.assign":        true,
	"security.firewall":  true,
	"security.addresses": true,
	"sip.raw":            true,
	"asterisk.raw":       true,
	"server.ssh":         true,
	"backup.restore":     true,
	"token.manage":       true,
	"plugin.manage":      true,
}

// SensitivePermissions require explicit admin approval and step-up auth
// when granting to a plugin.
var SensitivePermissions = map[string]bool{
	"call.control":     true,
	"call.dial":        true,
	"call.listen":      true,
	"recording.view":   true,
	"recording.delete": true,
	"transcript.view":  true,
	"network.outbound": true,
	"fax.send":         true,
	"chat.edit":        true,
}

// AllowedPluginPermissions is the explicit allowlist of capabilities a
// plugin manifest may request.
var AllowedPluginPermissions = map[string]bool{
	"account.view":      true,
	"department.view":   true,
	"extension.view":    true,
	"device.view":       true,
	"presence.view":     true,
	"officehours.view":  true,
	"ringgroup.view":    true,
	"queue.view":        true,
	"ivr.view":          true,
	"callflow.view":     true,
	"callflow.step":     true,
	"phonebook.view":    true,
	"phonebook.edit":    true,
	"lookup.search":     true,
	"lookup.provide":    true,
	"number.view":       true,
	"parking.view":      true,
	"conference.view":   true,
	"call.view":         true,
	"call.control":      true,
	"call.dial":         true,
	"call.listen":       true,
	"recording.view":    true,
	"recording.delete":  true,
	"transcript.view":   true,
	"voicemail.view":    true,
	"fax.view":          true,
	"fax.send":          true,
	"report.view":       true,
	"chat.view":         true,
	"chat.edit":         true,
	"meeting.view":      true,
	"audit.view":        true,
	"storage.kv":        true,
	"network.outbound":  true,
	"ui.console":        true,
	"ui.caller":         true,
	"ui.desktop":        true,
	"ui.extension":      true,
	"ui.mobile":         true,
}

// IsBlockedPermission reports whether perm is permanently off-limits for plugins.
func IsBlockedPermission(perm string) bool {
	p := strings.ToLower(strings.TrimSpace(perm))
	if blockedExact[p] {
		return true
	}
	for _, prefix := range blockedPrefixes {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

// ValidatePluginPermissions checks requested plugin permissions against
// the permanent deny list and explicit allowlist, returning sorted standard
// and sensitive lists.
func ValidatePluginPermissions(perms []string) (standard []string, sensitive []string, err error) {
	seen := map[string]bool{}
	for _, raw := range perms {
		p := strings.ToLower(strings.TrimSpace(raw))
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		if IsBlockedPermission(p) {
			return nil, nil, &BlockedPermissionError{Permission: p}
		}
		if !AllowedPluginPermissions[p] {
			return nil, nil, fmt.Errorf("%w: %s", ErrPermissionUnknown, p)
		}
		if SensitivePermissions[p] {
			sensitive = append(sensitive, p)
		} else {
			standard = append(standard, p)
		}
	}
	sort.Strings(standard)
	sort.Strings(sensitive)
	return standard, sensitive, nil
}

// RequiresStepUp reports whether any permission in perms is sensitive.
func RequiresStepUp(perms []string) bool {
	return slices.ContainsFunc(perms, func(p string) bool {
		return SensitivePermissions[strings.ToLower(strings.TrimSpace(p))]
	})
}
