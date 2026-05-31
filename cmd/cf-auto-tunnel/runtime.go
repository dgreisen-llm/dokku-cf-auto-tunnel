package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/cloudflare"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/lock"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/marshal/dokku"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/payload"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/pluginconfig"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/sync"
)

// Runtime holds injectable dependencies for subcommands (tests override fields).
type Runtime struct {
	Out    io.Writer
	ErrOut io.Writer
	Runner dokku.Runner
	Paths  pluginconfig.Paths

	// ReconcileFn runs gather+sync+lock; return exit code (0 ok, 1 failure).
	ReconcileFn func(ctx context.Context) (int, error)

	// CFClient, when set, is used instead of constructing an HTTP client (tests).
	CFClient cloudflare.Client

	// Test hooks observe reconcile steps (tests only).
	AfterGather func(payload.DesiredSet)
	BeforeSync  func()
}

func newRuntime() *Runtime {
	paths := pluginconfig.DefaultPaths()
	rt := &Runtime{
		Out:    os.Stdout,
		ErrOut: os.Stderr,
		Runner: dokku.ExecRunner{},
		Paths:  paths,
	}
	rt.ReconcileFn = func(ctx context.Context) (int, error) {
		_, code, err := rt.runReconcile(ctx, false)
		return code, err
	}
	return rt
}

func (rt *Runtime) runReconcile(ctx context.Context, captureReport bool) (*sync.Report, int, error) {
	cfg, err := pluginconfig.Load(rt.gatherPaths())
	if err != nil {
		return nil, 1, err
	}
	release, err := lock.Acquire(cfg.LockPath)
	if err != nil {
		var busy lock.ErrBusy
		if errors.As(err, &busy) {
			_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: already running (pid %d)\n", busy.HoldingPID)
			return nil, 1, err
		}
		return nil, 1, err
	}
	defer release()

	desired, err := dokku.Gather(ctx, rt.Runner, dokku.GatherOptions{Paths: rt.gatherPaths()})
	if err != nil {
		return nil, 1, err
	}
	if rt.AfterGather != nil {
		rt.AfterGather(desired)
	}
	if rt.BeforeSync != nil {
		rt.BeforeSync()
	}

	var cf cloudflare.Client
	if rt.CFClient != nil {
		cf = rt.CFClient
	} else {
		cf = cloudflare.NewHTTPClient(cloudflare.HTTPOptions{Token: cfg.APIToken})
	}
	if err := cloudflare.NewZoneResolver(cf).ResolveDesiredSet(ctx, &desired); err != nil {
		return nil, 1, err
	}
	report, err := sync.Sync(ctx, desired, cf, sync.Options{
		AccountID: cfg.AccountID,
		TunnelID:  cfg.TunnelID,
	})
	if err != nil {
		if !captureReport {
			printReport(rt.Out, report)
		}
		return report, 1, err
	}
	if report != nil && report.Failed() {
		if !captureReport {
			printReport(rt.Out, report)
		}
		return report, 1, sync.ErrHostsFailed
	}
	if !captureReport {
		printReport(rt.Out, report)
	}
	return report, 0, nil
}

func printReport(w io.Writer, report *sync.Report) {
	if report == nil {
		return
	}
	for _, h := range report.Hosts {
		if h.Err != nil {
			_, _ = fmt.Fprintf(w, "%s: failed: %v\n", h.Hostname, h.Err)
		} else {
			_, _ = fmt.Fprintf(w, "%s: ok\n", h.Hostname)
		}
	}
}

func (rt *Runtime) gatherPaths() pluginconfig.Paths {
	if rt.Paths.DataFile == "" && rt.Paths.StoreDir == "" {
		return pluginconfig.DefaultPaths()
	}
	return rt.Paths
}

// NewRuntime returns a production-configured Runtime.
func NewRuntime() *Runtime {
	return newRuntime()
}

// RunReconcile executes gather, zone resolution, and sync (for tests).
func (rt *Runtime) RunReconcile(ctx context.Context, jsonReport bool) (*sync.Report, int, error) {
	return rt.runReconcile(ctx, jsonReport)
}

// Run executes subcommands; used by tests with injected dependencies.
func (rt *Runtime) Run(args []string) int {
	if len(args) == 0 {
		usage()
		return 2
	}
	ctx := context.Background()
	switch args[0] {
	case "report":
		return rt.cmdReport(ctx, args[1:])
	case "set":
		return rt.cmdSet(ctx, args[1:])
	case "config":
		return rt.cmdConfig(ctx, args[1:])
	case "reconcile":
		return rt.cmdReconcile(ctx, args[1:])
	case "internal-trigger":
		return rt.cmdInternalTrigger(ctx, args[1:])
	default:
		usage()
		return 2
	}
}

func runMain(args []string) int {
	return newRuntime().Run(args)
}

func usage() {
	_, _ = fmt.Fprintln(os.Stderr, "usage: cf-auto-tunnel <report|set|config|reconcile|internal-trigger> ...")
}

type reconcileJSON struct {
	Hosts []hostJSON `json:"hosts"`
	OK    bool       `json:"ok"`
}

type hostJSON struct {
	Hostname string `json:"hostname"`
	Error    string `json:"error,omitempty"`
}

func writeReconcileJSON(w io.Writer, report *sync.Report, code int) int {
	out := reconcileJSON{OK: code == 0}
	if report != nil {
		for _, h := range report.Hosts {
			hj := hostJSON{Hostname: h.Hostname}
			if h.Err != nil {
				hj.Error = h.Err.Error()
			}
			out.Hosts = append(out.Hosts, hj)
		}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		return 1
	}
	return code
}
