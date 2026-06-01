package dokku_test

import (
	"strings"
	"testing"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/marshal/dokku"
)

func Test_ParseDomainsReport_where_vhosts_are_space_separated_on_one_line_expect_first_hostname(t *testing.T) {
	got := dokku.ParseDomainsReport("first.example.com second.example.com")
	if len(got) != 2 || got[0] != "first.example.com" {
		t.Fatalf("got %v", got)
	}
}

func Test_Gather_where_domains_report_returns_space_separated_vhosts_expect_first_hostname_has_no_embedded_space(t *testing.T) {
	paths := testPaths(t, "")
	r := &fakeRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE": "public",
		},
		domains: map[string][]string{"myapp": {"first.example.com", "second.example.com"}},
	}
	ds := gather(t, r, paths)
	if len(ds.Entries) != 1 {
		t.Fatalf("entries = %+v", ds.Entries)
	}
	if strings.Contains(ds.Entries[0].Hostname, " ") {
		t.Fatalf("hostname must be a single vhost, got %q", ds.Entries[0].Hostname)
	}
	if ds.Entries[0].Hostname != "first.example.com" {
		t.Fatalf("hostname = %q", ds.Entries[0].Hostname)
	}
}
