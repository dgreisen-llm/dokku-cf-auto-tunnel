package cloudflare_test

import (
	"context"
	"errors"
	"testing"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/cloudflare"
)

func Test_harness_where_a_trivial_truth_is_asserted_expect_pass(t *testing.T) {
	if 1+1 != 2 {
		t.Fatal("expected trivial truth")
	}
}

func Test_mock_client_where_calls_are_made_expect_them_recorded_in_order(t *testing.T) {
	ctx := context.Background()
	mock := cloudflare.NewMockClient()
	var c cloudflare.Client = mock

	if _, err := c.ListZones(ctx); err != nil {
		t.Fatalf("ListZones: %v", err)
	}
	if err := c.PutTunnelConfiguration(ctx, "acct", "tun", nil); err != nil {
		t.Fatalf("PutTunnelConfiguration: %v", err)
	}
	if _, err := c.ListAccounts(ctx); err != nil {
		t.Fatalf("ListAccounts: %v", err)
	}

	got := cloudflare.MethodNames(mock.CallsSnapshot())
	want := []string{"ListZones", "PutTunnelConfiguration", "ListAccounts"}
	if len(got) != len(want) {
		t.Fatalf("call count = %d, want %d: got %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("call[%d] = %q, want %q (full sequence %v)", i, got[i], want[i], got)
		}
	}
}

func Test_mock_client_where_an_error_is_programmed_expect_it_returned(t *testing.T) {
	ctx := context.Background()
	mock := cloudflare.NewMockClient()
	mock.ProgramError("CreateAccessApp", cloudflare.ErrSentinel)
	var c cloudflare.Client = mock

	_, err := c.CreateAccessApp(ctx, "acct", cloudflare.CreateAccessAppRequest{Name: "x"})
	if !errors.Is(err, cloudflare.ErrSentinel) {
		t.Fatalf("CreateAccessApp err = %v, want ErrSentinel", err)
	}
	if len(mock.CallsSnapshot()) != 1 {
		t.Fatalf("expected one recorded call, got %d", len(mock.CallsSnapshot()))
	}
}
