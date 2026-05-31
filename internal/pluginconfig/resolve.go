package pluginconfig

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// KeySource indicates where a plugin-global key is defined.
type KeySource int

const (
	SourceUnset KeySource = iota
	SourceFile
	SourceStore
)

// ResolvedKey is one plugin-global key and its value.
type ResolvedKey struct {
	Key    string
	Value  string
	Source KeySource
}

// GetKey resolves one key using the dual-source rule (unset if absent from both).
func GetKey(paths Paths, key string) (ResolvedKey, error) {
	if !IsKnownKey(key) {
		return ResolvedKey{}, fmt.Errorf("%w: %s", ErrUnknownKey, key)
	}
	fileVals, err := readFileSource(paths.DataFile)
	if err != nil {
		return ResolvedKey{}, err
	}
	storeVals, err := readStoreSource(paths.StoreDir)
	if err != nil {
		return ResolvedKey{}, err
	}
	fromFile, inFile := fileVals[key]
	fromStore, inStore := storeVals[key]
	switch {
	case inFile && inStore:
		return ResolvedKey{}, fmt.Errorf("%w: %s (file: %s, store: %s)", ErrKeyInBothSources, key, paths.DataFile, filepath.Join(paths.StoreDir, key))
	case inFile:
		return ResolvedKey{Key: key, Value: fromFile, Source: SourceFile}, nil
	case inStore:
		return ResolvedKey{Key: key, Value: fromStore, Source: SourceStore}, nil
	default:
		return ResolvedKey{Key: key, Source: SourceUnset}, nil
	}
}

// SetStore writes a key to the Dokku properties store if it is not set in the file source.
func SetStore(paths Paths, key, value string) error {
	if !IsKnownKey(key) {
		return fmt.Errorf("%w: %s", ErrUnknownKey, key)
	}
	if strings.TrimSpace(value) == "" {
		return ErrEmptyValue
	}
	fileVals, err := readFileSource(paths.DataFile)
	if err != nil {
		return err
	}
	if _, inFile := fileVals[key]; inFile {
		return fmt.Errorf("%w: %s (file: %s)", ErrKeyInBothSources, key, paths.DataFile)
	}
	if err := os.MkdirAll(paths.StoreDir, 0o700); err != nil {
		return err
	}
	p := filepath.Join(paths.StoreDir, key)
	return os.WriteFile(p, []byte(value), 0o600)
}

// UnsetStore removes a key from the properties store only.
func UnsetStore(paths Paths, key string) error {
	if !IsKnownKey(key) {
		return fmt.Errorf("%w: %s", ErrUnknownKey, key)
	}
	p := filepath.Join(paths.StoreDir, key)
	err := os.Remove(p)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// ListResolved returns every known key with source and value (token redacted when listing).
func ListResolved(paths Paths, redactToken bool) ([]ResolvedKey, error) {
	fileVals, err := readFileSource(paths.DataFile)
	if err != nil {
		return nil, err
	}
	storeVals, err := readStoreSource(paths.StoreDir)
	if err != nil {
		return nil, err
	}
	var out []ResolvedKey
	for _, key := range allKeys {
		fromFile, inFile := fileVals[key]
		fromStore, inStore := storeVals[key]
		switch {
		case inFile && inStore:
			return nil, fmt.Errorf("%w: %s (file: %s, store: %s)", ErrKeyInBothSources, key, paths.DataFile, filepath.Join(paths.StoreDir, key))
		case inFile:
			out = append(out, ResolvedKey{Key: key, Value: maybeRedact(key, fromFile, redactToken), Source: SourceFile})
		case inStore:
			out = append(out, ResolvedKey{Key: key, Value: maybeRedact(key, fromStore, redactToken), Source: SourceStore})
		default:
			out = append(out, ResolvedKey{Key: key, Source: SourceUnset})
		}
	}
	return out, nil
}

func maybeRedact(key, value string, redact bool) string {
	if redact && key == KeyAPIToken && value != "" {
		return "<redacted>"
	}
	return value
}

// ErrUnknownKey means the key is not in the plugin allow-list.
var ErrUnknownKey = errors.New("unknown plugin config key")

// ErrEmptyValue means a config write had an empty value.
var ErrEmptyValue = errors.New("value must not be empty")
