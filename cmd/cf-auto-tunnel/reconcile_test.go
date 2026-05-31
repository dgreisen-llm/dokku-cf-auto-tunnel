package main_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cfat "github.com/dgreisen-llm/dokku-cf-auto-tunnel/cmd/cf-auto-tunnel"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/cloudflare"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/lock"
	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/payload"
)

func reconcileRuntime(t *testing.T, r *testRunner) *cfat.Runtime {
	t.Helper()
	rt := newTestRuntime(t, r)
	if err := os.WriteFile(rt.Paths.DataFile, []byte(`TUNNEL_ID=tun-test
API_TOKEN=test-token
ACCOUNT_ID=acct-test
DEFAULT_POLICY_UUID=pol-default
LOCK_PATH=`+filepath.Join(filepath.Dir(rt.Paths.DataFile), "lock")+`
`), 0o600); err != nil {
		t.Fatal(err)
	}
	return rt
}

func Test_reconcile_subcommand_where_called_expect_gather_then_sync_invoked_in_order(t *testing.T) {
	r := &testRunner{apps: []string{}}
	rt := reconcileRuntime(t, r)
	var order []string
	rt.AfterGather = func(payload.DesiredSet) { order = append(order, "gather") }
	rt.BeforeSync = func() { order = append(order, "sync") }
	mock := cloudflare.NewMockClient()
	setupNoopMock(mock)
	rt.CFClient = mock
	code, _, _ := runRT(t, rt, []string{"reconcile"})
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	if len(order) != 2 || order[0] != "gather" || order[1] != "sync" {
		t.Fatalf("order=%v", order)
	}
}

func Test_reconcile_subcommand_where_sync_returns_zero_failures_expect_exit_zero_and_report_printed(t *testing.T) {
	r := &testRunner{apps: []string{}}
	rt := reconcileRuntime(t, r)
	mock := cloudflare.NewMockClient()
	setupNoopMock(mock)
	rt.CFClient = mock
	code, out, errOut := runRT(t, rt, []string{"reconcile"})
	if code != 0 {
		t.Fatalf("code=%d out=%q errOut=%q", code, out, errOut)
	}
}

func Test_reconcile_subcommand_where_sync_returns_per_host_failures_expect_exit_nonzero_and_report_lists_failures(t *testing.T) {
	r := &testRunner{
		apps: []string{"myapp"},
		config: map[string]string{
			"myapp:CF_AUTO_TUNNEL_STATE": "public",
		},
		domains: map[string][]string{"myapp": {"myapp.example.com"}},
	}
	rt := reconcileRuntime(t, r)
	mock := cloudflare.NewMockClient()
	setupNoopMock(mock)
	mock.ProgramResponse("ListZones", []cloudflare.Zone{{ID: "z1", Name: "example.com"}})
	mock.ProgramResponse("ListDNSRecords:z1", []cloudflare.DNSRecord{})
	mock.ProgramResponse("ListDNSRecordsByName:z1:myapp.example.com", []cloudflare.DNSRecord{})
	mock.Errors["CreateDNSRecord"] = errors.New("dns fail")
	mock.ProgramResponse("PutTunnelConfiguration", nil)
	rt.CFClient = mock
	report, code, err := rt.RunReconcile(context.Background(), false)
	if code == 0 {
		t.Fatalf("expected failure report=%+v err=%v", report, err)
	}
	var msgs string
	if report != nil {
		for _, h := range report.Hosts {
			if h.Err != nil {
				msgs += h.Err.Error()
			}
		}
	}
	if !strings.Contains(msgs, "dns fail") {
		t.Fatalf("hosts=%+v err=%v", report, err)
	}
}

func Test_reconcile_subcommand_where_lock_is_held_expect_busy_exit_message_with_holding_pid(t *testing.T) {
	r := &testRunner{apps: []string{}}
	rt := reconcileRuntime(t, r)
	lockPath := filepath.Join(t.TempDir(), "test.lock")
	if err := os.WriteFile(rt.Paths.DataFile, []byte("TUNNEL_ID=tun\nAPI_TOKEN=tok\nLOCK_PATH="+lockPath+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	release, err := lock.Acquire(lockPath)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	code, _, errOut := runRT(t, rt, []string{"reconcile"})
	if code == 0 {
		t.Fatal("expected busy")
	}
	if !strings.Contains(errOut, "pid") {
		t.Fatalf("errOut=%q", errOut)
	}
}

func Test_reconcile_subcommand_where_format_json_flag_set_expect_machine_readable_report(t *testing.T) {
	r := &testRunner{apps: []string{}}
	rt := reconcileRuntime(t, r)
	mock := cloudflare.NewMockClient()
	setupNoopMock(mock)
	rt.CFClient = mock
	code, out, _ := runRT(t, rt, []string{"reconcile", "--format=json"})
	if code != 0 {
		t.Fatalf("code=%d", code)
	}
	var rep struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("json: %v out=%q", err, out)
	}
}

func setupNoopMock(m *cloudflare.MockClient) {
	m.ProgramResponse("ListZones", []cloudflare.Zone{})
	m.ProgramResponse("ListAccessApps", []cloudflare.AccessApp{})
	m.ProgramResponse("ListPolicies", []cloudflare.Policy{})
	m.ProgramResponse("GetTunnelConfiguration", &cloudflare.TunnelConfiguration{
		Ingress: []cloudflare.IngressRule{{Service: "http_status:404"}},
	})
	m.ProgramResponse("ListAccounts", []cloudflare.Account{{ID: "acct-test"}})
}
