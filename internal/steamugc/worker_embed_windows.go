//go:build windows && embed_steamworker

package steamugc

import _ "embed"

//go:embed embedded/pzmodtools-steamworker.exe
var embeddedWorkerExe []byte
