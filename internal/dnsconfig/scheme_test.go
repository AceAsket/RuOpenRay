package dnsconfig

import "testing"

func TestRejectUnsupportedResolverSchemes(t *testing.T) {
	for _, scheme := range []string{"tls", "quic", "http", "ftp"} {
		if _, err := resolverForServer(scheme + "://example.org:53"); err == nil {
			t.Error(scheme)
		}
	}
}
