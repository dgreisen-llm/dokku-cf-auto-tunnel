package sync

import "errors"

var (
	// ErrHostsFailed means one or more per-host reconcile steps failed.
	ErrHostsFailed = errors.New("one or more hosts failed to reconcile")

	// ErrMultipleAccounts means the token can see more than one account without ACCOUNT_ID set.
	ErrMultipleAccounts = errors.New("token has access to multiple accounts; set ACCOUNT_ID in plugin config")

	// ErrForeignDNS means a desired hostname has a DNS record not owned by this tool.
	ErrForeignDNS = errors.New("foreign DNS record on hostname")

	// ErrPolicyMissing means the referenced Access policy UUID does not exist.
	ErrPolicyMissing = errors.New("access policy not found in account")
)
