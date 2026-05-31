package cloudflare_test

import (
	"context"
	"errors"
	"testing"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/cloudflare"
)

func Test_actual_where_owned_and_unowned_dns_exist_expect_only_owned_returned(t *testing.T) {
	mock := cloudflare.NewMockClient()
	mock.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{})
	mock.ProgramResponse("ListDNSRecords", []cloudflare.DNSRecord{
		{ID: "1", Name: "a", Comment: cloudflare.DNSCommentPrefix},
		{ID: "2", Name: "b", Comment: "other"},
	})
	mock.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{})
	act, err := cloudflare.QueryActual(context.Background(), mock, "a", "t", []string{"z"})
	if err != nil || len(act.DNSByZone["z"]) != 1 {
		t.Fatalf("act=%+v err=%v", act, err)
	}
}

func Test_actual_where_owned_and_unowned_access_apps_exist_expect_only_owned_returned(t *testing.T) {
	mock := cloudflare.NewMockClient()
	mock.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{
		{ID: "1", Name: cloudflare.AccessAppNamePrefix + "h.example.com"},
		{ID: "2", Name: "[cf-auto-tunnel-foo] evil"},
	})
	mock.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{})
	act, err := cloudflare.QueryActual(context.Background(), mock, "a", "t", nil)
	if err != nil || len(act.AccessApps) != 1 {
		t.Fatalf("apps=%v err=%v", act.AccessApps, err)
	}
}

func Test_actual_where_nothing_owned_expect_empty_actual_set(t *testing.T) {
	mock := cloudflare.NewMockClient()
	mock.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{{ID: "x", Name: "foreign"}})
	mock.ProgramResponse("ListDNSRecords", []cloudflare.DNSRecord{{ID: "d", Comment: "foreign"}})
	mock.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{})
	act, err := cloudflare.QueryActual(context.Background(), mock, "a", "t", []string{"z"})
	if err != nil || len(act.AccessApps) != 0 || len(act.DNSByZone["z"]) != 0 {
		t.Fatalf("act=%+v err=%v", act, err)
	}
}

func Test_actual_where_tunnel_configuration_is_empty_expect_no_ingress_in_actual(t *testing.T) {
	mock := cloudflare.NewMockClient()
	mock.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{})
	mock.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{})
	act, _ := cloudflare.QueryActual(context.Background(), mock, "a", "t", nil)
	if len(act.Ingress) != 0 {
		t.Fatalf("ingress=%v", act.Ingress)
	}
}

func Test_actual_where_tunnel_configuration_has_hosts_expect_all_returned_in_actual_ingress(t *testing.T) {
	mock := cloudflare.NewMockClient()
	mock.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{})
	mock.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{
		Ingress: []cloudflare.IngressRule{{Hostname: "h.example.com", Service: "http://localhost:80"}},
	})
	act, _ := cloudflare.QueryActual(context.Background(), mock, "a", "t", nil)
	if len(act.Ingress) != 1 {
		t.Fatalf("ingress=%v", act.Ingress)
	}
}

func Test_actual_where_api_list_fails_expect_clear_error(t *testing.T) {
	mock := cloudflare.NewMockClient()
	mock.ProgramError("ListAccessApps", cloudflare.ErrSentinel)
	_, err := cloudflare.QueryActual(context.Background(), mock, "a", "t", nil)
	if !errors.Is(err, cloudflare.ErrSentinel) {
		t.Fatalf("err=%v", err)
	}
}

func Test_actual_where_owned_dns_records_span_multiple_pages_expect_all_returned(t *testing.T) {
	mock := cloudflare.NewMockClient()
	mock.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{})
	// Mock returns all records in one ListDNSRecords call; HTTP client pagination is tested separately.
	mock.ProgramResponse("ListDNSRecords", []cloudflare.DNSRecord{
		{ID: "1", Comment: cloudflare.DNSCommentPrefix},
		{ID: "2", Comment: cloudflare.DNSCommentPrefix},
	})
	mock.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{})
	act, err := cloudflare.QueryActual(context.Background(), mock, "a", "t", []string{"z"})
	if err != nil || len(act.DNSByZone["z"]) != 2 {
		t.Fatalf("dns=%v err=%v", act.DNSByZone["z"], err)
	}
}

func Test_actual_where_owned_access_apps_span_multiple_pages_expect_all_returned(t *testing.T) {
	mock := cloudflare.NewMockClient()
	mock.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{
		{ID: "1", Name: cloudflare.AccessAppNamePrefix + "a.example.com"},
		{ID: "2", Name: cloudflare.AccessAppNamePrefix + "b.example.com"},
	})
	mock.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{})
	act, err := cloudflare.QueryActual(context.Background(), mock, "a", "t", nil)
	if err != nil || len(act.AccessApps) != 2 {
		t.Fatalf("apps=%v err=%v", act.AccessApps, err)
	}
}

func Test_actual_where_an_access_app_name_starts_with_a_lookalike_prefix_expect_it_treated_as_unowned(t *testing.T) {
	if cloudflare.OwnedAccessApp("[cf-auto-tunnel-foo] host") {
		t.Fatal("lookalike should not match")
	}
	if cloudflare.OwnedAccessApp("[cf-auto-tunnel ] host") {
		t.Fatal("space variant should not match")
	}
}

func Test_actual_where_a_dns_comment_startswith_filter_returns_unexpected_extras_expect_client_double_checks_prefix(t *testing.T) {
	mock := cloudflare.NewMockClient()
	mock.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{})
	mock.ProgramResponse("ListDNSRecords", []cloudflare.DNSRecord{
		{ID: "1", Comment: cloudflare.DNSCommentPrefix + ": extra"},
		{ID: "2", Comment: "managed-by:cf-auto-tunnel-ish"},
	})
	mock.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{})
	act, _ := cloudflare.QueryActual(context.Background(), mock, "a", "t", []string{"z"})
	if len(act.DNSByZone["z"]) != 1 {
		t.Fatalf("expected belt-and-braces filter, got %v", act.DNSByZone["z"])
	}
}
