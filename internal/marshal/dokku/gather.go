package dokku

import (
	"context"
	"fmt"
	"strings"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/payload"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/pluginconfig"
)

const (
	configKeyState  = "CF_AUTO_TUNNEL_STATE"
	configKeyPolicy = "CF_AUTO_TUNNEL_POLICY"
	configKeyHost   = "CF_AUTO_TUNNEL_HOST"

	localServiceDefault = "http://localhost:80"
)

// GatherOptions configures Dokku gather (zero Paths uses production defaults).
type GatherOptions struct {
	Paths pluginconfig.Paths
}

// Gather builds the complete desired set from Dokku app and plugin configuration.
func Gather(ctx context.Context, r Runner, opts GatherOptions) (payload.DesiredSet, error) {
	paths := opts.Paths
	if paths.DataFile == "" && paths.StoreDir == "" {
		paths = pluginconfig.DefaultPaths()
	}
	cfg, err := pluginconfig.Load(paths)
	if err != nil {
		return payload.DesiredSet{}, err
	}

	appsOut, err := r.Run(ctx, "apps:list")
	if err != nil {
		return payload.DesiredSet{}, err
	}
	apps := parseAppsList(appsOut)

	var entries []payload.Entry
	for _, app := range apps {
		appEntries, err := gatherApp(ctx, r, app, cfg.DefaultPolicyUUID)
		if err != nil {
			return payload.DesiredSet{}, err
		}
		entries = append(entries, appEntries...)
	}

	desired := payload.DesiredSet{Entries: entries}
	if err := desired.Validate(); err != nil {
		return payload.DesiredSet{}, err
	}
	return desired, nil
}

func gatherApp(ctx context.Context, r Runner, app, defaultPolicy string) ([]payload.Entry, error) {
	stateRaw, err := configGet(ctx, r, app, configKeyState)
	if err != nil {
		return nil, err
	}
	state, err := payload.ParseState(strings.TrimSpace(stateRaw))
	if err != nil {
		if err == payload.ErrStateNone {
			return nil, nil
		}
		return nil, fmt.Errorf("%w for app %s: %v", ErrAppInvalidState, app, err)
	}

	policyRaw, err := configGet(ctx, r, app, configKeyPolicy)
	if err != nil {
		return nil, err
	}
	policy := strings.TrimSpace(policyRaw)

	hostRaw, err := configGet(ctx, r, app, configKeyHost)
	if err != nil {
		return nil, err
	}

	hosts, err := resolveHostnames(ctx, r, app, strings.TrimSpace(hostRaw))
	if err != nil {
		return nil, err
	}

	if state == payload.StatePublic && policy != "" {
		return nil, fmt.Errorf("%w for app %s", ErrAppPublicWithPolicy, app)
	}

	policyForEntry, err := resolvePolicy(state, policy, defaultPolicy, app)
	if err != nil {
		return nil, err
	}

	note := "from app " + app
	var entries []payload.Entry
	for _, host := range hosts {
		entries = append(entries, payload.Entry{
			Hostname:     host,
			State:        state,
			Policy:       policyForEntry,
			LocalService: localServiceDefault,
			Note:         note,
		})
	}
	return entries, nil
}

func resolvePolicy(state payload.State, override, defaultPolicy, app string) (string, error) {
	if state != payload.StatePrivate {
		return "", nil
	}
	if override != "" {
		return override, nil
	}
	if defaultPolicy != "" {
		return defaultPolicy, nil
	}
	return "", fmt.Errorf("%w for app %s", ErrPrivateNoDefaultPolicy, app)
}

func resolveHostnames(ctx context.Context, r Runner, app, hostOverride string) ([]string, error) {
	if hostOverride != "" {
		return splitHosts(hostOverride), nil
	}
	out, err := r.Run(ctx, "domains:report", app, "--domains-app")
	if err != nil {
		return nil, err
	}
	domains := parseDomainsReport(out)
	if len(domains) == 0 {
		return nil, fmt.Errorf("%w %s", ErrAppNoHostname, app)
	}
	return []string{domains[0]}, nil
}

func splitHosts(raw string) []string {
	parts := strings.Split(raw, ",")
	var hosts []string
	for _, p := range parts {
		h := strings.TrimSpace(p)
		if h != "" {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

func configGet(ctx context.Context, r Runner, app, key string) (string, error) {
	return r.Run(ctx, "config:get", app, key)
}

func parseAppsList(out string) []string {
	var apps []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "====") {
			continue
		}
		apps = append(apps, line)
	}
	return apps
}

func parseDomainsReport(out string) []string {
	var domains []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		domains = append(domains, line)
	}
	return domains
}
