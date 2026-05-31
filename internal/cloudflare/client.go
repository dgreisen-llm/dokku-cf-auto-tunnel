package cloudflare

import "context"

// Client is the Cloudflare API surface used by sync.
type Client interface {
	CreateAccessApp(ctx context.Context, accountID string, req CreateAccessAppRequest) (appID string, err error)
	UpdateAccessApp(ctx context.Context, accountID, appID string, req UpdateAccessAppRequest) error
	DeleteAccessApp(ctx context.Context, accountID, appID string) error
	ListAccessApps(ctx context.Context, accountID string) ([]AccessApp, error)
	ListPolicies(ctx context.Context, accountID string) ([]Policy, error)
	CreateDNSRecord(ctx context.Context, zoneID string, req CreateDNSRecordRequest) (recordID string, err error)
	DeleteDNSRecord(ctx context.Context, zoneID, recordID string) error
	ListDNSRecords(ctx context.Context, zoneID, commentPrefix string) ([]DNSRecord, error)
	ListDNSRecordsByName(ctx context.Context, zoneID, hostname string) ([]DNSRecord, error)
	GetTunnelConfiguration(ctx context.Context, accountID, tunnelID string) (*TunnelConfiguration, error)
	PutTunnelConfiguration(ctx context.Context, accountID, tunnelID string, ingress []IngressRule) error
	ListAccounts(ctx context.Context) ([]Account, error)
	ListZones(ctx context.Context) ([]Zone, error)
}

// CreateAccessAppRequest is the input for creating a self-hosted Access app.
type CreateAccessAppRequest struct {
	Name     string
	Hostname string
	PolicyID string
}

// UpdateAccessAppRequest updates a self-hosted Access app (policy attachment).
type UpdateAccessAppRequest struct {
	PolicyID string
}

// AccessApp is a minimal Access application from list responses.
type AccessApp struct {
	ID        string
	Name      string
	PolicyIDs []string
}

// Policy is a reusable Access policy (id + name).
type Policy struct {
	ID   string
	Name string
}

// CreateDNSRecordRequest is the input for creating an owned DNS route.
type CreateDNSRecordRequest struct {
	Hostname string
	TunnelID string
	Comment  string
}

// DNSRecord is a minimal DNS record from list responses.
type DNSRecord struct {
	ID      string
	Name    string
	Comment string
}

// IngressRule is one tunnel ingress entry.
type IngressRule struct {
	Hostname string
	Service  string
}

// TunnelConfiguration is the current tunnel ingress configuration.
type TunnelConfiguration struct {
	Ingress []IngressRule
}

// Account is a Cloudflare account visible to the token.
type Account struct {
	ID string
}

// Zone is a DNS zone visible to the token.
type Zone struct {
	ID   string
	Name string
}
