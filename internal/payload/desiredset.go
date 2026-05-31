package payload

import (
	"fmt"
	"strings"
)

// DesiredSet is the complete set of hostnames sync should converge.
type DesiredSet struct {
	Entries []Entry
}

// Validate checks the whole set, including duplicate hostnames.
func (d DesiredSet) Validate() error {
	seen := make(map[string][]string)
	for _, e := range d.Entries {
		if err := e.Validate(); err != nil {
			return err
		}
		src := e.Note
		if src == "" {
			src = e.Hostname
		}
		seen[e.Hostname] = append(seen[e.Hostname], src)
	}
	for host, sources := range seen {
		if len(sources) > 1 {
			return fmt.Errorf("%w: %s (sources: %s)", ErrDuplicateHostname, host, strings.Join(sources, ", "))
		}
	}
	return nil
}
