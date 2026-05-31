package main

import (
	"context"
	"fmt"
)

var validTriggers = map[string]struct{}{
	"post-create":         {},
	"post-domains-update": {},
	"post-delete":         {},
}

func (rt *Runtime) cmdInternalTrigger(ctx context.Context, args []string) int {
	if len(args) < 1 {
		_, _ = fmt.Fprintln(rt.ErrOut, "usage: cf-auto-tunnel internal-trigger <post-create|post-domains-update|post-delete> [<app>]")
		return 2
	}
	event := args[0]
	if _, ok := validTriggers[event]; !ok {
		_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: unknown trigger event %q\n", event)
		return 2
	}
	code, err := rt.ReconcileFn(ctx)
	if err != nil {
		_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: %v\n", err)
	}
	return code
}
