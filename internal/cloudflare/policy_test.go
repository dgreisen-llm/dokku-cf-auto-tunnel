package cloudflare_test

import (
	"context"
	"errors"
	"testing"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/cloudflare"
)

func Test_resolve_policy_where_one_match_expect_its_uuid(t *testing.T) {
	mock := cloudflare.NewMockClient()
	mock.ProgramResponse("ListPolicies", []cloudflare.Policy{{ID: "u1", Name: "household"}})
	id, err := cloudflare.ResolvePolicy(context.Background(), mock, "acct", "household")
	if err != nil || id != "u1" {
		t.Fatalf("id=%q err=%v", id, err)
	}
}

func Test_resolve_policy_where_input_is_a_uuid_expect_unchanged(t *testing.T) {
	mock := cloudflare.NewMockClient()
	in := "550e8400-e29b-41d4-a716-446655440000"
	id, err := cloudflare.ResolvePolicy(context.Background(), mock, "acct", in)
	if err != nil || id != in {
		t.Fatalf("id=%q err=%v", id, err)
	}
	if len(mock.CallsSnapshot()) != 0 {
		t.Fatal("should not list policies for UUID input")
	}
}

func Test_resolve_policy_where_no_match_expect_not_found_error(t *testing.T) {
	mock := cloudflare.NewMockClient()
	mock.ProgramResponse("ListPolicies", []cloudflare.Policy{})
	_, err := cloudflare.ResolvePolicy(context.Background(), mock, "acct", "missing")
	if !errors.Is(err, cloudflare.ErrPolicyNotFound) {
		t.Fatalf("err=%v", err)
	}
}

func Test_resolve_policy_where_multiple_matches_expect_loud_ambiguity_error(t *testing.T) {
	mock := cloudflare.NewMockClient()
	mock.ProgramResponse("ListPolicies", []cloudflare.Policy{
		{ID: "1", Name: "dup"},
		{ID: "2", Name: "dup"},
	})
	_, err := cloudflare.ResolvePolicy(context.Background(), mock, "acct", "dup")
	if !errors.Is(err, cloudflare.ErrPolicyAmbiguous) {
		t.Fatalf("err=%v", err)
	}
}

func Test_resolve_policy_where_api_fails_expect_clear_error(t *testing.T) {
	mock := cloudflare.NewMockClient()
	mock.ProgramError("ListPolicies", cloudflare.ErrSentinel)
	_, err := cloudflare.ResolvePolicy(context.Background(), mock, "acct", "household")
	if !errors.Is(err, cloudflare.ErrSentinel) {
		t.Fatalf("err=%v", err)
	}
}
