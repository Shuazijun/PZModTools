param(
    [string]$Output = ""
)

$ErrorActionPreference = "Stop"

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
if ([string]::IsNullOrWhiteSpace($Output)) {
    $Output = Join-Path $repoRoot "PZModTools.exe"
}

$embedDir = Join-Path $repoRoot "internal\steamugc\embedded"
$workerPath = Join-Path $embedDir "pzmodtools-steamworker.exe"
$createdEmbedDir = $false

try {
    if (-not (Test-Path -LiteralPath $embedDir)) {
        New-Item -ItemType Directory -Path $embedDir -Force | Out-Null
        $createdEmbedDir = $true
    }

    Write-Host "Building embedded Steamworks worker: $workerPath"
    & go build -C $repoRoot -trimpath -ldflags="-H=windowsgui -s -w" -o $workerPath ./cmd/steamworker
    if ($LASTEXITCODE -ne 0) {
        throw "Failed to build embedded steamworker (exit code $LASTEXITCODE)"
    }

    Write-Host "Building single-file PZModTools: $Output"
    & go build -C $repoRoot -tags embed_steamworker -trimpath -ldflags="-H=windowsgui -s -w" -o $Output .
    if ($LASTEXITCODE -ne 0) {
        throw "Failed to build PZModTools (exit code $LASTEXITCODE)"
    }

    Write-Host "Done: $Output"
} finally {
    if (Test-Path -LiteralPath $workerPath) {
        Remove-Item -LiteralPath $workerPath -Force -ErrorAction SilentlyContinue
    }
    if ($createdEmbedDir -and (Test-Path -LiteralPath $embedDir)) {
        $remaining = Get-ChildItem -LiteralPath $embedDir -Force -ErrorAction SilentlyContinue
        if (-not $remaining) {
            Remove-Item -LiteralPath $embedDir -Force -ErrorAction SilentlyContinue
        }
    }
}
