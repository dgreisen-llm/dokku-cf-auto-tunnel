package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/marshal/dokku"
)

// ErrAppNotFound means the named Dokku app does not exist.
var ErrAppNotFound = fmt.Errorf("app not found")

type appReport struct {
	App      string   `json:"app"`
	State    string   `json:"state"`
	Policy   string   `json:"policy,omitempty"`
	Hosts    []string `json:"hosts,omitempty"`
	Hostname string   `json:"hostname,omitempty"` // single-host convenience
}

func (rt *Runtime) cmdReport(ctx context.Context, args []string) int {
	jsonFmt := false
	var app string
	for _, a := range args {
		if a == "--format=json" {
			jsonFmt = true
			continue
		}
		if strings.HasPrefix(a, "-") {
			_, _ = fmt.Fprintf(rt.ErrOut, "unknown flag: %s\n", a)
			return 2
		}
		if app != "" {
			_, _ = fmt.Fprintln(rt.ErrOut, "usage: cf-auto-tunnel report [<app>] [--format=json]")
			return 2
		}
		app = a
	}
	if app == "" {
		return rt.reportAll(ctx, jsonFmt)
	}
	rep, err := rt.inspectApp(ctx, app)
	if err != nil {
		_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: %v\n", err)
		if err == ErrAppNotFound {
			return 1
		}
		return 1
	}
	if jsonFmt {
		return writeJSON(rt.Out, rep)
	}
	printAppReport(rt.Out, rep)
	return 0
}

func (rt *Runtime) reportAll(ctx context.Context, jsonFmt bool) int {
	apps, err := rt.listApps(ctx)
	if err != nil {
		_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: %v\n", err)
		return 1
	}
	if len(apps) == 0 {
		if jsonFmt {
			return writeJSON(rt.Out, []appReport{})
		}
		_, _ = fmt.Fprintln(rt.Out, "no apps")
		return 0
	}
	var reports []appReport
	for _, app := range apps {
		rep, err := rt.inspectApp(ctx, app)
		if err != nil {
			_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: %v\n", err)
			return 1
		}
		reports = append(reports, rep)
	}
	if jsonFmt {
		return writeJSON(rt.Out, reports)
	}
	for _, rep := range reports {
		printTableRow(rt.Out, rep)
	}
	return 0
}

func printTableRow(w io.Writer, rep appReport) {
	hosts := strings.Join(rep.Hosts, ",")
	if hosts == "" {
		hosts = "-"
	}
	pol := rep.Policy
	if pol == "" {
		pol = "-"
	}
	_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", rep.App, rep.State, pol, hosts)
}

func printAppReport(w io.Writer, rep appReport) {
	_, _ = fmt.Fprintf(w, "app: %s\nstate: %s\n", rep.App, rep.State)
	if rep.Policy != "" {
		_, _ = fmt.Fprintf(w, "policy: %s\n", rep.Policy)
	}
	if len(rep.Hosts) > 0 {
		_, _ = fmt.Fprintf(w, "hosts: %s\n", strings.Join(rep.Hosts, ", "))
	}
}

func (rt *Runtime) inspectApp(ctx context.Context, app string) (appReport, error) {
	apps, err := rt.listApps(ctx)
	if err != nil {
		return appReport{}, err
	}
	found := false
	for _, a := range apps {
		if a == app {
			found = true
			break
		}
	}
	if !found {
		return appReport{}, ErrAppNotFound
	}

	stateRaw, err := dokku.ConfigGet(ctx, rt.Runner, app, "CF_AUTO_TUNNEL_STATE")
	if err != nil {
		return appReport{}, err
	}
	stateStr := strings.TrimSpace(stateRaw)
	if stateStr == "" {
		stateStr = "none"
	}
	rep := appReport{App: app, State: stateStr}

	policy, err := dokku.ConfigGet(ctx, rt.Runner, app, "CF_AUTO_TUNNEL_POLICY")
	if err != nil {
		return appReport{}, err
	}
	rep.Policy = strings.TrimSpace(policy)

	hostOverride, err := dokku.ConfigGet(ctx, rt.Runner, app, "CF_AUTO_TUNNEL_HOST")
	if err != nil {
		return appReport{}, err
	}
	hostOverride = strings.TrimSpace(hostOverride)

	if stateStr == "none" || stateStr == "" {
		return rep, nil
	}

	hosts, err := rt.resolveReportHosts(ctx, app, hostOverride)
	if err != nil {
		return appReport{}, err
	}
	rep.Hosts = hosts
	if len(hosts) == 1 {
		rep.Hostname = hosts[0]
	}
	return rep, nil
}

func (rt *Runtime) resolveReportHosts(ctx context.Context, app, hostOverride string) ([]string, error) {
	if hostOverride != "" {
		return splitReportHosts(hostOverride), nil
	}
	out, err := rt.Runner.Run(ctx, "domains:report", app, "--domains-app-vhosts")
	if err != nil {
		return nil, err
	}
	var domains []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			domains = append(domains, line)
		}
	}
	if len(domains) == 0 {
		return nil, nil
	}
	return []string{domains[0]}, nil
}

func splitReportHosts(raw string) []string {
	var hosts []string
	for _, p := range strings.Split(raw, ",") {
		h := strings.TrimSpace(p)
		if h != "" {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

func (rt *Runtime) listApps(ctx context.Context) ([]string, error) {
	out, err := rt.Runner.Run(ctx, "apps:list")
	if err != nil {
		return nil, err
	}
	var apps []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "====") {
			apps = append(apps, line)
		}
	}
	return apps, nil
}

func writeJSON(w io.Writer, v any) int {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return 1
	}
	return 0
}
