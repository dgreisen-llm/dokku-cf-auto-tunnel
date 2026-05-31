package sync

// HostOutcome is the per-host result of a reconcile run.
type HostOutcome struct {
	Hostname string
	Err      error // nil when converged
}

// Report aggregates per-host outcomes from Sync.
type Report struct {
	Hosts []HostOutcome
}

func (r *Report) set(hostname string, err error) {
	for i := range r.Hosts {
		if r.Hosts[i].Hostname == hostname {
			if err != nil {
				r.Hosts[i].Err = err
			}
			return
		}
	}
	r.Hosts = append(r.Hosts, HostOutcome{Hostname: hostname, Err: err})
}

// Failed reports whether any host has a non-nil error.
func (r *Report) Failed() bool {
	for _, h := range r.Hosts {
		if h.Err != nil {
			return true
		}
	}
	return false
}

// Outcome returns the error for a hostname, or nil if converged.
func (r *Report) Outcome(hostname string) error {
	for _, h := range r.Hosts {
		if h.Hostname == hostname {
			return h.Err
		}
	}
	return nil
}
