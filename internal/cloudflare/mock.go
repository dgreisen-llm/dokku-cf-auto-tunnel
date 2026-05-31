package cloudflare

import (
	"context"
	"fmt"
	"sync"
)

// RecordedCall is one invocation captured by MockClient.
type RecordedCall struct {
	Method string
	Args   []any
}

// MockClient records Client method invocations and returns programmed responses.
type MockClient struct {
	mu    sync.Mutex
	Calls []RecordedCall

	// Programmed responses keyed by method name (e.g. "CreateAccessApp").
	Responses map[string]any
	Errors    map[string]error
}

// NewMockClient returns a mock with empty call history.
func NewMockClient() *MockClient {
	return &MockClient{
		Responses: make(map[string]any),
		Errors:    make(map[string]error),
	}
}

func (m *MockClient) record(method string, args ...any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Calls = append(m.Calls, RecordedCall{Method: method, Args: args})
}

func (m *MockClient) err(method string) error {
	if e, ok := m.Errors[method]; ok {
		return e
	}
	return nil
}

// CallsSnapshot returns a copy of recorded calls.
func (m *MockClient) CallsSnapshot() []RecordedCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]RecordedCall, len(m.Calls))
	copy(out, m.Calls)
	return out
}

func (m *MockClient) CreateAccessApp(ctx context.Context, accountID string, req CreateAccessAppRequest) (string, error) {
	m.record("CreateAccessApp", accountID, req)
	if err := m.err("CreateAccessApp"); err != nil {
		return "", err
	}
	if v, ok := m.Responses["CreateAccessApp"].(string); ok {
		return v, nil
	}
	return "new-app-id", nil
}

func (m *MockClient) UpdateAccessApp(ctx context.Context, accountID, appID string, req UpdateAccessAppRequest) error {
	m.record("UpdateAccessApp", accountID, appID, req)
	return m.err("UpdateAccessApp")
}

func (m *MockClient) DeleteAccessApp(ctx context.Context, accountID, appID string) error {
	m.record("DeleteAccessApp", accountID, appID)
	return m.err("DeleteAccessApp")
}

func (m *MockClient) ListAccessApps(ctx context.Context, accountID string) ([]AccessApp, error) {
	m.record("ListAccessApps", accountID)
	if err := m.err("ListAccessApps"); err != nil {
		return nil, err
	}
	if v, ok := m.Responses["ListAccessApps"].([]AccessApp); ok {
		return v, nil
	}
	return nil, nil
}

func (m *MockClient) ListPolicies(ctx context.Context, accountID string) ([]Policy, error) {
	m.record("ListPolicies", accountID)
	if err := m.err("ListPolicies"); err != nil {
		return nil, err
	}
	if v, ok := m.Responses["ListPolicies"].([]Policy); ok {
		return v, nil
	}
	return nil, nil
}

func (m *MockClient) CreateDNSRecord(ctx context.Context, zoneID string, req CreateDNSRecordRequest) (string, error) {
	m.record("CreateDNSRecord", zoneID, req)
	if err := m.err("CreateDNSRecord"); err != nil {
		return "", err
	}
	if v, ok := m.Responses["CreateDNSRecord"].(string); ok {
		return v, nil
	}
	return "", nil
}

func (m *MockClient) DeleteDNSRecord(ctx context.Context, zoneID, recordID string) error {
	m.record("DeleteDNSRecord", zoneID, recordID)
	return m.err("DeleteDNSRecord")
}

func (m *MockClient) ListDNSRecords(ctx context.Context, zoneID, commentPrefix string) ([]DNSRecord, error) {
	m.record("ListDNSRecords", zoneID, commentPrefix)
	if err := m.err("ListDNSRecords"); err != nil {
		return nil, err
	}
	key := "ListDNSRecords:" + zoneID
	if v, ok := m.Responses[key].([]DNSRecord); ok {
		return v, nil
	}
	if v, ok := m.Responses["ListDNSRecords"].([]DNSRecord); ok {
		return v, nil
	}
	return nil, nil
}

func (m *MockClient) ListDNSRecordsByName(ctx context.Context, zoneID, hostname string) ([]DNSRecord, error) {
	m.record("ListDNSRecordsByName", zoneID, hostname)
	if err := m.err("ListDNSRecordsByName"); err != nil {
		return nil, err
	}
	key := "ListDNSRecordsByName:" + zoneID + ":" + hostname
	if v, ok := m.Responses[key].([]DNSRecord); ok {
		return v, nil
	}
	if v, ok := m.Responses["ListDNSRecordsByName"].([]DNSRecord); ok {
		return v, nil
	}
	return nil, nil
}

func (m *MockClient) GetTunnelConfiguration(ctx context.Context, accountID, tunnelID string) (*TunnelConfiguration, error) {
	m.record("GetTunnelConfiguration", accountID, tunnelID)
	if err := m.err("GetTunnelConfiguration"); err != nil {
		return nil, err
	}
	if v, ok := m.Responses["GetTunnelConfiguration"].(*TunnelConfiguration); ok {
		return v, nil
	}
	return nil, nil
}

func (m *MockClient) PutTunnelConfiguration(ctx context.Context, accountID, tunnelID string, ingress []IngressRule) error {
	m.record("PutTunnelConfiguration", accountID, tunnelID, ingress)
	return m.err("PutTunnelConfiguration")
}

func (m *MockClient) ListAccounts(ctx context.Context) ([]Account, error) {
	m.record("ListAccounts")
	if err := m.err("ListAccounts"); err != nil {
		return nil, err
	}
	if v, ok := m.Responses["ListAccounts"].([]Account); ok {
		return v, nil
	}
	return nil, nil
}

func (m *MockClient) ListZones(ctx context.Context) ([]Zone, error) {
	m.record("ListZones")
	if err := m.err("ListZones"); err != nil {
		return nil, err
	}
	if v, ok := m.Responses["ListZones"].([]Zone); ok {
		return v, nil
	}
	return nil, nil
}

// Compile-time check that MockClient implements Client.
var _ Client = (*MockClient)(nil)

// MethodNames returns the method field from each recorded call in order.
func MethodNames(calls []RecordedCall) []string {
	out := make([]string, len(calls))
	for i, c := range calls {
		out[i] = c.Method
	}
	return out
}

// AssertClientMethod is a test helper that fails if the mock did not record the method.
func AssertClientMethod(t interface {
	Helper()
	Fatalf(string, ...any)
}, m *MockClient, want string) {
	t.Helper()
	calls := m.CallsSnapshot()
	if len(calls) == 0 {
		t.Fatalf("expected call %q, got none", want)
	}
	if calls[len(calls)-1].Method != want {
		t.Fatalf("last call = %q, want %q", calls[len(calls)-1].Method, want)
	}
}

// ProgramError sets a method to return err on the next call (stored in Errors map).
func (m *MockClient) ProgramError(method string, err error) {
	m.Errors[method] = err
}

// ProgramResponse stores a typed response for a method (caller must use correct type).
func (m *MockClient) ProgramResponse(method string, resp any) {
	m.Responses[method] = resp
}

// ErrSentinel is a stable error for tests.
var ErrSentinel = fmt.Errorf("programmed failure")
