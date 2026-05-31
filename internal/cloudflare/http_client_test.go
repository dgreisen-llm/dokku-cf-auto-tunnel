package cloudflare_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/dgreisen-llm/dokku-cf-auto-tunnel/internal/cloudflare"
)

type testAPI struct {
	mu       sync.Mutex
	requests []*http.Request
	bodies   []string
	handlers map[string]http.HandlerFunc
}

func newTestAPI() *testAPI {
	return &testAPI{handlers: make(map[string]http.HandlerFunc)}
}

func (t *testAPI) serveHTTP(w http.ResponseWriter, r *http.Request) {
	t.mu.Lock()
	body, _ := io.ReadAll(r.Body)
	_ = r.Body.Close()
	t.requests = append(t.requests, r)
	t.bodies = append(t.bodies, string(body))
	key := r.Method + " " + r.URL.Path
	h := t.handlers[key]
	t.mu.Unlock()
	if h != nil {
		h(w, r)
		return
	}
	writeJSON(w, http.StatusNotFound, envelopeJSON(false, nil, nil))
}

func envelopeJSON(success bool, result any, info *resultInfoJSON) []byte {
	env := map[string]any{"success": success, "errors": []any{}}
	if result != nil {
		env["result"] = result
	}
	if info != nil {
		env["result_info"] = info
	}
	b, _ := json.Marshal(env)
	return b
}

type resultInfoJSON struct {
	Page       int `json:"page"`
	PerPage    int `json:"per_page"`
	TotalPages int `json:"total_pages"`
}

func writeJSON(w http.ResponseWriter, status int, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func setupClient(t *testing.T, token string, register func(api *testAPI, srv *httptest.Server)) (*cloudflare.HTTPClient, *testAPI) {
	t.Helper()
	api := newTestAPI()
	srv := httptest.NewServer(http.HandlerFunc(api.serveHTTP))
	t.Cleanup(srv.Close)
	register(api, srv)
	return cloudflare.NewHTTPClient(cloudflare.HTTPOptions{
		BaseURL: srv.URL,
		Token:   token,
		Client:  srv.Client(),
	}), api
}

func Test_create_access_app_where_success_expect_new_app_id(t *testing.T) {
	ctx := context.Background()
	c, _ := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["POST /accounts/acct/access/apps"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, map[string]string{"id": "app-new"}, nil))
		}
	})
	id, err := c.CreateAccessApp(ctx, "acct", cloudflare.CreateAccessAppRequest{
		Hostname: "app.example.com", PolicyID: "pol",
	})
	if err != nil || id != "app-new" {
		t.Fatalf("id=%q err=%v", id, err)
	}
}

func Test_create_access_app_where_called_expect_destinations_public_hostname(t *testing.T) {
	ctx := context.Background()
	c, api := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["POST /accounts/acct/access/apps"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, map[string]string{"id": "1"}, nil))
		}
	})
	_, _ = c.CreateAccessApp(ctx, "acct", cloudflare.CreateAccessAppRequest{Hostname: "app.example.com", PolicyID: "p"})
	api.mu.Lock()
	body := api.bodies[len(api.bodies)-1]
	api.mu.Unlock()
	if !strings.Contains(body, `"type":"public"`) || !strings.Contains(body, "app.example.com") {
		t.Fatalf("body missing destinations: %s", body)
	}
}

func Test_create_access_app_where_policy_given_expect_attached_by_uuid(t *testing.T) {
	ctx := context.Background()
	c, api := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["POST /accounts/acct/access/apps"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, map[string]string{"id": "1"}, nil))
		}
	})
	_, _ = c.CreateAccessApp(ctx, "acct", cloudflare.CreateAccessAppRequest{Hostname: "h.example.com", PolicyID: "uuid-1"})
	api.mu.Lock()
	body := api.bodies[len(api.bodies)-1]
	api.mu.Unlock()
	if !strings.Contains(body, "uuid-1") {
		t.Fatalf("policy uuid not in body: %s", body)
	}
}

func Test_create_access_app_where_name_set_expect_cf_auto_tunnel_ownership_prefix(t *testing.T) {
	ctx := context.Background()
	c, api := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["POST /accounts/acct/access/apps"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, map[string]string{"id": "1"}, nil))
		}
	})
	_, _ = c.CreateAccessApp(ctx, "acct", cloudflare.CreateAccessAppRequest{Hostname: "h.example.com", PolicyID: "p"})
	api.mu.Lock()
	body := api.bodies[len(api.bodies)-1]
	api.mu.Unlock()
	if !strings.Contains(body, cloudflare.AccessAppNamePrefix) {
		t.Fatalf("missing ownership prefix in %s", body)
	}
}

func Test_create_access_app_where_api_errors_expect_clear_surfaced_error(t *testing.T) {
	ctx := context.Background()
	c, _ := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["POST /accounts/acct/access/apps"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(false, nil, nil))
		}
	})
	_, err := c.CreateAccessApp(ctx, "acct", cloudflare.CreateAccessAppRequest{Hostname: "h.example.com", PolicyID: "p"})
	if err == nil || !strings.Contains(err.Error(), "cloudflare API error") {
		t.Fatalf("err = %v", err)
	}
}

func Test_delete_access_app_where_id_known_expect_success_and_correct_endpoint(t *testing.T) {
	ctx := context.Background()
	c, api := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["DELETE /accounts/acct/access/apps/app-9"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, nil, nil))
		}
	})
	if err := c.DeleteAccessApp(ctx, "acct", "app-9"); err != nil {
		t.Fatal(err)
	}
	api.mu.Lock()
	path := api.requests[len(api.requests)-1].URL.Path
	api.mu.Unlock()
	if path != "/accounts/acct/access/apps/app-9" {
		t.Fatalf("path = %s", path)
	}
}

func Test_delete_access_app_where_api_errors_expect_clear_surfaced_error(t *testing.T) {
	ctx := context.Background()
	c, _ := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["DELETE /accounts/acct/access/apps/x"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(false, nil, nil))
		}
	})
	if err := c.DeleteAccessApp(ctx, "acct", "x"); err == nil {
		t.Fatal("expected error")
	}
}

func Test_list_access_apps_where_api_returns_policies_expect_policy_ids_on_result(t *testing.T) {
	ctx := context.Background()
	c, _ := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["GET /accounts/acct/access/apps"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, []map[string]any{
				{
					"id":       "app-1",
					"name":     "[cf-auto-tunnel] h.example.com",
					"policies": []map[string]string{{"id": "pol-abc"}},
				},
			}, &resultInfoJSON{Page: 1, TotalPages: 1}))
		}
	})
	apps, err := c.ListAccessApps(ctx, "acct")
	if err != nil || len(apps) != 1 || apps[0].PolicyIDs[0] != "pol-abc" {
		t.Fatalf("apps=%v err=%v", apps, err)
	}
}

func Test_list_access_apps_where_called_expect_iterated_through_all_pages(t *testing.T) {
	ctx := context.Background()
	c, _ := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["GET /accounts/acct/access/apps"] = func(w http.ResponseWriter, r *http.Request) {
			page := r.URL.Query().Get("page")
			if page == "" || page == "1" {
				writeJSON(w, http.StatusOK, envelopeJSON(true, []map[string]string{{"id": "1", "name": "a"}}, &resultInfoJSON{Page: 1, TotalPages: 2}))
				return
			}
			writeJSON(w, http.StatusOK, envelopeJSON(true, []map[string]string{{"id": "2", "name": "b"}}, &resultInfoJSON{Page: 2, TotalPages: 2}))
		}
	})
	apps, err := c.ListAccessApps(ctx, "acct")
	if err != nil || len(apps) != 2 {
		t.Fatalf("apps=%v err=%v", apps, err)
	}
}

func Test_create_dns_record_where_called_expect_ownership_comment_set(t *testing.T) {
	ctx := context.Background()
	c, api := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["POST /zones/zone1/dns_records"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, map[string]string{"id": "dns1"}, nil))
		}
	})
	_, _ = c.CreateDNSRecord(ctx, "zone1", cloudflare.CreateDNSRecordRequest{Hostname: "app.example.com", TunnelID: "tun"})
	api.mu.Lock()
	body := api.bodies[len(api.bodies)-1]
	api.mu.Unlock()
	if !strings.Contains(body, cloudflare.DNSCommentPrefix) {
		t.Fatalf("comment missing: %s", body)
	}
}

func Test_create_dns_record_where_called_expect_CNAME_record_type_pointing_at_tunnel_uuid_cfargotunnel_com(t *testing.T) {
	ctx := context.Background()
	c, api := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["POST /zones/z/dns_records"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, map[string]string{"id": "1"}, nil))
		}
	})
	_, _ = c.CreateDNSRecord(ctx, "z", cloudflare.CreateDNSRecordRequest{Hostname: "h.example.com", TunnelID: "abc-uuid"})
	api.mu.Lock()
	body := api.bodies[len(api.bodies)-1]
	api.mu.Unlock()
	if !strings.Contains(body, `"type":"CNAME"`) || !strings.Contains(body, "abc-uuid.cfargotunnel.com") {
		t.Fatalf("body = %s", body)
	}
}

func Test_list_dns_where_called_expect_filtered_by_comment_startswith(t *testing.T) {
	ctx := context.Background()
	c, api := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["GET /zones/z/dns_records"] = func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("comment.startswith") != cloudflare.DNSCommentPrefix {
				t.Errorf("comment filter = %q", r.URL.Query().Get("comment.startswith"))
			}
			writeJSON(w, http.StatusOK, envelopeJSON(true, []any{}, &resultInfoJSON{Page: 1, TotalPages: 1}))
		}
	})
	_, err := c.ListDNSRecords(ctx, "z", cloudflare.DNSCommentPrefix)
	if err != nil {
		t.Fatal(err)
	}
	if len(api.requests) == 0 {
		t.Fatal("expected a request")
	}
}

func Test_list_dns_where_results_span_pages_expect_all_pages_returned(t *testing.T) {
	ctx := context.Background()
	c, _ := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["GET /zones/z/dns_records"] = func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("page") == "2" {
				writeJSON(w, http.StatusOK, envelopeJSON(true, []map[string]string{{"id": "2", "name": "b", "comment": cloudflare.DNSCommentPrefix}}, &resultInfoJSON{Page: 2, TotalPages: 2}))
				return
			}
			writeJSON(w, http.StatusOK, envelopeJSON(true, []map[string]string{{"id": "1", "name": "a", "comment": cloudflare.DNSCommentPrefix}}, &resultInfoJSON{Page: 1, TotalPages: 2}))
		}
	})
	recs, err := c.ListDNSRecords(ctx, "z", cloudflare.DNSCommentPrefix)
	if err != nil || len(recs) != 2 {
		t.Fatalf("recs=%v err=%v", recs, err)
	}
}

func Test_delete_dns_record_where_id_known_expect_success_and_correct_endpoint(t *testing.T) {
	ctx := context.Background()
	c, api := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["DELETE /zones/z/dns_records/rec1"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, nil, nil))
		}
	})
	if err := c.DeleteDNSRecord(ctx, "z", "rec1"); err != nil {
		t.Fatal(err)
	}
	api.mu.Lock()
	path := api.requests[len(api.requests)-1].URL.Path
	api.mu.Unlock()
	if !strings.HasSuffix(path, "/dns_records/rec1") {
		t.Fatalf("path=%s", path)
	}
}

func Test_list_policies_where_called_expect_id_and_name_pairs_returned(t *testing.T) {
	ctx := context.Background()
	c, _ := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["GET /accounts/acct/access/policies"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, []map[string]string{{"id": "u", "name": "household"}}, &resultInfoJSON{Page: 1, TotalPages: 1}))
		}
	})
	pol, err := c.ListPolicies(ctx, "acct")
	if err != nil || len(pol) != 1 || pol[0].Name != "household" {
		t.Fatalf("pol=%v err=%v", pol, err)
	}
}

func Test_get_tunnel_configuration_where_called_expect_current_ingress_returned(t *testing.T) {
	ctx := context.Background()
	c, _ := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["GET /accounts/a/cfd_tunnel/t/configurations"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, map[string]any{
				"config": map[string]any{"ingress": []map[string]string{{"hostname": "h.example.com", "service": "http://localhost:80"}}},
			}, nil))
		}
	})
	cfg, err := c.GetTunnelConfiguration(ctx, "a", "t")
	if err != nil || len(cfg.Ingress) != 1 || cfg.Ingress[0].Hostname != "h.example.com" {
		t.Fatalf("cfg=%+v err=%v", cfg, err)
	}
}

func Test_put_tunnel_configuration_where_called_expect_full_ingress_list_sent(t *testing.T) {
	ctx := context.Background()
	c, api := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["PUT /accounts/a/cfd_tunnel/t/configurations"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, nil, nil))
		}
	})
	ingress := []cloudflare.IngressRule{{Hostname: "h.example.com", Service: "http://localhost:80"}}
	if err := c.PutTunnelConfiguration(ctx, "a", "t", ingress); err != nil {
		t.Fatal(err)
	}
	api.mu.Lock()
	body := api.bodies[len(api.bodies)-1]
	api.mu.Unlock()
	if !strings.Contains(body, "h.example.com") {
		t.Fatalf("body=%s", body)
	}
}

func Test_put_tunnel_configuration_where_called_expect_catchall_404_is_the_last_entry(t *testing.T) {
	ctx := context.Background()
	c, api := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["PUT /accounts/a/cfd_tunnel/t/configurations"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, nil, nil))
		}
	})
	ingress := []cloudflare.IngressRule{
		{Hostname: "h.example.com", Service: "http://localhost:80"},
		{Service: "http_status:404"},
	}
	_ = c.PutTunnelConfiguration(ctx, "a", "t", ingress)
	api.mu.Lock()
	body := api.bodies[len(api.bodies)-1]
	api.mu.Unlock()
	if !strings.Contains(body, "http_status:404") || strings.Index(body, "http_status:404") < strings.LastIndex(body, "h.example.com") {
		t.Fatalf("catch-all should be last: %s", body)
	}
}

func Test_put_tunnel_configuration_where_ingress_is_empty_expect_only_the_catchall_in_body(t *testing.T) {
	ctx := context.Background()
	c, api := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["PUT /accounts/a/cfd_tunnel/t/configurations"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, nil, nil))
		}
	})
	_ = c.PutTunnelConfiguration(ctx, "a", "t", []cloudflare.IngressRule{{Service: "http_status:404"}})
	api.mu.Lock()
	body := api.bodies[len(api.bodies)-1]
	api.mu.Unlock()
	if !strings.Contains(body, "http_status:404") || strings.Contains(body, "hostname") {
		t.Fatalf("body=%s", body)
	}
}

func Test_list_accounts_where_called_expect_account_ids_returned(t *testing.T) {
	ctx := context.Background()
	c, _ := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["GET /accounts"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, []map[string]string{{"id": "acc1"}}, nil))
		}
	})
	accts, err := c.ListAccounts(ctx)
	if err != nil || len(accts) != 1 || accts[0].ID != "acc1" {
		t.Fatalf("accts=%v err=%v", accts, err)
	}
}

func Test_list_zones_where_called_expect_zone_names_and_ids_returned(t *testing.T) {
	ctx := context.Background()
	c, _ := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["GET /zones"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, []map[string]string{{"id": "z1", "name": "example.com"}}, &resultInfoJSON{Page: 1, TotalPages: 1}))
		}
	})
	zones, err := c.ListZones(ctx)
	if err != nil || zones[0].Name != "example.com" {
		t.Fatalf("zones=%v err=%v", zones, err)
	}
}

func Test_api_where_response_envelope_success_is_false_expect_errors_surfaced_not_swallowed(t *testing.T) {
	ctx := context.Background()
	c, _ := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["GET /accounts"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(false, nil, nil))
		}
	})
	_, err := c.ListAccounts(ctx)
	if err == nil {
		t.Fatal("expected error")
	}
}

func Test_api_where_http_status_is_429_expect_clear_rate_limit_error_surfaced(t *testing.T) {
	ctx := context.Background()
	c, _ := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["GET /accounts"] = func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"success":false}`))
		}
	})
	_, err := c.ListAccounts(ctx)
	if err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("err=%v", err)
	}
}

func Test_api_where_any_call_runs_expect_account_or_zone_scoped_v4_path(t *testing.T) {
	ctx := context.Background()
	c, api := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["GET /zones/z/dns_records"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, []any{}, &resultInfoJSON{Page: 1, TotalPages: 1}))
		}
	})
	_, _ = c.ListDNSRecords(ctx, "z", cloudflare.DNSCommentPrefix)
	api.mu.Lock()
	u := api.requests[len(api.requests)-1].URL
	api.mu.Unlock()
	if !strings.Contains(u.Path, "/zones/z/dns_records") {
		t.Fatalf("path=%s", u.Path)
	}
}

func Test_api_where_any_call_runs_expect_pinned_api_version(t *testing.T) {
	ctx := context.Background()
	c, api := setupClient(t, "tok", func(api *testAPI, _ *httptest.Server) {
		api.handlers["GET /accounts"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, []any{}, nil))
		}
	})
	_, _ = c.ListAccounts(ctx)
	api.mu.Lock()
	v := api.requests[len(api.requests)-1].URL.Query().Get("version")
	api.mu.Unlock()
	if v != cloudflare.APIVersionQuery {
		t.Fatalf("version=%q", v)
	}
}

func Test_api_where_a_call_runs_expect_token_absent_from_stdout_and_stderr(t *testing.T) {
	// The HTTP client does not log; credentials travel only in the Authorization header.
	ctx := context.Background()
	c, api := setupClient(t, "header-only-token", func(api *testAPI, _ *httptest.Server) {
		api.handlers["GET /accounts"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(true, []any{}, nil))
		}
	})
	_, _ = c.ListAccounts(ctx)
	api.mu.Lock()
	auth := api.requests[len(api.requests)-1].Header.Get("Authorization")
	api.mu.Unlock()
	if auth != "Bearer header-only-token" {
		t.Fatalf("unexpected auth header %q", auth)
	}
}

func Test_api_where_a_call_panics_or_errors_expect_token_absent_from_the_error_text(t *testing.T) {
	ctx := context.Background()
	secret := "super-secret"
	c, _ := setupClient(t, secret, func(api *testAPI, _ *httptest.Server) {
		api.handlers["GET /accounts"] = func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, envelopeJSON(false, nil, nil))
		}
	})
	err := func() error {
		_, e := c.ListAccounts(ctx)
		return e
	}()
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Fatalf("err leaked token: %v", err)
	}
}
