package sync

// Options configures a reconcile run.
type Options struct {
	AccountID string
	TunnelID  string
	// CatchAllService is the mandatory final ingress entry (default http_status:404).
	CatchAllService string
}

func (o Options) catchAll() string {
	if o.CatchAllService != "" {
		return o.CatchAllService
	}
	return "http_status:404"
}
