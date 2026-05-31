package cloudflare_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/cloudflare"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/payload"
)

func Test_resolve_zone_where_exact_zone_match_expect_its_id(t *testing.T) {
	id, ok := cloudflare.MatchZone([]cloudflare.Zone{{ID: "z1", Name: "example.com"}}, "example.com")
	if !ok || id != "z1" {
		t.Fatalf("id=%q ok=%v", id, ok)
	}
}

func Test_resolve_zone_where_subdomain_of_zone_expect_zone_id(t *testing.T) {
	id, ok := cloudflare.MatchZone([]cloudflare.Zone{{ID: "z1", Name: "example.com"}}, "foo.example.com")
	if !ok || id != "z1" {
		t.Fatalf("id=%q ok=%v", id, ok)
	}
}

func Test_resolve_zone_where_multiple_zones_match_expect_longest_suffix_chosen(t *testing.T) {
	zones := []cloudflare.Zone{
		{ID: "broad", Name: "example.com"},
		{ID: "narrow", Name: "staging.example.com"},
	}
	id, ok := cloudflare.MatchZone(zones, "foo.staging.example.com")
	if !ok || id != "narrow" {
		t.Fatalf("id=%q ok=%v", id, ok)
	}
}

func Test_resolve_zone_where_no_zone_matches_hostname_expect_clear_per_host_error(t *testing.T) {
	mock := cloudflare.NewMockClient()
	mock.ProgramResponse("ListZones", []cloudflare.Zone{{ID: "z", Name: "example.com"}})
	r := cloudflare.NewZoneResolver(mock)
	e := &payload.Entry{Hostname: "app.other.org", State: payload.StatePublic, LocalService: "http://localhost:80"}
	err := r.ResolveEntry(context.Background(), e)
	if !errors.Is(err, cloudflare.ErrZoneNotFound) {
		t.Fatalf("err=%v", err)
	}
}

func Test_resolve_zone_where_entry_already_has_zone_id_expect_passed_through_unchanged(t *testing.T) {
	mock := cloudflare.NewMockClient()
	r := cloudflare.NewZoneResolver(mock)
	e := &payload.Entry{Hostname: "h.example.com", ZoneID: "existing", State: payload.StatePublic, LocalService: "http://localhost:80"}
	if err := r.ResolveEntry(context.Background(), e); err != nil || e.ZoneID != "existing" {
		t.Fatalf("zone=%q err=%v", e.ZoneID, err)
	}
}

func Test_resolve_zone_where_zones_list_fails_expect_clear_framework_error(t *testing.T) {
	mock := cloudflare.NewMockClient()
	mock.ProgramError("ListZones", cloudflare.ErrSentinel)
	r := cloudflare.NewZoneResolver(mock)
	e := &payload.Entry{Hostname: "h.example.com", State: payload.StatePublic, LocalService: "http://localhost:80"}
	if err := r.ResolveEntry(context.Background(), e); !errors.Is(err, cloudflare.ErrSentinel) {
		t.Fatalf("err=%v", err)
	}
}

func Test_resolve_zone_where_called_twice_in_one_run_expect_zones_list_cached(t *testing.T) {
	var listCalls atomic.Int32
	mock := cloudflare.NewMockClient()
	mock.ProgramResponse("ListZones", []cloudflare.Zone{{ID: "z", Name: "example.com"}})
	r := cloudflare.NewZoneResolver(mock)
	orig := r
	_ = orig
	// Wrap: count ListZones via mock calls
	set := payload.DesiredSet{Entries: []payload.Entry{
		{Hostname: "a.example.com", State: payload.StatePublic, LocalService: "http://localhost:80"},
		{Hostname: "b.example.com", State: payload.StatePublic, LocalService: "http://localhost:80"},
	}}
	if err := r.ResolveDesiredSet(context.Background(), &set); err != nil {
		t.Fatal(err)
	}
	for _, c := range mock.CallsSnapshot() {
		if c.Method == "ListZones" {
			listCalls.Add(1)
		}
	}
	if listCalls.Load() != 1 {
		t.Fatalf("ListZones calls = %d, want 1", listCalls.Load())
	}
}
