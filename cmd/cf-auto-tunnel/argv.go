package main

import "strings"

const pluginCommandPrefix = "cf-auto-tunnel:"

// stripPluginCommandTokens removes Dokku-injected cf-auto-tunnel:… argv tokens.
func stripPluginCommandTokens(args []string) []string {
	if len(args) == 0 {
		return args
	}
	out := make([]string, 0, len(args))
	for _, a := range args {
		if strings.HasPrefix(a, pluginCommandPrefix) {
			continue
		}
		out = append(out, a)
	}
	return out
}
