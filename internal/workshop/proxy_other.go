//go:build !windows

package workshop

import (
	"net/http"
	"net/url"
)

func systemProxyURL(req *http.Request) (*url.URL, error) {
	return http.ProxyFromEnvironment(req)
}
