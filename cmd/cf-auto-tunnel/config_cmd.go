package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/pluginconfig"
)

func (rt *Runtime) cmdConfig(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return rt.configList(ctx)
	}
	switch args[0] {
	case "set":
		return rt.configSet(ctx, args[1:])
	case "get":
		return rt.configGet(ctx, args[1:])
	case "unset":
		return rt.configUnset(ctx, args[1:])
	default:
		_, _ = fmt.Fprintln(rt.ErrOut, "usage: cf-auto-tunnel config [set|get|unset] ...")
		return 2
	}
}

func (rt *Runtime) configList(ctx context.Context) int {
	_ = ctx
	paths := rt.gatherPaths()
	keys, err := pluginconfig.ListResolved(paths, true)
	if err != nil {
		_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: %v\n", err)
		return 1
	}
	for _, k := range keys {
		src := sourceLabel(k.Source)
		val := k.Value
		if k.Source == pluginconfig.SourceUnset {
			val = "(not set)"
		}
		_, _ = fmt.Fprintf(rt.Out, "%s\t%s\t%s\n", k.Key, src, val)
	}
	return 0
}

func (rt *Runtime) configSet(ctx context.Context, args []string) int {
	_ = ctx
	if len(args) != 2 {
		_, _ = fmt.Fprintln(rt.ErrOut, "usage: cf-auto-tunnel config set <key> <value>")
		return 2
	}
	key, value := args[0], args[1]
	if !pluginconfig.IsKnownKey(key) {
		_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: %v (known keys: %s)\n", pluginconfig.ErrUnknownKey, formatKnownKeys())
		return 1
	}
	paths := rt.gatherPaths()
	existing, err := pluginconfig.GetKey(paths, key)
	if err != nil {
		_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: %v\n", err)
		return 1
	}
	if err := pluginconfig.SetStore(paths, key, value); err != nil {
		if errors.Is(err, pluginconfig.ErrUnknownKey) {
			_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: %v (known keys: %s)\n", pluginconfig.ErrUnknownKey, formatKnownKeys())
			return 1
		}
		_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: %v\n", err)
		return 1
	}
	if existing.Source == pluginconfig.SourceStore {
		_, _ = fmt.Fprintf(rt.Out, "overwrote %s in store\n", key)
	} else {
		_, _ = fmt.Fprintf(rt.Out, "set %s in store\n", key)
	}
	return 0
}

func (rt *Runtime) configGet(ctx context.Context, args []string) int {
	_ = ctx
	if len(args) != 1 {
		_, _ = fmt.Fprintln(rt.ErrOut, "usage: cf-auto-tunnel config get <key>")
		return 2
	}
	paths := rt.gatherPaths()
	res, err := pluginconfig.GetKey(paths, args[0])
	if err != nil {
		_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: %v\n", err)
		return 1
	}
	switch res.Source {
	case pluginconfig.SourceUnset:
		_, _ = fmt.Fprintf(rt.Out, "%s: not set\n", res.Key)
	case pluginconfig.SourceFile:
		display := res.Value
		if res.Key == pluginconfig.KeyAPIToken {
			display = "<redacted>"
		}
		_, _ = fmt.Fprintf(rt.Out, "%s=%s (source: file)\n", res.Key, display)
	default:
		display := res.Value
		if res.Key == pluginconfig.KeyAPIToken {
			display = "<redacted>"
		}
		_, _ = fmt.Fprintf(rt.Out, "%s=%s (source: store)\n", res.Key, display)
	}
	return 0
}

func (rt *Runtime) configUnset(ctx context.Context, args []string) int {
	_ = ctx
	if len(args) != 1 {
		_, _ = fmt.Fprintln(rt.ErrOut, "usage: cf-auto-tunnel config unset <key>")
		return 2
	}
	key := args[0]
	paths := rt.gatherPaths()
	res, err := pluginconfig.GetKey(paths, key)
	if err != nil {
		_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: %v\n", err)
		return 1
	}
	if res.Source == pluginconfig.SourceFile {
		_, _ = fmt.Fprintf(rt.Out, "%s is set in config file %s (store unset only)\n", key, paths.DataFile)
		return 0
	}
	if err := pluginconfig.UnsetStore(paths, key); err != nil {
		_, _ = fmt.Fprintf(rt.ErrOut, "cf-auto-tunnel: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(rt.Out, "unset %s from store\n", key)
	return 0
}

func sourceLabel(s pluginconfig.KeySource) string {
	switch s {
	case pluginconfig.SourceFile:
		return "file"
	case pluginconfig.SourceStore:
		return "store"
	default:
		return "unset"
	}
}

func formatKnownKeys() string {
	return strings.Join(pluginconfig.KnownKeys(), ", ")
}
