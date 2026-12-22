<#
.SYNOPSIS
Portfolio production. Deploys the last commit of origin/main, whose image GitHub Actions has published.

.EXAMPLE
powershell -ExecutionPolicy Bypass -File deploy/prod.ps1 deploy
powershell -ExecutionPolicy Bypass -File deploy/prod.ps1 restore-check   # restores the latest dumps into a temporary database

The repository is public, so the server comes only from the environment: PORTFOLIO_SSH_HOST (root@address)
and PORTFOLIO_SSH_KEY (path to the private key). The server half is prod-remote.sh.
#>
param([Parameter(Mandatory, Position = 0)][ValidateSet('deploy', 'restore-check')][string]$Action)
$ErrorActionPreference = 'Stop'
$server = $env:PORTFOLIO_SSH_HOST
$key = $env:PORTFOLIO_SSH_KEY
if (-not $server -or -not $key) { throw 'Set PORTFOLIO_SSH_HOST and PORTFOLIO_SSH_KEY, see deploy/README.md.' }
$sshOptions = @('-i', $key, '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=30')
Set-Location (Split-Path -Parent $PSScriptRoot)

function Invoke-Native([string]$Exe, [string[]]$Arguments) {
    & $Exe @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Exe exited with code $LASTEXITCODE" }
}

if ($Action -eq 'restore-check') {
    Invoke-Native ssh ($sshOptions + @($server, 'cd /opt/portfolio && docker compose exec -T backup sh /backup.sh restore-check'))
    exit 0
}

Invoke-Native git @('fetch', '--quiet', 'origin', 'main')
$rev = (git rev-parse origin/main).Trim()
Write-Output "deploying origin/main: $rev"

$name = "portfolio-$rev"
$archive = Join-Path $env:TEMP "$name.tar"
try {
    Invoke-Native git @('archive', "--prefix=$name/", '-o', $archive, $rev, 'deploy')
    Invoke-Native scp ($sshOptions + @('-q', $archive, "${server}:/tmp/$name.tar"))
    Invoke-Native ssh ($sshOptions + @($server, "cd /tmp && tar -xf $name.tar && bash $name/deploy/prod-remote.sh $rev; code=`$?; rm -rf $name $name.tar; exit `$code"))
} finally {
    Remove-Item -Force $archive -ErrorAction SilentlyContinue
}

[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12
$site = 'https://amiryusupov.uz/healthz'
try {
    Write-Output "$site -> $((Invoke-WebRequest -UseBasicParsing -TimeoutSec 30 $site).StatusCode)"
} catch {
    Write-Warning "The new image runs on the server, but $site does not open from here: $_. Expected until DNS and Caddy are set up."
}
