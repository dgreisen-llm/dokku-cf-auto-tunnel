package pluginconfig

// Config holds plugin-global settings for reconcile runs.
type Config struct {
	TunnelID          string
	AccountID         string
	DefaultPolicyUUID string
	APIToken          string
	LockPath          string
}

// Known keys in file and Dokku properties store.
const (
	KeyTunnelID          = "TUNNEL_ID"
	KeyAccountID         = "ACCOUNT_ID"
	KeyDefaultPolicyUUID = "DEFAULT_POLICY_UUID"
	KeyAPIToken          = "API_TOKEN"
	KeyLockPath          = "LOCK_PATH"
)

const defaultLockPath = "/var/run/cf-auto-tunnel.lock"

// allKeys is the allow-list for config subcommands (later task).
var allKeys = []string{
	KeyTunnelID,
	KeyAccountID,
	KeyDefaultPolicyUUID,
	KeyAPIToken,
	KeyLockPath,
}

// KnownKeys returns plugin-global key names.
func KnownKeys() []string {
	out := make([]string, len(allKeys))
	copy(out, allKeys)
	return out
}

// IsKnownKey reports whether key is a valid plugin-global key.
func IsKnownKey(key string) bool {
	for _, k := range allKeys {
		if k == key {
			return true
		}
	}
	return false
}
