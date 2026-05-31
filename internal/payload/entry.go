package payload

import (
	"net"
	"strings"
)

// Entry is one hostname's desired exposure in the sync layer.
type Entry struct {
	Hostname     string
	State        State
	Policy       string // UUID for private; empty for public
	ZoneID       string
	LocalService string
	Note         string // diagnostic, e.g. "from app myapp"
}

// Validate checks entry invariants before sync.
func (e Entry) Validate() error {
	if e.Hostname == "" {
		return ErrEmptyHostname
	}
	if !isDNSShapedHostname(e.Hostname) {
		return ErrInvalidHostname
	}
	switch e.State {
	case StatePrivate:
		if e.Policy == "" {
			return ErrPrivateNeedsPolicy
		}
	case StatePublic:
		if e.Policy != "" {
			return ErrPublicHasPolicy
		}
	default:
		return ErrInvalidState
	}
	if e.LocalService == "" {
		return ErrEmptyLocalService
	}
	return nil
}

func isDNSShapedHostname(host string) bool {
	if host == "" || strings.Contains(host, " ") {
		return false
	}
	if strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") {
		return false
	}
	// Must contain at least one label and a TLD-like final segment.
	if !strings.Contains(host, ".") {
		return false
	}
	// Reject IP literals.
	if net.ParseIP(host) != nil {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" {
			return false
		}
	}
	return true
}
