package sync

import (
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/cloudflare"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/payload"
)

type hostPlan struct {
	hostname string
	want     *payload.Entry

	access    *cloudflare.AccessApp
	dns       *cloudflare.DNSRecord
	dnsZone   string
	inIngress bool

	phase1CreateAccess       bool
	phase1UpdateAccessPolicy bool
	phase1DeleteDNS          bool
	phase3CreateDNS          bool
	phase3DeleteAccess       bool
	foreignDNS               bool
}

func buildPlans(desired payload.DesiredSet, idx actualIndex) []hostPlan {
	wantByHost := make(map[string]payload.Entry, len(desired.Entries))
	for _, e := range desired.Entries {
		wantByHost[e.Hostname] = e
	}
	hosts := make(map[string]struct{})
	for h := range wantByHost {
		hosts[h] = struct{}{}
	}
	for h := range idx.accessByHost {
		hosts[h] = struct{}{}
	}
	for h := range idx.dnsByHost {
		hosts[h] = struct{}{}
	}
	for h := range idx.inIngress {
		hosts[h] = struct{}{}
	}
	var plans []hostPlan
	for h := range hosts {
		p := hostPlan{hostname: h}
		if e, ok := wantByHost[h]; ok {
			ent := e
			p.want = &ent
		}
		if a, ok := idx.accessByHost[h]; ok {
			cp := a
			p.access = &cp
		}
		if d, ok := idx.dnsByHost[h]; ok {
			cp := d
			p.dns = &cp
			p.dnsZone = idx.dnsZone[h]
		}
		p.inIngress = idx.inIngress[h]
		p.fillActions()
		plans = append(plans, p)
	}
	return plans
}

func (p *hostPlan) fillActions() {
	if p.want == nil {
		if p.dns != nil {
			p.phase1DeleteDNS = true
		}
		if p.access != nil {
			p.phase3DeleteAccess = true
		}
		return
	}
	switch {
	case !p.inIngress:
		// New host.
		if p.want.State == payload.StatePrivate {
			if p.access == nil {
				p.phase1CreateAccess = true
			} else if policyDrift(p.access, p.want.Policy) {
				p.phase1UpdateAccessPolicy = true
			}
		}
		if p.dns == nil {
			p.phase3CreateDNS = true
		}
	case p.want.State == payload.StatePrivate:
		if p.access == nil {
			p.phase1CreateAccess = true
		} else if policyDrift(p.access, p.want.Policy) {
			p.phase1UpdateAccessPolicy = true
		}
		if p.dns == nil {
			p.phase3CreateDNS = true
		}
	case p.want.State == payload.StatePublic:
		if p.access != nil {
			p.phase3DeleteAccess = true
		}
		if p.dns == nil {
			p.phase3CreateDNS = true
		}
	}
}

func policyDrift(app *cloudflare.AccessApp, wantPolicy string) bool {
	if app == nil || wantPolicy == "" {
		return false
	}
	if len(app.PolicyIDs) == 0 {
		// List response omitted policy attachments; do not assume drift (see review C1).
		return false
	}
	return app.PolicyIDs[0] != wantPolicy
}
