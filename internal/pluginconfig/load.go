package pluginconfig

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Paths locates dual-source plugin-global config (overridable in tests).
type Paths struct {
	DataFile string // KEY=value file, e.g. /var/lib/dokku/data/cf-auto-tunnel/config
	StoreDir string // per-key files, e.g. /var/lib/dokku/config/cf-auto-tunnel
}

// DefaultPaths returns production Dokku paths.
func DefaultPaths() Paths {
	return Paths{
		DataFile: "/var/lib/dokku/data/cf-auto-tunnel/config",
		StoreDir: "/var/lib/dokku/config/cf-auto-tunnel",
	}
}

// Load resolves plugin-global config using the dual-source rule.
func Load(paths Paths) (Config, error) {
	fileVals, fileErr := readFileSource(paths.DataFile)
	if fileErr != nil {
		return Config{}, fileErr
	}
	storeVals, err := readStoreSource(paths.StoreDir)
	if err != nil {
		return Config{}, err
	}

	resolved := make(map[string]string)
	for _, key := range allKeys {
		fromFile, inFile := fileVals[key]
		fromStore, inStore := storeVals[key]
		switch {
		case inFile && inStore:
			return Config{}, fmt.Errorf("%w: %s (file: %s, store: %s)", ErrKeyInBothSources, key, paths.DataFile, filepath.Join(paths.StoreDir, key))
		case inFile:
			resolved[key] = fromFile
		case inStore:
			resolved[key] = fromStore
		}
	}

	cfg := Config{
		TunnelID:          resolved[KeyTunnelID],
		AccountID:         resolved[KeyAccountID],
		DefaultPolicyUUID: resolved[KeyDefaultPolicyUUID],
		APIToken:          resolved[KeyAPIToken],
		LockPath:          resolved[KeyLockPath],
	}
	if cfg.LockPath == "" {
		cfg.LockPath = defaultLockPath
	}

	if cfg.TunnelID == "" {
		return Config{}, fmt.Errorf("%w: %s", ErrRequiredKeyMissing, KeyTunnelID)
	}
	if cfg.APIToken == "" {
		return Config{}, fmt.Errorf("%w: %s", ErrRequiredKeyMissing, KeyAPIToken)
	}

	return cfg, nil
}

func readFileSource(path string) (map[string]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	if err := assertSecureConfigFile(path, info); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	vals := make(map[string]string)
	sc := bufio.NewScanner(f)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("%w: %s:%d", ErrMalformedConfigFile, path, lineNo)
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if !IsKnownKey(key) {
			continue
		}
		vals[key] = value
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return vals, nil
}

func readStoreSource(dir string) (map[string]string, error) {
	vals := make(map[string]string)
	for _, key := range allKeys {
		p := filepath.Join(dir, key)
		info, err := os.Stat(p)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		if key == KeyAPIToken {
			if err := assertSecureConfigFile(p, info); err != nil {
				return nil, err
			}
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		vals[key] = strings.TrimSpace(string(b))
	}
	return vals, nil
}

func assertSecureConfigFile(path string, info os.FileInfo) error {
	mode := info.Mode().Perm()
	if mode != 0o600 {
		return fmt.Errorf("%w: %s has mode %04o", ErrInsecureConfigFileMode, path, mode)
	}
	if requiresRootOwnership(path) {
		if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Uid != 0 {
			return fmt.Errorf("%w: %s", ErrInsecureConfigFileOwner, path)
		}
	}
	return nil
}

// RequiresRootOwnershipForTest exposes requiresRootOwnership for tests.
func RequiresRootOwnershipForTest(path string) bool {
	return requiresRootOwnership(path)
}

// requiresRootOwnership is true for installed Dokku paths (not test temp dirs).
func requiresRootOwnership(path string) bool {
	p := filepath.Clean(path)
	def := DefaultPaths()
	store := filepath.Clean(def.StoreDir)
	return p == filepath.Clean(def.DataFile) || strings.HasPrefix(p, store+string(filepath.Separator))
}

// RedactedSummary returns a debug-safe summary without the API token.
func (c Config) RedactedSummary() string {
	return fmt.Sprintf("tunnel_id=%s account_id=%s default_policy_uuid=%s lock_path=%s api_token=<redacted>",
		c.TunnelID, c.AccountID, c.DefaultPolicyUUID, c.LockPath)
}

// ErrKeyInBothSources means the same key was set in file and store.
var ErrKeyInBothSources = errors.New("key set in both config file and dokku store")

// ErrRequiredKeyMissing means a required key was absent from both sources.
var ErrRequiredKeyMissing = errors.New("required key missing from both sources")

// ErrInsecureConfigFileMode means the config file is not mode 0600.
var ErrInsecureConfigFileMode = errors.New("config file must be mode 0600")

// ErrInsecureConfigFileOwner means the config file is not owned by root.
var ErrInsecureConfigFileOwner = errors.New("config file must be owned by root")

// ErrMalformedConfigFile means the KEY=value file could not be parsed.
var ErrMalformedConfigFile = errors.New("malformed config file")
