package dokku

import "errors"

var (
	// ErrAppInvalidState means CF_AUTO_TUNNEL_STATE has an unknown value.
	ErrAppInvalidState = errors.New("invalid CF_AUTO_TUNNEL_STATE")

	// ErrAppPublicWithPolicy means policy is set while state is public.
	ErrAppPublicWithPolicy = errors.New("CF_AUTO_TUNNEL_POLICY must not be set when state is public")

	// ErrAppNoHostname means no dokku domain and no CF_AUTO_TUNNEL_HOST override.
	ErrAppNoHostname = errors.New("no hostname for app")

	// ErrPrivateNoDefaultPolicy means a private app has no policy and plugin default is unset.
	ErrPrivateNoDefaultPolicy = errors.New("private app requires CF_AUTO_TUNNEL_POLICY or DEFAULT_POLICY_UUID in plugin config")
)
