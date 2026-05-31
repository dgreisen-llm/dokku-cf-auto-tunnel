package sync

import (
	"strings"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/cloudflare"
)

type actualIndex struct {
	accessByHost map[string]cloudflare.AccessApp
	dnsByHost    map[string]cloudflare.DNSRecord
	dnsZone      map[string]string
	inIngress    map[string]bool
	ingress      []cloudflare.IngressRule
}

func indexActual(st *cloudflare.ActualState) actualIndex {
	idx := actualIndex{
		accessByHost: make(map[string]cloudflare.AccessApp),
		dnsByHost:    make(map[string]cloudflare.DNSRecord),
		dnsZone:      make(map[string]string),
		inIngress:    make(map[string]bool),
	}
	for _, a := range st.AccessApps {
		if host, ok := hostFromAccessName(a.Name); ok {
			idx.accessByHost[host] = a
		}
	}
	for zid, recs := range st.DNSByZone {
		for _, r := range recs {
			host := dnsRecordHost(r.Name)
			idx.dnsByHost[host] = r
			idx.dnsZone[host] = zid
		}
	}
	for _, rule := range st.Ingress {
		if rule.Hostname == "" {
			continue
		}
		idx.inIngress[rule.Hostname] = true
		idx.ingress = append(idx.ingress, rule)
	}
	return idx
}

func hostFromAccessName(name string) (string, bool) {
	if !cloudflare.OwnedAccessApp(name) {
		return "", false
	}
	return strings.TrimPrefix(name, cloudflare.AccessAppNamePrefix), true
}

func dnsRecordHost(name string) string {
	return strings.ToLower(strings.TrimSuffix(name, "."))
}
