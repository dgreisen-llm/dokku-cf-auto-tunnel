package cloudflare

import (
	"encoding/json"
	"testing"
)

func Test_list_access_apps_where_policies_present_expect_policy_ids_decoded(t *testing.T) {
	raw := json.RawMessage(`{
		"id": "app-1",
		"name": "[cf-auto-tunnel] app.example.com",
		"policies": [{"id": "uuid-policy-1"}, {"id": "uuid-policy-2"}]
	}`)
	app, err := decodeAccessAppListItem(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(app.PolicyIDs) != 2 || app.PolicyIDs[0] != "uuid-policy-1" {
		t.Fatalf("PolicyIDs = %v", app.PolicyIDs)
	}
}

func Test_decode_access_app_where_policies_are_uuid_strings_expect_policy_ids_decoded(t *testing.T) {
	raw := json.RawMessage(`{"id":"a","name":"n","policies":["550e8400-e29b-41d4-a716-446655440000"]}`)
	app, err := decodeAccessAppListItem(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(app.PolicyIDs) != 1 {
		t.Fatalf("PolicyIDs = %v", app.PolicyIDs)
	}
}
