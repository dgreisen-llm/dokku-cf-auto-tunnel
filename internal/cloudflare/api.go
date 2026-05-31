package cloudflare

import "strings"

const (
	// ClientV4Base is the pinned Cloudflare REST API v4 base URL.
	ClientV4Base = "https://api.cloudflare.com/client/v4"
	// APIVersionQuery pins the API version on each request.
	APIVersionQuery = "2024-10-01"

	AccessAppNamePrefix = "[cf-auto-tunnel] "
	DNSCommentPrefix    = "managed-by:cf-auto-tunnel"
)

// FormatAccessAppName returns the ownership-prefixed Access app name.
func FormatAccessAppName(hostname string) string {
	return AccessAppNamePrefix + hostname
}

// OwnedAccessApp reports whether name is owned by this tool (name prefix).
func OwnedAccessApp(name string) bool {
	return strings.HasPrefix(name, AccessAppNamePrefix)
}

// OwnedDNSComment reports whether comment carries our ownership marker.
func OwnedDNSComment(comment string) bool {
	return comment == DNSCommentPrefix || strings.HasPrefix(comment, DNSCommentPrefix+":")
}
