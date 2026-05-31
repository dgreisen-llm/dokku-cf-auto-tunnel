package main

import (
	"context"
	"fmt"
)

func (rt *Runtime) cmdReconcile(ctx context.Context, args []string) int {
	jsonFmt := false
	for _, a := range args {
		if a == "--format=json" {
			jsonFmt = true
			continue
		}
		_, _ = fmt.Fprintf(rt.ErrOut, "unknown flag: %s\n", a)
		return 2
	}

	report, code, err := rt.runReconcile(ctx, jsonFmt)
	if jsonFmt {
		if err != nil {
			_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: %v\n", err)
		}
		return writeReconcileJSON(rt.Out, report, code)
	}
	if err != nil {
		_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: %v\n", err)
	}
	return code
}
