//go:build !windows

package steamugc

import (
	"fmt"

	"pzmodtools/internal/uilang"
)

// OpenClient is only supported on Windows via steam_api64.dll.
func OpenClient(steamDLLPath string) (Publisher, error) {
	return nil, fmt.Errorf("%s", uilang.Pick(
		"Steamworks 直连上传仅支持 Windows (steam_api64.dll)",
		"Direct Steamworks upload is only supported on Windows (steam_api64.dll)",
	))
}
