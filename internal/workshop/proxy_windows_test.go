//go:build windows

package workshop

import "testing"

func TestPickProxyForScheme(t *testing.T) {
	cases := []struct {
		server string
		scheme string
		want   string
	}{
		{"127.0.0.1:7897", "https", "127.0.0.1:7897"},
		{"http=127.0.0.1:8080;https=127.0.0.1:8443", "https", "127.0.0.1:8443"},
		{"http=127.0.0.1:8080;ftp=127.0.0.1:2121", "https", "127.0.0.1:8080"},
	}
	for _, tc := range cases {
		if got := pickProxyForScheme(tc.server, tc.scheme); got != tc.want {
			t.Errorf("pickProxyForScheme(%q, %q) = %q, want %q", tc.server, tc.scheme, got, tc.want)
		}
	}
}
