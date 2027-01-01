//go:build !windows

package steamugc

import "fmt"

// OpenClient is only supported on Windows via steam_api64.dll.
func OpenClient(steamDLLPath string) (Publisher, error) {
	return nil, fmt.Errorf("Steamworks 直连上传仅支持 Windows (steam_api64.dll)")
}
