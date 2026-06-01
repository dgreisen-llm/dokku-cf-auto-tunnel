package sync

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/cloudflare"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/payload"
)

// Sync reconciles desired exposure against Cloudflare in three phases.
func Sync(ctx context.Context, desired payload.DesiredSet, cf cloudflare.Client, opts Options) (*Report, error) {
	if err := desired.Validate(); err != nil {
		return nil, err
	}
	if opts.TunnelID == "" {
		return nil, fmt.Errorf("tunnel ID is required")
	}
	accountID, err := resolveAccountID(ctx, cf, opts.AccountID)
	if err != nil {
		return nil, err
	}
	zoneIDs, err := zoneIDsForQuery(ctx, cf, desired)
	if err != nil {
		return nil, err
	}
	actual, err := cloudflare.QueryActual(ctx, cf, accountID, opts.TunnelID, zoneIDs)
	if err != nil {
		return nil, err
	}
	idx := indexActual(actual)
	plans := buildPlans(desired, idx)

	policies, err := cf.ListPolicies(ctx, accountID)
	if err != nil {
		return nil, err
	}
	policyOK := policySet(policies)

	report := &Report{}
	for _, p := range plans {
		report.set(p.hostname, nil)
	}
	if err := checkForeignDNS(ctx, cf, plans, report); err != nil {
		return report, err
	}

	if !needsAnyWrite(plans, desired, idx, opts) {
		if report.Failed() {
			return report, ErrHostsFailed
		}
		return report, nil
	}

	sortPlans(plans)
	phase1OK := make(map[string]bool)
	for _, p := range plans {
		if p.foreignDNS || report.Outcome(p.hostname) != nil {
			continue
		}
		if err := runPhase1(ctx, cf, accountID, opts, p, policyOK, report); err != nil {
			return report, err
		}
		if report.Outcome(p.hostname) == nil {
			phase1OK[p.hostname] = true
		}
	}

	ingress, putNeeded := buildPhase2Ingress(plans, desired, idx, phase1OK, report, opts)
	if putNeeded {
		if err := cf.PutTunnelConfiguration(ctx, accountID, opts.TunnelID, ingress); err != nil {
			return report, err
		}
	}

	phase3Plans := append([]hostPlan(nil), plans...)
	sortPlansPhase3(phase3Plans)
	for _, p := range phase3Plans {
		if p.foreignDNS || report.Outcome(p.hostname) != nil {
			continue
		}
		if p.want == nil {
			runPhase3(ctx, cf, accountID, opts, p, report)
			continue
		}
		if !phase2Included(p, phase1OK, report) {
			continue
		}
		runPhase3(ctx, cf, accountID, opts, p, report)
	}

	if report.Failed() {
		return report, ErrHostsFailed
	}
	return report, nil
}

func resolveAccountID(ctx context.Context, cf cloudflare.Client, configured string) (string, error) {
	if configured != "" {
		return configured, nil
	}
	accounts, err := cf.ListAccounts(ctx)
	if err != nil {
		return "", err
	}
	switch len(accounts) {
	case 0:
		return "", fmt.Errorf("no Cloudflare accounts visible to token")
	case 1:
		return accounts[0].ID, nil
	default:
		return "", ErrMultipleAccounts
	}
}

func zoneIDsForQuery(ctx context.Context, cf cloudflare.Client, d payload.DesiredSet) ([]string, error) {
	ids := uniqueZoneIDs(d)
	zones, err := cf.ListZones(ctx)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{}, len(ids))
	for _, z := range ids {
		seen[z] = struct{}{}
	}
	for _, z := range zones {
		if _, ok := seen[z.ID]; !ok {
			ids = append(ids, z.ID)
			seen[z.ID] = struct{}{}
		}
	}
	sort.Strings(ids)
	return ids, nil
}

func uniqueZoneIDs(d payload.DesiredSet) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, e := range d.Entries {
		if e.ZoneID == "" {
			continue
		}
		if _, ok := seen[e.ZoneID]; ok {
			continue
		}
		seen[e.ZoneID] = struct{}{}
		out = append(out, e.ZoneID)
	}
	sort.Strings(out)
	return out
}

func policySet(policies []cloudflare.Policy) map[string]struct{} {
	m := make(map[string]struct{}, len(policies))
	for _, p := range policies {
		m[p.ID] = struct{}{}
	}
	return m
}

func checkForeignDNS(ctx context.Context, cf cloudflare.Client, plans []hostPlan, report *Report) error {
	for i := range plans {
		p := &plans[i]
		if p.want == nil || !p.phase3CreateDNS {
			continue
		}
		recs, err := cf.ListDNSRecordsByName(ctx, p.want.ZoneID, p.hostname)
		if err != nil {
			return err
		}
		for _, r := range recs {
			if dnsRecordHost(r.Name) != p.hostname {
				continue
			}
			if !cloudflare.OwnedDNSComment(r.Comment) {
				p.foreignDNS = true
				report.set(p.hostname, fmt.Errorf("%w: %s", ErrForeignDNS, p.hostname))
				p.phase3CreateDNS = false
				p.phase1CreateAccess = false
				p.phase1UpdateAccessPolicy = false
				break
			}
		}
	}
	return nil
}

func needsAnyWrite(plans []hostPlan, desired payload.DesiredSet, idx actualIndex, opts Options) bool {
	allOK := make(map[string]bool)
	for _, p := range plans {
		allOK[p.hostname] = true
	}
	report := &Report{}
	_, putNeeded := buildPhase2Ingress(plans, desired, idx, allOK, report, opts)
	if putNeeded {
		return true
	}
	for _, p := range plans {
		if p.foreignDNS {
			return true
		}
		if p.phase1CreateAccess || p.phase1UpdateAccessPolicy || p.phase1DeleteDNS ||
			p.phase3CreateDNS || p.phase3DeleteAccess {
			return true
		}
	}
	return false
}

func runPhase1(ctx context.Context, cf cloudflare.Client, accountID string, opts Options, p hostPlan, policyOK map[string]struct{}, report *Report) error {
	if p.want == nil {
		if p.phase1DeleteDNS && p.dns != nil {
			if err := cf.DeleteDNSRecord(ctx, p.dnsZone, p.dns.ID); err != nil {
				report.set(p.hostname, err)
			}
		}
		return nil
	}
	if p.phase1CreateAccess {
		if _, ok := policyOK[p.want.Policy]; !ok {
			report.set(p.hostname, fmt.Errorf("%w: %s", ErrPolicyMissing, p.want.Policy))
			return nil
		}
		_, err := cf.CreateAccessApp(ctx, accountID, cloudflare.CreateAccessAppRequest{
			Name:     cloudflare.FormatAccessAppName(p.hostname),
			Hostname: p.hostname,
			PolicyID: p.want.Policy,
		})
		if err != nil {
			report.set(p.hostname, err)
		}
		return nil
	}
	if p.phase1UpdateAccessPolicy && p.access != nil {
		if _, ok := policyOK[p.want.Policy]; !ok {
			report.set(p.hostname, fmt.Errorf("%w: %s", ErrPolicyMissing, p.want.Policy))
			return nil
		}
		if err := cf.UpdateAccessApp(ctx, accountID, p.access.ID, cloudflare.UpdateAccessAppRequest{
			PolicyID: p.want.Policy,
		}); err != nil {
			report.set(p.hostname, err)
		}
	}
	return nil
}

func phase2Included(p hostPlan, phase1OK map[string]bool, report *Report) bool {
	if p.want == nil || p.foreignDNS {
		return false
	}
	if p.want.State == payload.StatePrivate && (p.phase1CreateAccess || p.phase1UpdateAccessPolicy) {
		if p.phase1CreateAccess {
			return phase1OK[p.hostname]
		}
		return true
	}
	if report.Outcome(p.hostname) != nil {
		return false
	}
	return true
}

func buildPhase2Ingress(plans []hostPlan, desired payload.DesiredSet, idx actualIndex, phase1OK map[string]bool, report *Report, opts Options) ([]cloudflare.IngressRule, bool) {
	included := make(map[string]bool)
	for _, e := range desired.Entries {
		for _, p := range plans {
			if p.hostname == e.Hostname && phase2Included(p, phase1OK, report) {
				included[e.Hostname] = true
			}
		}
	}
	ingress := desiredIngress(desired, plans, included, opts)
	actual := appendHostRules(idx.ingress)
	catchAll := opts.catchAll()
	needPut := !ingressEqual(ingress, actual, catchAll)
	return ingress, needPut
}

func desiredIngress(desired payload.DesiredSet, plans []hostPlan, included map[string]bool, opts Options) []cloudflare.IngressRule {
	byHost := make(map[string]string)
	for _, e := range desired.Entries {
		if !included[e.Hostname] {
			continue
		}
		byHost[e.Hostname] = e.LocalService
	}
	hosts := make([]string, 0, len(byHost))
	for h := range byHost {
		hosts = append(hosts, h)
	}
	sort.Strings(hosts)
	out := make([]cloudflare.IngressRule, 0, len(hosts)+1)
	for _, h := range hosts {
		out = append(out, cloudflare.IngressRule{Hostname: h, Service: byHost[h]})
	}
	out = append(out, cloudflare.IngressRule{Service: opts.catchAll()})
	return out
}

func appendHostRules(rules []cloudflare.IngressRule) []cloudflare.IngressRule {
	var out []cloudflare.IngressRule
	for _, r := range rules {
		if r.Hostname != "" {
			out = append(out, r)
		}
	}
	return out
}

func ingressEqual(want, hostOnly []cloudflare.IngressRule, catchAll string) bool {
	if len(want) == 1 && len(hostOnly) == 0 {
		last := want[0]
		return last.Hostname == "" && last.Service == catchAll
	}
	if len(want) == 0 {
		return len(hostOnly) == 0
	}
	if len(want) != len(hostOnly)+1 {
		return false
	}
	for i, r := range hostOnly {
		if r.Hostname != want[i].Hostname || r.Service != want[i].Service {
			return false
		}
	}
	last := want[len(want)-1]
	return last.Hostname == "" && last.Service == catchAll
}

func runPhase3(ctx context.Context, cf cloudflare.Client, accountID string, opts Options, p hostPlan, report *Report) {
	if p.want == nil {
		if p.phase3DeleteAccess && p.access != nil {
			if err := cf.DeleteAccessApp(ctx, accountID, p.access.ID); err != nil {
				report.set(p.hostname, err)
			}
		}
		return
	}
	if p.phase3CreateDNS {
		_, err := cf.CreateDNSRecord(ctx, p.want.ZoneID, cloudflare.CreateDNSRecordRequest{
			Hostname: p.hostname,
			TunnelID: opts.TunnelID,
			Comment:  cloudflare.DNSCommentPrefix,
		})
		if err != nil {
			report.set(p.hostname, err)
		}
	}
	if p.phase3DeleteAccess && p.access != nil {
		if err := cf.DeleteAccessApp(ctx, accountID, p.access.ID); err != nil {
			report.set(p.hostname, err)
		}
	}
}

// MutatingMethods are Client methods that change Cloudflare state.
var MutatingMethods = map[string]bool{
	"CreateAccessApp": true, "UpdateAccessApp": true, "DeleteAccessApp": true,
	"CreateDNSRecord": true, "DeleteDNSRecord": true, "PutTunnelConfiguration": true,
}

// HasMutatingCalls reports whether any call changes Cloudflare state.
func HasMutatingCalls(calls []cloudflare.RecordedCall) bool {
	for _, c := range calls {
		if MutatingMethods[c.Method] {
			return true
		}
	}
	return false
}

func phaseBoundaries(calls []cloudflare.RecordedCall) (phase1End, phase2End int) {
	phase1End = -1
	phase2End = -1
	for i, c := range calls {
		switch c.Method {
		case "PutTunnelConfiguration":
			if phase2End < 0 {
				phase2End = i
			}
		case "CreateAccessApp", "UpdateAccessApp", "DeleteDNSRecord":
			phase1End = i
		}
	}
	return phase1End, phase2End
}

// AssertPhaseOrder fails if mock calls violate three-phase ordering.
func AssertPhaseOrder(t interface {
	Helper()
	Fatalf(string, ...any)
}, calls []cloudflare.RecordedCall) {
	t.Helper()
	p1, p2 := phaseBoundaries(calls)
	if p2 < 0 {
		return
	}
	for i := 0; i < p2; i++ {
		if calls[i].Method == "CreateDNSRecord" || calls[i].Method == "DeleteAccessApp" {
			t.Fatalf("phase 3 call %q before PutTunnelConfiguration at %d", calls[i].Method, p2)
		}
	}
	if p1 >= 0 && p1 > p2 {
		t.Fatalf("phase 1 call at %d after PutTunnelConfiguration at %d", p1, p2)
	}
	for i := p2 + 1; i < len(calls); i++ {
		if calls[i].Method == "CreateAccessApp" || calls[i].Method == "UpdateAccessApp" || calls[i].Method == "DeleteDNSRecord" {
			t.Fatalf("phase 1 call %q after PutTunnelConfiguration", calls[i].Method)
		}
	}
}

// HostnameInPut reports whether host appears in a PutTunnelConfiguration body.
func HostnameInPut(calls []cloudflare.RecordedCall, host string) bool {
	for _, c := range calls {
		if c.Method != "PutTunnelConfiguration" {
			continue
		}
		if len(c.Args) < 3 {
			continue
		}
		ingress, _ := c.Args[2].([]cloudflare.IngressRule)
		for _, r := range ingress {
			if r.Hostname == host {
				return true
			}
		}
	}
	return false
}

// LastPutIngress returns ingress from the last PutTunnelConfiguration call.
func LastPutIngress(calls []cloudflare.RecordedCall) []cloudflare.IngressRule {
	for i := len(calls) - 1; i >= 0; i-- {
		if calls[i].Method == "PutTunnelConfiguration" && len(calls[i].Args) >= 3 {
			ingress, _ := calls[i].Args[2].([]cloudflare.IngressRule)
			return ingress
		}
	}
	return nil
}

// CatchAllLast reports whether the final ingress rule is the catch-all.
func CatchAllLast(ingress []cloudflare.IngressRule) bool {
	if len(ingress) == 0 {
		return false
	}
	last := ingress[len(ingress)-1]
	return last.Hostname == "" && strings.HasPrefix(last.Service, "http_status:")
}
