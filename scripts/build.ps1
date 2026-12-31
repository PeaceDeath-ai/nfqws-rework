param(
    [string]$GOOS = "linux",
    [string]$GOARCH = "arm64",
    [string]$OutDir = "",
    [switch]$Windows
)

$ErrorActionPreference = "Stop"
$root = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
if (-not $OutDir) { $OutDir = Join-Path $root "dist" }
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

Push-Location $root
try {
    $env:CGO_ENABLED = "0"
    if ($Windows) {
        $env:GOOS = "windows"
        $env:GOARCH = "amd64"
        $out = Join-Path $OutDir "nfqws-rework.exe"
        & go build -trimpath -ldflags "-s -w" -o $out ./cmd/nfqws-rework
    } else {
        $env:GOOS = $GOOS
        $env:GOARCH = $GOARCH
        $out = Join-Path $OutDir "nfqws-rework-$GOOS-$GOARCH"
        & go build -trimpath -ldflags "-s -w" -o $out ./cmd/nfqws-rework
    }
    if ($LASTEXITCODE -ne 0) { throw "go build failed ($LASTEXITCODE)" }
    $size = [math]::Round((Get-Item $out).Length / 1KB, 1)
    Write-Host "built: $out ($size KB)"
} finally {
    Pop-Location
}
