package cloudflare

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// HTTPOptions configures the real API client.
type HTTPOptions struct {
	Token   string
	BaseURL string // for tests; empty uses ClientV4Base
	Client  *http.Client
}

// HTTPClient calls the Cloudflare API v4.
type HTTPClient struct {
	token   string
	baseURL string
	http    *http.Client
}

// NewHTTPClient returns a production API client.
func NewHTTPClient(opts HTTPOptions) *HTTPClient {
	base := opts.BaseURL
	if base == "" {
		base = ClientV4Base
	}
	hc := opts.Client
	if hc == nil {
		hc = &http.Client{Timeout: 60 * time.Second}
	}
	return &HTTPClient{token: opts.Token, baseURL: strings.TrimRight(base, "/"), http: hc}
}

var _ Client = (*HTTPClient)(nil)

func (c *HTTPClient) do(ctx context.Context, method, path string, query url.Values, body any) (*http.Response, error) {
	u, err := url.Parse(c.baseURL + path)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("version", APIVersionQuery)
	for k, vs := range query {
		for _, v := range vs {
			q.Add(k, v)
		}
	}
	u.RawQuery = q.Encode()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), rdr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	return c.http.Do(req)
}

func (c *HTTPClient) UpdateAccessApp(ctx context.Context, accountID, appID string, req UpdateAccessAppRequest) error {
	body := map[string]any{
		"policies": []map[string]string{{"id": req.PolicyID}},
	}
	resp, err := c.do(ctx, http.MethodPut, "/accounts/"+accountID+"/access/apps/"+appID, nil, body)
	if err != nil {
		return err
	}
	return decodeEnvelope(resp, nil)
}

func (c *HTTPClient) CreateAccessApp(ctx context.Context, accountID string, req CreateAccessAppRequest) (string, error) {
	body := map[string]any{
		"name": FormatAccessAppName(req.Hostname),
		"type": "self_hosted",
		"destinations": []map[string]string{
			{"type": "public", "uri": req.Hostname},
		},
		"policies": []map[string]string{{"id": req.PolicyID}},
	}
	resp, err := c.do(ctx, http.MethodPost, "/accounts/"+accountID+"/access/apps", nil, body)
	if err != nil {
		return "", err
	}
	var result struct {
		ID string `json:"id"`
	}
	if err := decodeEnvelope(resp, &result); err != nil {
		return "", err
	}
	return result.ID, nil
}

func (c *HTTPClient) DeleteAccessApp(ctx context.Context, accountID, appID string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/accounts/"+accountID+"/access/apps/"+appID, nil, nil)
	if err != nil {
		return err
	}
	return decodeEnvelope(resp, nil)
}

func (c *HTTPClient) ListAccessApps(ctx context.Context, accountID string) ([]AccessApp, error) {
	return paginate(ctx, func(page int) ([]AccessApp, bool, error) {
		q := url.Values{}
		q.Set("page", fmt.Sprintf("%d", page))
		q.Set("per_page", "50")
		resp, err := c.do(ctx, http.MethodGet, "/accounts/"+accountID+"/access/apps", q, nil)
		if err != nil {
			return nil, false, err
		}
		items, info, err := decodeEnvelopeList(resp)
		if err != nil {
			return nil, false, err
		}
		var out []AccessApp
		for _, raw := range items {
			app, err := decodeAccessAppListItem(raw)
			if err != nil {
				return nil, false, err
			}
			out = append(out, app)
		}
		more := info != nil && page < info.TotalPages
		return out, more, nil
	})
}

func (c *HTTPClient) ListPolicies(ctx context.Context, accountID string) ([]Policy, error) {
	return paginate(ctx, func(page int) ([]Policy, bool, error) {
		q := url.Values{}
		q.Set("page", fmt.Sprintf("%d", page))
		q.Set("per_page", "50")
		resp, err := c.do(ctx, http.MethodGet, "/accounts/"+accountID+"/access/policies", q, nil)
		if err != nil {
			return nil, false, err
		}
		items, info, err := decodeEnvelopeList(resp)
		if err != nil {
			return nil, false, err
		}
		var out []Policy
		for _, raw := range items {
			var row struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			}
			if err := json.Unmarshal(raw, &row); err != nil {
				return nil, false, err
			}
			out = append(out, Policy{ID: row.ID, Name: row.Name})
		}
		more := info != nil && page < info.TotalPages
		return out, more, nil
	})
}

func (c *HTTPClient) CreateDNSRecord(ctx context.Context, zoneID string, req CreateDNSRecordRequest) (string, error) {
	body := map[string]any{
		"type":    "CNAME",
		"name":    req.Hostname,
		"content": req.TunnelID + ".cfargotunnel.com",
		"comment": DNSCommentPrefix,
		"proxied": true,
	}
	resp, err := c.do(ctx, http.MethodPost, "/zones/"+zoneID+"/dns_records", nil, body)
	if err != nil {
		return "", err
	}
	var result struct {
		ID string `json:"id"`
	}
	if err := decodeEnvelope(resp, &result); err != nil {
		return "", err
	}
	return result.ID, nil
}

func (c *HTTPClient) DeleteDNSRecord(ctx context.Context, zoneID, recordID string) error {
	resp, err := c.do(ctx, http.MethodDelete, "/zones/"+zoneID+"/dns_records/"+recordID, nil, nil)
	if err != nil {
		return err
	}
	return decodeEnvelope(resp, nil)
}

func (c *HTTPClient) ListDNSRecordsByName(ctx context.Context, zoneID, hostname string) ([]DNSRecord, error) {
	return listDNSRecords(ctx, c, zoneID, hostname, false)
}

func (c *HTTPClient) ListDNSRecords(ctx context.Context, zoneID, commentPrefix string) ([]DNSRecord, error) {
	return listDNSRecords(ctx, c, zoneID, commentPrefix, true)
}

func listDNSRecords(ctx context.Context, c *HTTPClient, zoneID, filter string, byComment bool) ([]DNSRecord, error) {
	return paginate(ctx, func(page int) ([]DNSRecord, bool, error) {
		q := url.Values{}
		q.Set("page", fmt.Sprintf("%d", page))
		q.Set("per_page", "50")
		if byComment {
			q.Set("comment.startswith", filter)
		} else {
			q.Set("name", filter)
		}
		resp, err := c.do(ctx, http.MethodGet, "/zones/"+zoneID+"/dns_records", q, nil)
		if err != nil {
			return nil, false, err
		}
		items, info, err := decodeEnvelopeList(resp)
		if err != nil {
			return nil, false, err
		}
		var out []DNSRecord
		for _, raw := range items {
			var row struct {
				ID      string `json:"id"`
				Name    string `json:"name"`
				Comment string `json:"comment"`
			}
			if err := json.Unmarshal(raw, &row); err != nil {
				return nil, false, err
			}
			out = append(out, DNSRecord{ID: row.ID, Name: row.Name, Comment: row.Comment})
		}
		more := info != nil && page < info.TotalPages
		return out, more, nil
	})
}

func (c *HTTPClient) GetTunnelConfiguration(ctx context.Context, accountID, tunnelID string) (*TunnelConfiguration, error) {
	resp, err := c.do(ctx, http.MethodGet, "/accounts/"+accountID+"/cfd_tunnel/"+tunnelID+"/configurations", nil, nil)
	if err != nil {
		return nil, err
	}
	var result struct {
		Config struct {
			Ingress []struct {
				Hostname string `json:"hostname"`
				Service  string `json:"service"`
			} `json:"ingress"`
		} `json:"config"`
	}
	if err := decodeEnvelope(resp, &result); err != nil {
		return nil, err
	}
	cfg := &TunnelConfiguration{}
	for _, in := range result.Config.Ingress {
		cfg.Ingress = append(cfg.Ingress, IngressRule{Hostname: in.Hostname, Service: in.Service})
	}
	return cfg, nil
}

func (c *HTTPClient) PutTunnelConfiguration(ctx context.Context, accountID, tunnelID string, ingress []IngressRule) error {
	entries := make([]map[string]string, 0, len(ingress))
	for _, in := range ingress {
		e := map[string]string{"service": in.Service}
		if in.Hostname != "" {
			e["hostname"] = in.Hostname
		}
		entries = append(entries, e)
	}
	body := map[string]any{"config": map[string]any{"ingress": entries}}
	resp, err := c.do(ctx, http.MethodPut, "/accounts/"+accountID+"/cfd_tunnel/"+tunnelID+"/configurations", nil, body)
	if err != nil {
		return err
	}
	return decodeEnvelope(resp, nil)
}

func (c *HTTPClient) ListAccounts(ctx context.Context) ([]Account, error) {
	return paginate(ctx, func(page int) ([]Account, bool, error) {
		q := url.Values{}
		q.Set("page", fmt.Sprintf("%d", page))
		q.Set("per_page", "50")
		resp, err := c.do(ctx, http.MethodGet, "/accounts", q, nil)
		if err != nil {
			return nil, false, err
		}
		items, info, err := decodeEnvelopeList(resp)
		if err != nil {
			return nil, false, err
		}
		var out []Account
		for _, raw := range items {
			var row struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(raw, &row); err != nil {
				return nil, false, err
			}
			out = append(out, Account{ID: row.ID})
		}
		more := info != nil && page < info.TotalPages
		return out, more, nil
	})
}

func (c *HTTPClient) ListZones(ctx context.Context) ([]Zone, error) {
	return paginate(ctx, func(page int) ([]Zone, bool, error) {
		q := url.Values{}
		q.Set("page", fmt.Sprintf("%d", page))
		q.Set("per_page", "50")
		resp, err := c.do(ctx, http.MethodGet, "/zones", q, nil)
		if err != nil {
			return nil, false, err
		}
		items, info, err := decodeEnvelopeList(resp)
		if err != nil {
			return nil, false, err
		}
		var out []Zone
		for _, raw := range items {
			var row struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			}
			if err := json.Unmarshal(raw, &row); err != nil {
				return nil, false, err
			}
			out = append(out, Zone{ID: row.ID, Name: row.Name})
		}
		more := info != nil && page < info.TotalPages
		return out, more, nil
	})
}

func paginate[T any](ctx context.Context, fetch func(page int) ([]T, bool, error)) ([]T, error) {
	var all []T
	for page := 1; ; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		items, more, err := fetch(page)
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if !more {
			break
		}
	}
	return all, nil
}

// RequestURL returns the last request URL shape for tests (via test hook).
func (c *HTTPClient) BaseURL() string { return c.baseURL }
