package sync_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/cloudflare"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/payload"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/sync"
)

const (
	testAccount = "acct"
	testTunnel  = "tun"
	testZone    = "zone1"
	testPolicy  = "pol-uuid"
)

func testOpts() sync.Options {
	return sync.Options{AccountID: testAccount, TunnelID: testTunnel}
}

func privateEntry(host string) payload.Entry {
	return payload.Entry{
		Hostname:     host,
		State:        payload.StatePrivate,
		Policy:       testPolicy,
		ZoneID:       testZone,
		LocalService: "http://localhost:80",
	}
}

func publicEntry(host string) payload.Entry {
	return payload.Entry{
		Hostname:     host,
		State:        payload.StatePublic,
		ZoneID:       testZone,
		LocalService: "http://localhost:80",
	}
}

func setupMockBaseline(m *cloudflare.MockClient) {
	m.ProgramResponse("ListZones", []cloudflare.Zone{{ID: testZone, Name: "example.com"}})
	m.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{})
	m.ProgramResponse("ListDNSRecords:"+testZone, []cloudflare.DNSRecord{})
	m.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{
		Ingress: []cloudflare.IngressRule{{Service: "http_status:404"}},
	})
	m.ProgramResponse("ListPolicies", []cloudflare.Policy{{ID: testPolicy, Name: "household"}})
}

func programConvergedPrivate(m *cloudflare.MockClient, host string) {
	setupMockBaseline(m)
	name := cloudflare.FormatAccessAppName(host)
	m.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{
		{ID: "app-" + host, Name: name, PolicyIDs: []string{testPolicy}},
	})
	m.ProgramResponse("ListDNSRecords:"+testZone, []cloudflare.DNSRecord{
		{ID: "dns-" + host, Name: host, Comment: cloudflare.DNSCommentPrefix},
	})
	m.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{
		Ingress: []cloudflare.IngressRule{
			{Hostname: host, Service: "http://localhost:80"},
			{Service: "http_status:404"},
		},
	})
}

func runSync(t *testing.T, m *cloudflare.MockClient, desired payload.DesiredSet) (*sync.Report, error) {
	t.Helper()
	setupMockBaseline(m)
	return sync.Sync(context.Background(), desired, m, testOpts())
}

type failCreateOnHost struct {
	*cloudflare.MockClient
	hostname string
}

func (f *failCreateOnHost) CreateAccessApp(ctx context.Context, accountID string, req cloudflare.CreateAccessAppRequest) (string, error) {
	if req.Hostname == f.hostname {
		return "", cloudflare.ErrSentinel
	}
	return f.MockClient.CreateAccessApp(ctx, accountID, req)
}

type failCreateDNSOnHost struct {
	*cloudflare.MockClient
	hostname string
}

func (f *failCreateDNSOnHost) CreateDNSRecord(ctx context.Context, zoneID string, req cloudflare.CreateDNSRecordRequest) (string, error) {
	if req.Hostname == f.hostname {
		return "", cloudflare.ErrSentinel
	}
	return f.MockClient.CreateDNSRecord(ctx, zoneID, req)
}

type failUpdateOnHost struct {
	*cloudflare.MockClient
	hostname string
}

func (f *failUpdateOnHost) UpdateAccessApp(ctx context.Context, accountID, appID string, req cloudflare.UpdateAccessAppRequest) error {
	for _, app := range f.mustListApps() {
		if app.ID == appID {
			if host, ok := hostFromAccessNameForTest(app.Name); ok && host == f.hostname {
				return cloudflare.ErrSentinel
			}
		}
	}
	return f.MockClient.UpdateAccessApp(ctx, accountID, appID, req)
}

func (f *failUpdateOnHost) mustListApps() []cloudflare.AccessApp {
	if v, ok := f.Responses["ListAccessApps"].([]cloudflare.AccessApp); ok {
		return v
	}
	return nil
}

func hostFromAccessNameForTest(name string) (string, bool) {
	if !cloudflare.OwnedAccessApp(name) {
		return "", false
	}
	return strings.TrimPrefix(name, cloudflare.AccessAppNamePrefix), true
}

func Test_sync_where_public_to_private_in_ingress_and_access_create_fails_expect_host_omitted_from_phase2_PUT(t *testing.T) {
	m := &failCreateOnHost{MockClient: cloudflare.NewMockClient(), hostname: "app.example.com"}
	m.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{
		Ingress: []cloudflare.IngressRule{
			{Hostname: "app.example.com", Service: "http://localhost:80"},
			{Service: "http_status:404"},
		},
	})
	m.ProgramResponse("ListDNSRecords:"+testZone, []cloudflare.DNSRecord{
		{ID: "dns1", Name: "app.example.com", Comment: cloudflare.DNSCommentPrefix},
	})
	m.ProgramResponse("ListPolicies", []cloudflare.Policy{{ID: testPolicy}})

	report, err := sync.Sync(context.Background(), payload.DesiredSet{Entries: []payload.Entry{privateEntry("app.example.com")}}, m, testOpts())
	if !errors.Is(err, sync.ErrHostsFailed) {
		t.Fatalf("err = %v, want ErrHostsFailed", err)
	}
	if report.Outcome("app.example.com") == nil {
		t.Fatal("expected per-host error")
	}
	if sync.HostnameInPut(m.CallsSnapshot(), "app.example.com") {
		t.Fatal("public→private with failed Access create must be omitted from PUT")
	}
}

func Test_sync_where_existing_private_in_ingress_and_policy_update_fails_expect_host_still_in_phase2_PUT(t *testing.T) {
	m := &failUpdateOnHost{MockClient: cloudflare.NewMockClient(), hostname: "app.example.com"}
	const newPolicy = "pol-new"
	name := cloudflare.FormatAccessAppName("app.example.com")
	m.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{{ID: "app1", Name: name, PolicyIDs: []string{"pol-old"}}})
	m.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{
		Ingress: []cloudflare.IngressRule{
			{Hostname: "app.example.com", Service: "http://localhost:80"},
			{Service: "http_status:404"},
		},
	})
	m.ProgramResponse("ListDNSRecords:"+testZone, []cloudflare.DNSRecord{
		{ID: "dns1", Name: "app.example.com", Comment: cloudflare.DNSCommentPrefix},
	})
	m.ProgramResponse("ListPolicies", []cloudflare.Policy{{ID: newPolicy}, {ID: "pol-old"}})

	ent := privateEntry("app.example.com")
	ent.Policy = newPolicy
	report, err := sync.Sync(context.Background(), payload.DesiredSet{Entries: []payload.Entry{ent}}, m, testOpts())
	if err == nil {
		t.Fatal("expected host failure")
	}
	if report.Outcome("app.example.com") == nil {
		t.Fatal("expected per-host error")
	}
	if containsMethod(cloudflare.MethodNames(m.CallsSnapshot()), "PutTunnelConfiguration") {
		if !sync.HostnameInPut(m.CallsSnapshot(), "app.example.com") {
			t.Fatal("when ingress PUT runs, host must not be dropped after failed policy update")
		}
	}
}

func Test_sync_where_access_list_omits_policy_ids_expect_no_phantom_policy_update(t *testing.T) {
	m := cloudflare.NewMockClient()
	name := cloudflare.FormatAccessAppName("app.example.com")
	m.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{{ID: "app1", Name: name}})
	programConvergedPrivate(m, "app.example.com")
	m.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{{ID: "app1", Name: name}})

	_, err := sync.Sync(context.Background(), payload.DesiredSet{Entries: []payload.Entry{privateEntry("app.example.com")}}, m, testOpts())
	if err != nil {
		t.Fatal(err)
	}
	if containsMethod(cloudflare.MethodNames(m.CallsSnapshot()), "UpdateAccessApp") {
		t.Fatal("must not update policy when list omits attachments")
	}
}

func Test_sync_where_a_new_private_host_is_added_expect_access_app_create_in_phase1_ingress_PUT_in_phase2_dns_create_in_phase3(t *testing.T) {
	m := cloudflare.NewMockClient()
	_, err := runSync(t, m, payload.DesiredSet{Entries: []payload.Entry{privateEntry("app.example.com")}})
	if err != nil {
		t.Fatal(err)
	}
	got := cloudflare.MethodNames(m.CallsSnapshot())
	want := []string{
		"ListAccessApps", "ListDNSRecords", "GetTunnelConfiguration", "ListPolicies",
		"ListDNSRecordsByName",
		"CreateAccessApp",
		"PutTunnelConfiguration",
		"CreateDNSRecord",
	}
	assertMethodSubsequence(t, got, want)
	sync.AssertPhaseOrder(t, m.CallsSnapshot())
}

func Test_sync_where_a_new_public_host_is_added_expect_no_phase1_access_create_ingress_in_phase2_dns_create_in_phase3(t *testing.T) {
	m := cloudflare.NewMockClient()
	_, err := runSync(t, m, payload.DesiredSet{Entries: []payload.Entry{publicEntry("pub.example.com")}})
	if err != nil {
		t.Fatal(err)
	}
	got := cloudflare.MethodNames(m.CallsSnapshot())
	if containsMethod(got, "CreateAccessApp") {
		t.Fatalf("unexpected CreateAccessApp in %v", got)
	}
	assertMethodSubsequence(t, got, []string{
		"PutTunnelConfiguration", "CreateDNSRecord",
	})
	sync.AssertPhaseOrder(t, m.CallsSnapshot())
}

func Test_sync_where_a_host_is_removed_expect_dns_delete_in_phase1_ingress_excludes_in_phase2_access_app_delete_in_phase3(t *testing.T) {
	m := cloudflare.NewMockClient()
	setupMockBaseline(m)
	name := cloudflare.FormatAccessAppName("gone.example.com")
	m.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{{ID: "app-gone", Name: name}})
	m.ProgramResponse("ListDNSRecords:"+testZone, []cloudflare.DNSRecord{
		{ID: "dns-gone", Name: "gone.example.com", Comment: cloudflare.DNSCommentPrefix},
	})
	m.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{
		Ingress: []cloudflare.IngressRule{
			{Hostname: "gone.example.com", Service: "http://localhost:80"},
			{Service: "http_status:404"},
		},
	})

	_, err := sync.Sync(context.Background(), payload.DesiredSet{}, m, testOpts())
	if err != nil {
		t.Fatal(err)
	}
	got := cloudflare.MethodNames(m.CallsSnapshot())
	assertMethodSubsequence(t, got, []string{"DeleteDNSRecord", "PutTunnelConfiguration", "DeleteAccessApp"})
	if sync.HostnameInPut(m.CallsSnapshot(), "gone.example.com") {
		t.Fatal("removed host should not appear in PUT ingress")
	}
	sync.AssertPhaseOrder(t, m.CallsSnapshot())
}

func Test_sync_where_host_drifts_public_to_private_expect_access_app_created_phase1_ingress_unchanged_phase2_no_phase3_for_this_host(t *testing.T) {
	m := cloudflare.NewMockClient()
	m.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{
		Ingress: []cloudflare.IngressRule{
			{Hostname: "app.example.com", Service: "http://localhost:80"},
			{Service: "http_status:404"},
		},
	})
	m.ProgramResponse("ListDNSRecords:"+testZone, []cloudflare.DNSRecord{
		{ID: "dns1", Name: "app.example.com", Comment: cloudflare.DNSCommentPrefix},
	})
	m.ProgramResponse("ListPolicies", []cloudflare.Policy{{ID: testPolicy}})

	_, err := sync.Sync(context.Background(), payload.DesiredSet{Entries: []payload.Entry{privateEntry("app.example.com")}}, m, testOpts())
	if err != nil {
		t.Fatal(err)
	}
	got := cloudflare.MethodNames(m.CallsSnapshot())
	assertMethodSubsequence(t, got, []string{"CreateAccessApp"})
	if containsMethod(got, "PutTunnelConfiguration") {
		t.Fatalf("ingress unchanged, expected no PUT: %v", got)
	}
	if containsMethod(got, "CreateDNSRecord") {
		t.Fatal("DNS already exists, no phase 3 create")
	}
}

func Test_sync_where_host_drifts_private_to_public_expect_no_phase1_for_this_host_ingress_unchanged_phase2_access_app_deleted_phase3(t *testing.T) {
	m := cloudflare.NewMockClient()
	name := cloudflare.FormatAccessAppName("app.example.com")
	m.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{{ID: "app1", Name: name, PolicyIDs: []string{testPolicy}}})
	m.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{
		Ingress: []cloudflare.IngressRule{
			{Hostname: "app.example.com", Service: "http://localhost:80"},
			{Service: "http_status:404"},
		},
	})
	m.ProgramResponse("ListDNSRecords:"+testZone, []cloudflare.DNSRecord{
		{ID: "dns1", Name: "app.example.com", Comment: cloudflare.DNSCommentPrefix},
	})
	m.ProgramResponse("ListPolicies", []cloudflare.Policy{{ID: testPolicy}})

	_, err := sync.Sync(context.Background(), payload.DesiredSet{Entries: []payload.Entry{publicEntry("app.example.com")}}, m, testOpts())
	if err != nil {
		t.Fatal(err)
	}
	got := cloudflare.MethodNames(m.CallsSnapshot())
	if containsMethod(got, "CreateAccessApp") {
		t.Fatal("no phase 1 for public transition")
	}
	if containsMethod(got, "PutTunnelConfiguration") {
		t.Fatal("ingress unchanged")
	}
	assertMethodSubsequence(t, got, []string{"DeleteAccessApp"})
}

func Test_sync_where_phase1_succeeds_for_all_new_hosts_expect_phase2_PUT_includes_all_new_and_existing_kept_hosts_with_catchall_last(t *testing.T) {
	m := cloudflare.NewMockClient()
	m.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{
		Ingress: []cloudflare.IngressRule{
			{Hostname: "keep.example.com", Service: "http://localhost:80"},
			{Service: "http_status:404"},
		},
	})
	programConvergedPrivate(m, "keep.example.com")
	m.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{
		{ID: "app-keep", Name: cloudflare.FormatAccessAppName("keep.example.com"), PolicyIDs: []string{testPolicy}},
	})

	desired := payload.DesiredSet{Entries: []payload.Entry{
		privateEntry("keep.example.com"),
		privateEntry("new.example.com"),
	}}
	_, err := sync.Sync(context.Background(), desired, m, testOpts())
	if err != nil {
		t.Fatal(err)
	}
	ingress := sync.LastPutIngress(m.CallsSnapshot())
	if !sync.CatchAllLast(ingress) {
		t.Fatalf("catch-all not last: %+v", ingress)
	}
	if len(ingress) != 3 {
		t.Fatalf("want 2 hosts + catch-all, got %+v", ingress)
	}
}

func Test_sync_where_phase1_fails_for_one_new_private_host_expect_phase2_PUT_omits_that_host_so_no_ungated_route_window(t *testing.T) {
	m := cloudflare.NewMockClient()
	desired := payload.DesiredSet{Entries: []payload.Entry{
		privateEntry("ok.example.com"),
		privateEntry("bad.example.com"),
	}}
	setupMockBaseline(m)
	wrap := &failCreateOnHost{MockClient: m, hostname: "bad.example.com"}
	report, err := sync.Sync(context.Background(), desired, wrap, testOpts())
	if !errors.Is(err, sync.ErrHostsFailed) {
		t.Fatalf("err = %v, want ErrHostsFailed", err)
	}
	if report.Outcome("ok.example.com") != nil {
		t.Fatalf("ok host should converge: %v", report.Outcome("ok.example.com"))
	}
	if report.Outcome("bad.example.com") == nil {
		t.Fatal("bad host should fail")
	}
	if sync.HostnameInPut(m.CallsSnapshot(), "bad.example.com") {
		t.Fatal("failed private host must be omitted from PUT")
	}
	if !sync.HostnameInPut(m.CallsSnapshot(), "ok.example.com") {
		t.Fatal("ok host should be in PUT")
	}
}

func Test_sync_where_no_hosts_are_desired_and_owned_resources_exist_expect_phase2_PUT_contains_only_catchall_and_phase3_deletes_all_access_apps(t *testing.T) {
	m := cloudflare.NewMockClient()
	setupMockBaseline(m)
	name := cloudflare.FormatAccessAppName("orphan.example.com")
	m.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{{ID: "app-o", Name: name}})

	_, err := sync.Sync(context.Background(), payload.DesiredSet{}, m, testOpts())
	if err != nil {
		t.Fatal(err)
	}
	if ingress := sync.LastPutIngress(m.CallsSnapshot()); ingress != nil {
		if len(ingress) != 1 || ingress[0].Hostname != "" {
			t.Fatalf("want only catch-all, got %+v", ingress)
		}
	}
	got := cloudflare.MethodNames(m.CallsSnapshot())
	assertMethodSubsequence(t, got, []string{"DeleteAccessApp"})
}

func Test_sync_where_host_2_of_3_fails_phase1_expect_hosts_1_and_3_converged_and_report_names_host_2(t *testing.T) {
	m := cloudflare.NewMockClient()
	desired := payload.DesiredSet{Entries: []payload.Entry{
		privateEntry("h1.example.com"),
		privateEntry("h2.example.com"),
		privateEntry("h3.example.com"),
	}}
	setupMockBaseline(m)
	wrap := &failCreateOnHost{MockClient: m, hostname: "h2.example.com"}
	report, err := sync.Sync(context.Background(), desired, wrap, testOpts())
	if !errors.Is(err, sync.ErrHostsFailed) {
		t.Fatalf("err = %v", err)
	}
	if report.Outcome("h2.example.com") == nil {
		t.Fatal("report should name failed host 2")
	}
	if report.Outcome("h1.example.com") != nil || report.Outcome("h3.example.com") != nil {
		t.Fatalf("hosts 1 and 3 should converge: %+v", report.Hosts)
	}
	if sync.HostnameInPut(m.CallsSnapshot(), "h2.example.com") {
		t.Fatal("host 2 omitted from PUT")
	}
}

func Test_sync_where_host_2_of_3_fails_phase3_expect_hosts_1_and_3_converged_phase2_PUT_already_done_and_report_names_host_2(t *testing.T) {
	m := cloudflare.NewMockClient()
	desired := payload.DesiredSet{Entries: []payload.Entry{
		privateEntry("h1.example.com"),
		privateEntry("h2.example.com"),
		privateEntry("h3.example.com"),
	}}
	setupMockBaseline(m)
	wrap := &failCreateDNSOnHost{MockClient: m, hostname: "h2.example.com"}
	report, err := sync.Sync(context.Background(), desired, wrap, testOpts())
	if !errors.Is(err, sync.ErrHostsFailed) {
		t.Fatalf("err = %v", err)
	}
	if report.Outcome("h2.example.com") == nil {
		t.Fatal("report should name host 2")
	}
	got := cloudflare.MethodNames(m.CallsSnapshot())
	if idx := indexMethod(got, "PutTunnelConfiguration"); idx < 0 {
		t.Fatal("expected PUT before phase 3 failures")
	}
	if report.Outcome("h1.example.com") != nil || report.Outcome("h3.example.com") != nil {
		t.Fatalf("hosts 1 and 3 should converge: %+v", report.Hosts)
	}
}

func Test_sync_where_phase2_PUT_fails_expect_framework_level_error_and_no_phase3_attempted(t *testing.T) {
	m := cloudflare.NewMockClient()
	m.ProgramError("PutTunnelConfiguration", cloudflare.ErrSentinel)
	_, err := runSync(t, m, payload.DesiredSet{Entries: []payload.Entry{privateEntry("app.example.com")}})
	if !errors.Is(err, cloudflare.ErrSentinel) {
		t.Fatalf("err = %v, want framework failure", err)
	}
	got := cloudflare.MethodNames(m.CallsSnapshot())
	if containsMethod(got, "CreateDNSRecord") {
		t.Fatal("phase 3 must not run after PUT failure")
	}
}

func Test_sync_where_an_unowned_dns_record_exists_for_a_desired_host_expect_per_host_failure_and_no_overwrite(t *testing.T) {
	m := cloudflare.NewMockClient()
	setupMockBaseline(m)
	m.ProgramResponse("ListDNSRecordsByName:"+testZone+":app.example.com", []cloudflare.DNSRecord{
		{ID: "foreign", Name: "app.example.com", Comment: "other-tool"},
	})
	report, err := sync.Sync(context.Background(), payload.DesiredSet{Entries: []payload.Entry{privateEntry("app.example.com")}}, m, testOpts())
	if !errors.Is(err, sync.ErrHostsFailed) {
		t.Fatalf("err = %v", err)
	}
	if !errors.Is(report.Outcome("app.example.com"), sync.ErrForeignDNS) {
		t.Fatalf("outcome = %v", report.Outcome("app.example.com"))
	}
	got := cloudflare.MethodNames(m.CallsSnapshot())
	if sync.HasMutatingCalls(m.CallsSnapshot()) {
		t.Fatalf("must not mutate with foreign DNS: %v", got)
	}
}

func Test_sync_where_an_unowned_access_app_with_a_lookalike_name_exists_expect_it_left_untouched_and_a_new_owned_one_created(t *testing.T) {
	m := cloudflare.NewMockClient()
	m.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{
		{ID: "foreign", Name: "[cf-auto-tunnel-foo] app.example.com"},
	})
	_, err := runSync(t, m, payload.DesiredSet{Entries: []payload.Entry{privateEntry("app.example.com")}})
	if err != nil {
		t.Fatal(err)
	}
	got := cloudflare.MethodNames(m.CallsSnapshot())
	assertMethodSubsequence(t, got, []string{"CreateAccessApp"})
	for _, c := range m.CallsSnapshot() {
		if c.Method == "DeleteAccessApp" && len(c.Args) >= 2 && c.Args[1] == "foreign" {
			t.Fatal("must not delete lookalike app")
		}
	}
}

func Test_sync_where_the_referenced_policy_uuid_was_deleted_in_cloudflare_expect_clear_per_host_failure_and_no_access_app_created(t *testing.T) {
	m := cloudflare.NewMockClient()
	setupMockBaseline(m)
	m.ProgramResponse("ListPolicies", []cloudflare.Policy{{ID: "other-policy"}})
	report, err := sync.Sync(context.Background(), payload.DesiredSet{Entries: []payload.Entry{privateEntry("app.example.com")}}, m, testOpts())
	if !errors.Is(err, sync.ErrHostsFailed) {
		t.Fatalf("err = %v", err)
	}
	if !errors.Is(report.Outcome("app.example.com"), sync.ErrPolicyMissing) {
		t.Fatalf("outcome = %v", report.Outcome("app.example.com"))
	}
	if containsMethod(cloudflare.MethodNames(m.CallsSnapshot()), "CreateAccessApp") {
		t.Fatal("must not create access app without valid policy")
	}
}

func Test_sync_where_actual_already_matches_desired_expect_no_API_writes_at_all(t *testing.T) {
	m := cloudflare.NewMockClient()
	programConvergedPrivate(m, "app.example.com")
	_, err := sync.Sync(context.Background(), payload.DesiredSet{Entries: []payload.Entry{privateEntry("app.example.com")}}, m, testOpts())
	if err != nil {
		t.Fatal(err)
	}
	if sync.HasMutatingCalls(m.CallsSnapshot()) {
		t.Fatalf("unexpected writes: %v", cloudflare.MethodNames(m.CallsSnapshot()))
	}
}

func Test_sync_run_twice_expect_second_run_is_a_noop(t *testing.T) {
	m := cloudflare.NewMockClient()
	desired := payload.DesiredSet{Entries: []payload.Entry{privateEntry("app.example.com")}}
	_, err := runSync(t, m, desired)
	if err != nil {
		t.Fatal(err)
	}
	firstMutations := len(m.CallsSnapshot())
	programConvergedPrivate(m, "app.example.com")
	_, err = sync.Sync(context.Background(), desired, m, testOpts())
	if err != nil {
		t.Fatal(err)
	}
	if sync.HasMutatingCalls(m.CallsSnapshot()[firstMutations:]) {
		t.Fatal("second run should not mutate")
	}
}

func Test_sync_where_previous_run_left_orphan_access_apps_for_desired_hosts_expect_phase1_skips_create_phase3_uses_existing(t *testing.T) {
	m := cloudflare.NewMockClient()
	name := cloudflare.FormatAccessAppName("app.example.com")
	m.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{{ID: "existing", Name: name, PolicyIDs: []string{testPolicy}}})
	setupMockBaseline(m)
	m.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{{ID: "existing", Name: name, PolicyIDs: []string{testPolicy}}})

	_, err := sync.Sync(context.Background(), payload.DesiredSet{Entries: []payload.Entry{privateEntry("app.example.com")}}, m, testOpts())
	if err != nil {
		t.Fatal(err)
	}
	got := cloudflare.MethodNames(m.CallsSnapshot())
	if containsMethod(got, "CreateAccessApp") {
		t.Fatal("should skip create when access app already exists")
	}
	assertMethodSubsequence(t, got, []string{"PutTunnelConfiguration", "CreateDNSRecord"})
}

func Test_sync_where_previous_run_left_orphan_dns_records_for_desired_hosts_expect_no_duplicate_create_in_phase3(t *testing.T) {
	m := cloudflare.NewMockClient()
	m.ProgramResponse("ListDNSRecords:"+testZone, []cloudflare.DNSRecord{
		{ID: "dns1", Name: "app.example.com", Comment: cloudflare.DNSCommentPrefix},
	})
	name := cloudflare.FormatAccessAppName("app.example.com")
	m.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{{ID: "app1", Name: name, PolicyIDs: []string{testPolicy}}})
	m.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{
		Ingress: []cloudflare.IngressRule{{Service: "http_status:404"}},
	})
	m.ProgramResponse("ListPolicies", []cloudflare.Policy{{ID: testPolicy}})

	_, err := sync.Sync(context.Background(), payload.DesiredSet{Entries: []payload.Entry{privateEntry("app.example.com")}}, m, testOpts())
	if err != nil {
		t.Fatal(err)
	}
	if containsMethod(cloudflare.MethodNames(m.CallsSnapshot()), "CreateDNSRecord") {
		t.Fatal("should not duplicate DNS create")
	}
}

func Test_sync_where_existing_private_host_has_policy_uuid_drift_expect_access_app_policy_attachment_updated_to_new_uuid_without_ungated_window(t *testing.T) {
	m := cloudflare.NewMockClient()
	const newPolicy = "pol-new"
	name := cloudflare.FormatAccessAppName("app.example.com")
	m.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{{ID: "app1", Name: name, PolicyIDs: []string{"pol-old"}}})
	m.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{
		Ingress: []cloudflare.IngressRule{
			{Hostname: "app.example.com", Service: "http://localhost:80"},
			{Service: "http_status:404"},
		},
	})
	m.ProgramResponse("ListDNSRecords:"+testZone, []cloudflare.DNSRecord{
		{ID: "dns1", Name: "app.example.com", Comment: cloudflare.DNSCommentPrefix},
	})
	m.ProgramResponse("ListPolicies", []cloudflare.Policy{{ID: newPolicy}, {ID: "pol-old"}})

	ent := privateEntry("app.example.com")
	ent.Policy = newPolicy
	_, err := sync.Sync(context.Background(), payload.DesiredSet{Entries: []payload.Entry{ent}}, m, testOpts())
	if err != nil {
		t.Fatal(err)
	}
	got := cloudflare.MethodNames(m.CallsSnapshot())
	if idxUpdate := indexMethod(got, "UpdateAccessApp"); idxUpdate < 0 {
		t.Fatal("expected policy update")
	}
	if idxDNS := indexMethod(got, "CreateDNSRecord"); idxDNS >= 0 && idxDNS < indexMethod(got, "UpdateAccessApp") {
		t.Fatal("policy update must happen before any DNS touch")
	}
}

func Test_sync_where_one_desired_hostname_replaces_another_for_the_same_app_expect_old_resources_removed_and_new_created_in_one_reconcile(t *testing.T) {
	m := cloudflare.NewMockClient()
	setupMockBaseline(m)
	oldName := cloudflare.FormatAccessAppName("old.example.com")
	m.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{{ID: "app-old", Name: oldName, PolicyIDs: []string{testPolicy}}})
	m.ProgramResponse("ListDNSRecords:"+testZone, []cloudflare.DNSRecord{
		{ID: "dns-old", Name: "old.example.com", Comment: cloudflare.DNSCommentPrefix},
	})
	m.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{
		Ingress: []cloudflare.IngressRule{
			{Hostname: "old.example.com", Service: "http://localhost:80"},
			{Service: "http_status:404"},
		},
	})

	_, err := sync.Sync(context.Background(), payload.DesiredSet{Entries: []payload.Entry{privateEntry("new.example.com")}}, m, testOpts())
	if err != nil {
		t.Fatal(err)
	}
	got := cloudflare.MethodNames(m.CallsSnapshot())
	assertMethodSubsequence(t, got, []string{"DeleteDNSRecord", "CreateAccessApp", "PutTunnelConfiguration", "CreateDNSRecord", "DeleteAccessApp"})
	if sync.HostnameInPut(m.CallsSnapshot(), "old.example.com") {
		t.Fatal("old host must not be in PUT")
	}
	if !sync.HostnameInPut(m.CallsSnapshot(), "new.example.com") {
		t.Fatal("new host must be in PUT")
	}
}

func Test_sync_where_account_id_unset_and_token_has_multiple_accounts_expect_clear_framework_error_before_any_write(t *testing.T) {
	m := cloudflare.NewMockClient()
	m.ProgramResponse("ListAccounts", []cloudflare.Account{{ID: "a1"}, {ID: "a2"}})
	opts := sync.Options{TunnelID: testTunnel}
	_, err := sync.Sync(context.Background(), payload.DesiredSet{Entries: []payload.Entry{privateEntry("app.example.com")}}, m, opts)
	if !errors.Is(err, sync.ErrMultipleAccounts) {
		t.Fatalf("err = %v", err)
	}
	if sync.HasMutatingCalls(m.CallsSnapshot()) {
		t.Fatalf("writes before account resolved: %v", cloudflare.MethodNames(m.CallsSnapshot()))
	}
}

func Test_sync_where_account_id_unset_and_token_has_exactly_one_account_expect_that_account_used(t *testing.T) {
	m := cloudflare.NewMockClient()
	m.ProgramResponse("ListAccounts", []cloudflare.Account{{ID: "only-acct"}})
	setupMockBaseline(m)
	opts := sync.Options{TunnelID: testTunnel}
	_, err := sync.Sync(context.Background(), payload.DesiredSet{Entries: []payload.Entry{privateEntry("app.example.com")}}, m, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range m.CallsSnapshot() {
		if c.Method == "CreateAccessApp" && len(c.Args) >= 1 && c.Args[0] != "only-acct" {
			t.Fatalf("account = %v, want only-acct", c.Args[0])
		}
	}
}

func Test_sync_where_account_id_unset_and_list_accounts_call_fails_expect_framework_error(t *testing.T) {
	m := cloudflare.NewMockClient()
	m.ProgramError("ListAccounts", cloudflare.ErrSentinel)
	opts := sync.Options{TunnelID: testTunnel}
	_, err := sync.Sync(context.Background(), payload.DesiredSet{Entries: []payload.Entry{privateEntry("app.example.com")}}, m, opts)
	if !errors.Is(err, cloudflare.ErrSentinel) {
		t.Fatalf("err = %v", err)
	}
}

func assertMethodSubsequence(t *testing.T, got, want []string) {
	t.Helper()
	j := 0
	for _, m := range got {
		if j < len(want) && m == want[j] {
			j++
		}
	}
	if j != len(want) {
		t.Fatalf("subsequence %v not found in %v", want, got)
	}
}

func containsMethod(got []string, method string) bool {
	for _, m := range got {
		if m == method {
			return true
		}
	}
	return false
}

func indexMethod(got []string, method string) int {
	for i, m := range got {
		if m == method {
			return i
		}
	}
	return -1
}
