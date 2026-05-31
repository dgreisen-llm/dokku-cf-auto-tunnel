package cloudflare

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// ErrPolicyNotFound means no policy matched the name.
var ErrPolicyNotFound = fmt.Errorf("access policy not found")

// ErrPolicyAmbiguous means more than one policy matched the name.
var ErrPolicyAmbiguous = fmt.Errorf("ambiguous access policy name")

// ResolvePolicy resolves a friendly policy name to UUID, or passes UUIDs through.
func ResolvePolicy(ctx context.Context, c Client, accountID, nameOrUUID string) (string, error) {
	if _, err := uuid.Parse(nameOrUUID); err == nil {
		return nameOrUUID, nil
	}
	policies, err := c.ListPolicies(ctx, accountID)
	if err != nil {
		return "", err
	}
	var matches []Policy
	for _, p := range policies {
		if p.Name == nameOrUUID {
			matches = append(matches, p)
		}
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("%w: %q", ErrPolicyNotFound, nameOrUUID)
	case 1:
		return matches[0].ID, nil
	default:
		return "", fmt.Errorf("%w: %q (%d matches)", ErrPolicyAmbiguous, nameOrUUID, len(matches))
	}
}
