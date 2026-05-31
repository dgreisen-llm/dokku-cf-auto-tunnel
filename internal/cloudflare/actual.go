package cloudflare

import "context"

// ActualState is ownership-filtered Cloudflare state for reconcile.
type ActualState struct {
	AccessApps []AccessApp
	DNSByZone  map[string][]DNSRecord
	Ingress    []IngressRule
}

// QueryActual loads owned Access apps, owned DNS per zone, and tunnel ingress.
func QueryActual(ctx context.Context, c Client, accountID, tunnelID string, zoneIDs []string) (*ActualState, error) {
	apps, err := c.ListAccessApps(ctx, accountID)
	if err != nil {
		return nil, err
	}
	ownedApps := make([]AccessApp, 0, len(apps))
	for _, a := range apps {
		if OwnedAccessApp(a.Name) {
			ownedApps = append(ownedApps, a)
		}
	}
	dnsByZone := make(map[string][]DNSRecord)
	for _, zid := range zoneIDs {
		recs, err := c.ListDNSRecords(ctx, zid, DNSCommentPrefix)
		if err != nil {
			return nil, err
		}
		filtered := make([]DNSRecord, 0, len(recs))
		for _, r := range recs {
			if OwnedDNSComment(r.Comment) {
				filtered = append(filtered, r)
			}
		}
		dnsByZone[zid] = filtered
	}
	cfg, err := c.GetTunnelConfiguration(ctx, accountID, tunnelID)
	if err != nil {
		return nil, err
	}
	ingress := []IngressRule{}
	if cfg != nil {
		ingress = cfg.Ingress
	}
	return &ActualState{AccessApps: ownedApps, DNSByZone: dnsByZone, Ingress: ingress}, nil
}
