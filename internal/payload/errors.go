package payload

import "errors"

var (
	ErrInvalidState       = errors.New("invalid state")
	ErrEmptyHostname      = errors.New("hostname is required")
	ErrInvalidHostname    = errors.New("hostname must be DNS-shaped")
	ErrPrivateNeedsPolicy = errors.New("private state requires a policy")
	ErrPublicHasPolicy    = errors.New("public state must not set a policy")
	ErrEmptyLocalService  = errors.New("local service is required")
	ErrDuplicateHostname  = errors.New("duplicate hostname in desired set")
)
