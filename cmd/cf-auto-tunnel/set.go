package main

import (
	"context"
	"fmt"
	"strings"
)

func (rt *Runtime) cmdSet(ctx context.Context, args []string) int {
	if len(args) < 2 {
		_, _ = fmt.Fprintln(rt.ErrOut, "usage: cf-auto-tunnel set <app> none|private|public [--policy <name>]")
		return 2
	}
	app := args[0]
	state := strings.ToLower(args[1])
	var policyFlag string
	for i := 2; i < len(args); i++ {
		if args[i] == "--policy" && i+1 < len(args) {
			policyFlag = args[i+1]
			i++
			continue
		}
		_, _ = fmt.Fprintf(rt.ErrOut, "unknown argument: %s\n", args[i])
		return 2
	}

	if err := rt.validateSetArgs(ctx, app, state, policyFlag); err != nil {
		_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: %v\n", err)
		return 1
	}

	if err := rt.writeSetConfig(ctx, app, state, policyFlag); err != nil {
		_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: %v\n", err)
		return 1
	}

	code, err := rt.ReconcileFn(ctx)
	if err != nil {
		_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: reconcile: %v\n", err)
	}
	if code != 0 {
		return code
	}
	_, _ = fmt.Fprintf(rt.Out, "set %s to %s\n", app, state)
	return 0
}

func (rt *Runtime) validateSetArgs(ctx context.Context, app, state, policyFlag string) error {
	switch state {
	case "none", "private", "public":
	default:
		return fmt.Errorf("invalid state %q", state)
	}
	if policyFlag != "" && (state == "public" || state == "none") {
		return fmt.Errorf("state %q must not set --policy", state)
	}
	apps, err := rt.listApps(ctx)
	if err != nil {
		return err
	}
	for _, a := range apps {
		if a == app {
			return nil
		}
	}
	return ErrAppNotFound
}

func (rt *Runtime) writeSetConfig(ctx context.Context, app, state, policyFlag string) error {
	pairs := []string{"CF_AUTO_TUNNEL_STATE=" + state}
	switch state {
	case "none", "public":
		pairs = append(pairs, "CF_AUTO_TUNNEL_POLICY=")
	case "private":
		if policyFlag != "" {
			pairs = append(pairs, "CF_AUTO_TUNNEL_POLICY="+policyFlag)
		}
	}
	argv := append([]string{"config:set", "--no-restart", app}, pairs...)
	_, err := rt.Runner.Run(ctx, argv...)
	return err
}
