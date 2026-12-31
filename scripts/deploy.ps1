param(
    [string]$Rsh = "E:\VPS\tools\rsh.py",
    [string]$Python = "python",
    [string]$Binary = "",
    [switch]$SkipWebRestart,
    [ValidateSet("none", "rework", "original")]
    [string]$Switch = "none",
    [switch]$NoBuild
)

# Деплой nfqws-rework на роутер (Keenetic/Entware).
# Ничего не переключает, пока не передан -Switch rework|original.
# Оригинальный S51nfqws2 и /opt/etc/nfqws2/* не изменяются.

$ErrorActionPreference = "Stop"
$root = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
if (-not $Binary) { $Binary = Join-Path $root "dist\nfqws-rework-linux-arm64" }
if (-not $NoBuild) {
    & (Join-Path $PSScriptRoot "build.ps1") | Out-Host
    if ($LASTEXITCODE -ne 0) { throw "build failed" }
}
if (-not (Test-Path $Binary)) { throw "нет бинаря: $Binary" }
if (-not (Test-Path $Rsh)) { throw "нет rsh.py: $Rsh" }

$remoteDir = "/opt/etc/nfqws-rework"
$remoteBin = "$remoteDir/bin/nfqws-rework"

function Invoke-Rsh {
    param([string[]]$RshArgs)
    & $Python $Rsh @RshArgs
    if ($LASTEXITCODE -ne 0) { throw "rsh failed ($LASTEXITCODE): $($RshArgs -join ' ')" }
}

Write-Host "== prepare directories"
Invoke-Rsh @("mkdir -p $remoteDir/bin $remoteDir/runtime $remoteDir/lists $remoteDir/backups $remoteDir/staging /opt/var/log/nfqws-rework")

Write-Host "== upload binary"
Invoke-Rsh @("--put", $Binary, "$remoteBin.new")
Write-Host "== upload scripts"
Invoke-Rsh @("--put", (Join-Path $root "deploy\S60nfqws-rework"), "/opt/etc/init.d/S60nfqws-rework")
Invoke-Rsh @("--put", (Join-Path $root "deploy\S61nfqws-rework-web"), "/opt/etc/init.d/S61nfqws-rework-web")
Invoke-Rsh @("--put", (Join-Path $root "deploy\101-nfqws-rework.sh"), "/opt/etc/ndm/netfilter.d/101-nfqws-rework.sh")

Write-Host "== install on router"
Invoke-Rsh @(
    "mkdir -p $remoteDir/bin $remoteDir/runtime $remoteDir/lists $remoteDir/backups $remoteDir/staging /opt/var/log/nfqws-rework"
    "sh -n /opt/etc/init.d/S60nfqws-rework && sh -n /opt/etc/init.d/S61nfqws-rework-web && sh -n /opt/etc/ndm/netfilter.d/101-nfqws-rework.sh"
    "chmod +x /opt/etc/init.d/S60nfqws-rework /opt/etc/init.d/S61nfqws-rework-web /opt/etc/ndm/netfilter.d/101-nfqws-rework.sh"
    "chmod +x $remoteBin.new && mv $remoteBin.new $remoteBin"
    "$remoteBin --version 2>&1 || true"
    "ls -la $remoteBin"
)

if (-not $SkipWebRestart) {
    Write-Host "== restart web daemon (S61)"
    Invoke-Rsh @("/opt/etc/init.d/S61nfqws-rework-web restart; /opt/etc/init.d/S61nfqws-rework-web status; netstat -ltn 2>/dev/null | grep 9070 || true")
}

if ($Switch -ne "none") {
    Write-Host "== switch: $Switch"
    Invoke-Rsh @(
        "$remoteBin --data-dir $remoteDir --switch $Switch"
        "sleep 1; /opt/etc/init.d/S60nfqws-rework status"
        "/opt/etc/init.d/S51nfqws2 status"
    )
}
