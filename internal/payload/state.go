package payload

import "fmt"

// State is the exposure mode for a hostname (none is omitted before sync).
type State int

const (
	StatePrivate State = iota + 1
	StatePublic
)

func (s State) String() string {
	switch s {
	case StatePrivate:
		return "private"
	case StatePublic:
		return "public"
	default:
		return "unknown"
	}
}

// ParseState parses a lowercase state string from Dokku config.
func ParseState(raw string) (State, error) {
	switch raw {
	case "private":
		return StatePrivate, nil
	case "public":
		return StatePublic, nil
	case "none", "":
		return 0, ErrStateNone
	default:
		return 0, fmt.Errorf("%w: %q", ErrInvalidState, raw)
	}
}

// ErrStateNone means the app should not appear in the desired set.
var ErrStateNone = fmt.Errorf("state is none")
