<#
.SYNOPSIS
Copies the server's backups into OneDrive: only new files, over a key that can only read backups.
Warns with a window when the newest copy is older than 2 days.

.EXAMPLE
powershell -ExecutionPolicy Bypass -File deploy/fetch-backup.ps1            # copy now
powershell -ExecutionPolicy Bypass -File deploy/fetch-backup.ps1 -Install   # copy every day at 13:00

The server comes from PORTFOLIO_SSH_HOST, the key is %USERPROFILE%\.ssh\portfolio_backup, see deploy/README.md.
#>
param(
    [string]$Destination = (Join-Path $env:OneDrive 'Portfolio backups'),
    [switch]$Install
)
$ErrorActionPreference = 'Stop'

if ($Install) {
    $arguments = "-NoProfile -WindowStyle Hidden -ExecutionPolicy Bypass -File `"$PSCommandPath`" -Destination `"$Destination`""
    Register-ScheduledTask -Force -TaskName 'Portfolio backup' `
        -Action (New-ScheduledTaskAction -Execute 'powershell.exe' -Argument $arguments) `
        -Trigger (New-ScheduledTaskTrigger -Daily -At '13:00') `
        -Settings (New-ScheduledTaskSettingsSet -StartWhenAvailable -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries) | Out-Null
    Write-Output "Scheduled every day at 13:00 into $Destination"
    exit 0
}

function Invoke-Sftp([string[]]$Commands) {
    $batch = New-TemporaryFile
    try {
        Set-Content -Path $batch -Value $Commands -Encoding ascii
        $server = $env:PORTFOLIO_SSH_HOST -replace '^.*@', 'portfolio-backup@'
        $key = Join-Path $env:USERPROFILE '.ssh\portfolio_backup'
        sftp -b $batch -i $key -o IdentitiesOnly=yes -o ConnectTimeout=30 $server
        if ($LASTEXITCODE -ne 0) { throw "sftp exited with code $LASTEXITCODE" }
    } finally {
        Remove-Item $batch
    }
}

function Get-DumpAge([string]$Name) {
    $stamp = [regex]::Match($Name, '\d{8}-\d{6}').Value
    [DateTime]::UtcNow - [DateTime]::ParseExact($stamp, 'yyyyMMdd-HHmmss', [Globalization.CultureInfo]::InvariantCulture)
}

New-Item -ItemType Directory -Force (Join-Path $Destination 'images') | Out-Null
Set-Location $Destination

$failure = $null
try {
    if (-not $env:PORTFOLIO_SSH_HOST) { throw 'PORTFOLIO_SSH_HOST is not set' }
    # Names are checked before they become sftp commands and local paths. "-ls": there may be no pictures yet.
    $remote = Invoke-Sftp @('ls -1', '-ls -1 images') | Where-Object { $_ -match '^(\w+-\d{8}-\d{6}\.dump|images/[\w-]+\.(jpg|png))\s*$' } | ForEach-Object { $_.Trim() }
    $missing = @($remote | Where-Object { -not (Test-Path $_) })
    if ($missing) {
        Invoke-Sftp @($missing | ForEach-Object { "get $_ $_.part" }) | Out-Null
        foreach ($name in $missing) { Move-Item -Force "$name.part" $name }
    }
    Write-Output "copied: $($missing.Count) new of $(@($remote).Count)"
} catch {
    $failure = "$_"
    Write-Output "FAILED: $failure"
}

$dumps = @(Get-ChildItem -Filter '*.dump' | Where-Object { $_.Name -match '-\d{8}-\d{6}\.dump$' })
$newest = $dumps | Where-Object { $_.Name -like 'site-*' } | ForEach-Object { Get-DumpAge $_.Name } | Sort-Object | Select-Object -First 1
if ($null -ne $newest -and $newest.TotalDays -le 2) {
    # A little longer than on the server, or a dump on its last day there would be copied again.
    $dumps | Where-Object { (Get-DumpAge $_.Name).TotalDays -gt 35 } | Remove-Item
} else {
    $age = if ($null -eq $newest) { 'её ещё нет' } else { "ей $([int][Math]::Floor($newest.TotalDays)) дн." }
    $text = "Свежей копии бэкапа портфолио нет: $age`n`nПапка: $Destination`nОшибка: $(if ($failure) { $failure } else { 'на сервере нет новых бэкапов' })"
    # Closes by itself in 12 hours, so the next day's run is not blocked.
    (New-Object -ComObject WScript.Shell).Popup($text, 43200, 'Портфолио: бэкап', 48) | Out-Null
    exit 1
}
if ($failure) { exit 1 }
