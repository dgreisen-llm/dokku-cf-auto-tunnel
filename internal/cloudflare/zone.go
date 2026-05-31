package cloudflare

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/payload"
)

// ErrZoneNotFound means no zone matched the hostname suffix.
var ErrZoneNotFound = fmt.Errorf("no matching DNS zone for hostname")

// ZoneResolver resolves ZoneID on payload entries (cached per run).
type ZoneResolver struct {
	client Client
	zones  []Zone
	once   sync.Once
	load   func(context.Context) ([]Zone, error)
	err    error
}

// NewZoneResolver returns a resolver that lists zones once per run.
func NewZoneResolver(c Client) *ZoneResolver {
	return &ZoneResolver{
		client: c,
		load: func(ctx context.Context) ([]Zone, error) {
			return c.ListZones(ctx)
		},
	}
}

func (z *ZoneResolver) zonesCached(ctx context.Context) ([]Zone, error) {
	z.once.Do(func() {
		z.zones, z.err = z.load(ctx)
	})
	return z.zones, z.err
}

// ResolveEntry fills ZoneID when empty using longest suffix match.
func (z *ZoneResolver) ResolveEntry(ctx context.Context, e *payload.Entry) error {
	if e.ZoneID != "" {
		return nil
	}
	zones, err := z.zonesCached(ctx)
	if err != nil {
		return err
	}
	id, ok := MatchZone(zones, e.Hostname)
	if !ok {
		return fmt.Errorf("%w: %s", ErrZoneNotFound, e.Hostname)
	}
	e.ZoneID = id
	return nil
}

// ResolveDesiredSet fills ZoneID on all entries with empty ZoneID.
func (z *ZoneResolver) ResolveDesiredSet(ctx context.Context, set *payload.DesiredSet) error {
	for i := range set.Entries {
		if err := z.ResolveEntry(ctx, &set.Entries[i]); err != nil {
			return err
		}
	}
	return nil
}

// MatchZone picks the zone with the longest name suffix matching hostname.
func MatchZone(zones []Zone, hostname string) (string, bool) {
	host := strings.ToLower(hostname)
	var best Zone
	found := false
	for _, z := range zones {
		zoneName := strings.ToLower(z.Name)
		if host == zoneName || strings.HasSuffix(host, "."+zoneName) {
			if !found || len(zoneName) > len(best.Name) {
				best = z
				found = true
			}
		}
	}
	if !found {
		return "", false
	}
	return best.ID, true
}
