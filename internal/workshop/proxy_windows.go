//go:build windows

package workshop

import (
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"unsafe"
)

// systemProxyURL resolves HTTP/HTTPS proxy from environment variables first,
// then falls back to the Windows Internet Settings registry key (ProxyEnable / ProxyServer).
// Go's standard http.ProxyFromEnvironment ignores Windows system proxies (e.g. Clash/VPN).
func systemProxyURL(req *http.Request) (*url.URL, error) {
	if u, err := http.ProxyFromEnvironment(req); err == nil && u != nil {
		return u, nil
	}
	return readWindowsSystemProxy(req.URL.Scheme)
}

func readWindowsSystemProxy(scheme string) (*url.URL, error) {
	var hKey syscall.Handle
	subKey, err := syscall.UTF16PtrFromString(`Software\Microsoft\Windows\CurrentVersion\Internet Settings`)
	if err != nil {
		return nil, nil
	}
	if err := syscall.RegOpenKeyEx(syscall.HKEY_CURRENT_USER, subKey, 0, syscall.KEY_READ, &hKey); err != nil {
		return nil, nil
	}
	defer syscall.RegCloseKey(hKey)

	enabled, ok := regQueryDWORD(hKey, "ProxyEnable")
	if !ok || enabled == 0 {
		return nil, nil
	}
	server, ok := regQueryString(hKey, "ProxyServer")
	if !ok || server == "" {
		return nil, nil
	}

	raw := pickProxyForScheme(server, scheme)
	if raw == "" {
		return nil, nil
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, nil
	}
	return u, nil
}

func pickProxyForScheme(server, scheme string) string {
	server = strings.TrimSpace(server)
	if !strings.Contains(server, "=") {
		return server
	}
	scheme = strings.ToLower(scheme)
	var fallback string
	for _, part := range strings.Split(server, ";") {
		part = strings.TrimSpace(part)
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		if k == scheme {
			return v
		}
		if k == "http" && fallback == "" {
			fallback = v
		}
	}
	return fallback
}

func regQueryDWORD(hKey syscall.Handle, name string) (uint32, bool) {
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, false
	}
	var typ uint32
	var val uint32
	size := uint32(unsafe.Sizeof(val))
	err = syscall.RegQueryValueEx(hKey, namePtr, nil, &typ, (*byte)(unsafe.Pointer(&val)), &size)
	if err != nil || typ != syscall.REG_DWORD {
		return 0, false
	}
	return val, true
}

func regQueryString(hKey syscall.Handle, name string) (string, bool) {
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return "", false
	}
	var typ uint32
	var size uint32
	if err := syscall.RegQueryValueEx(hKey, namePtr, nil, &typ, nil, &size); err != nil || size == 0 {
		return "", false
	}
	if typ != syscall.REG_SZ && typ != syscall.REG_EXPAND_SZ {
		return "", false
	}
	buf := make([]uint16, (size+1)/2)
	if err := syscall.RegQueryValueEx(hKey, namePtr, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &size); err != nil {
		return "", false
	}
	return syscall.UTF16ToString(buf), true
}
