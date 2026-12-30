# OpenRegia: install, update and manage your web radio on Windows.
# https://github.com/BranchScope/openregia
param(
  [Parameter(Position = 0)][string]$Command = 'help',
  [Parameter(Position = 1)][string]$Argument = '',
  [string]$Domain = '',
  [string]$Version = '',
  [int]$HttpPort = 0,
  [int]$HttpsPort = 0,
  [switch]$Media
)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
if ($PSScriptRoot) { Set-Location $PSScriptRoot }
$Repo = 'BranchScope/openregia'
$Utf8 = New-Object Text.UTF8Encoding $false

function Stop-Script($Message) { Write-Host $Message; exit 1 }
function Confirm-Choice($Question, [switch]$Always) {
  if ($env:OPENREGIA_YES -eq '1' -and -not $Always) { return $true }
  (Read-Host "$Question [y/N]") -match '^[yY]'
}
function Show-Usage {
  Write-Host @'
Usage: .\openregia.ps1 COMMAND

  install [-Domain radio.example.com]   install OpenRegia in this folder
  update                                take a backup and move to the latest version;
                                        if it does not start, everything goes back
  start | stop | restart | status       turn on, turn off, restart, show status
  logs                                  follow the logs (Ctrl+C to quit)
  backup [-Media]                       save a backup in .\backups (-Media: music too)
  restore FILE                          put everything back as it was in that backup
  recovery-code                         make a new code that opens keys, passwords and
                                        encrypted backups if this server gets lost
  reset-password EMAIL                  choose a new password for a user
  bots on | off                         play the station in Telegram and Discord calls
  updates on | off                      update from the control panel, with a button
  uninstall                             stop everything; asks before deleting data

Install options: -Version 1.0.0|latest|edge, -HttpPort N, -HttpsPort N
'@
}

$FromSource = (Test-Path Dockerfile) -and (Test-Path backend)
$EnvFile = Join-Path (Get-Location) '.env'

function Get-Setting($key) {
  if (-not (Test-Path $EnvFile)) { return '' }
  $m = [IO.File]::ReadAllLines($EnvFile) | Where-Object { $_.StartsWith("$key=") } | Select-Object -Last 1
  if ($m) { $m.Substring($key.Length + 1) } else { '' }
}
function Set-Setting($key, $value) {
  $done = $false
  $l = @(foreach ($r in [IO.File]::ReadAllLines($EnvFile)) { if ($r.StartsWith("$key=")) { if (-not $done) { $done = $true; "$key=$value" } } else { $r } })
  if (-not $done) { $l += "$key=$value" }
  [IO.File]::WriteAllText($EnvFile, ($l -join "`n") + "`n", $Utf8)
}
function Set-Profile($name, [bool]$on) { # turns an optional part of Compose on or off, leaving the others alone
  $l = @((Get-Setting 'COMPOSE_PROFILES') -split ',' | Where-Object { $_ -and $_ -ne $name })
  if ($on) { $l += $name }
  Set-Setting 'COMPOSE_PROFILES' ($l -join ',')
}
function New-Secret([int]$n) {
  $b = New-Object byte[] $n
  [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b)
  -join ($b | ForEach-Object { $_.ToString('x2') })
}

function Assert-Docker {
  if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
    Stop-Script 'Docker Desktop is required: get it from https://www.docker.com/products/docker-desktop and run this again.'
  }
  $old = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
  docker info *> $null
  $ok = $LASTEXITCODE -eq 0
  $ErrorActionPreference = $old
  if (-not $ok) { Stop-Script 'Docker is installed but not responding: open Docker Desktop, wait until it is ready and run this again.' }
}

# Downloads the files that come with a version: Compose, nginx and this very script.
function Get-Release($v) {
  $url = switch ($v) {
    'latest' { "https://github.com/$Repo/releases/latest/download/openregia-install.zip" }
    'edge' { "https://github.com/$Repo/archive/refs/heads/main.zip" }
    default { "https://github.com/$Repo/releases/download/v$v/openregia-install.zip" }
  }
  $t = Join-Path ([IO.Path]::GetTempPath()) ('openregia-' + [Guid]::NewGuid().ToString('n'))
  New-Item -ItemType Directory $t | Out-Null
  try {
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    try { Invoke-WebRequest -UseBasicParsing $url -OutFile "$t\o.zip" } catch { Stop-Script "Could not download version $v." }
    Expand-Archive "$t\o.zip" "$t\o"
    $src = (Get-ChildItem "$t\o" -Directory | Select-Object -First 1).FullName
    New-Item -ItemType Directory -Force nginx | Out-Null
    Copy-Item "$src\docker-compose.yml", "$src\.env.example", "$src\openregia.ps1", "$src\openregia.sh" . -Force # the .sh is for the updates from the control panel
    Copy-Item "$src\nginx\*" nginx -Force
    Remove-Item nginx\attesa.html -ErrorAction SilentlyContinue # its name up to 1.0
  } finally { Remove-Item -Recurse -Force $t }
}

function Start-Radio {
  if ($FromSource) { docker compose up -d --build --wait --remove-orphans }
  else {
    docker compose pull
    if ($LASTEXITCODE -eq 0) { docker compose up -d --wait --remove-orphans }
  }
  if ($LASTEXITCODE -ne 0) {
    Stop-Script "`nIt did not start. If you see `"address already in use`" or `"port is already allocated`" above, another program owns that port: change it in the .env file and try again. Otherwise look at .\openregia.ps1 logs"
  }
}

function Show-Address {
  $port = Get-Setting 'HTTP_PORT'
  $url = if ($port -and $port -ne '80') { "http://localhost:$port" } else { 'http://localhost' }
  $new = $false
  try { $new = -not (Invoke-RestMethod -UseBasicParsing "$url/api/status").setup_done } catch { }
  $d = Get-Setting 'DOMAIN'
  # The domain already leads here: there is nothing left to say about it.
  if ($d) { try { if ($null -ne (Invoke-RestMethod -UseBasicParsing -TimeoutSec 8 "https://$d/api/status").setup_done) { $url = "https://$d"; $d = '' } } catch { } }
  Write-Host ''
  if ($new) {
    Write-Host 'OpenRegia is ready. Create your account here:'
    Write-Host "`n    $url/setup?code=$(Get-Setting 'SETUP_CODE')`n"
    Write-Host 'The code in the link works once: without it nobody else can create the account.'
  } else { Write-Host "OpenRegia is running: $url" }
  if ($d) { Write-Host "As soon as the DNS of $d points to this computer, the certificate arrives by itself and your radio moves to https://$d" }
}

function Install-Radio {
  if ($Domain -and $Domain -notmatch '^([a-z0-9-]+\.)+[a-z0-9-]+$') { Stop-Script 'Write only the domain, for example radio.example.com' }
  Assert-Docker
  $v = $Version -replace '^v', ''
  if (-not $v) { $v = Get-Setting 'OPENREGIA_VERSION' }
  if (-not $v) { $v = 'latest' }
  if (-not $FromSource) { Get-Release $v }
  if (-not (Test-Path $EnvFile)) {
    Copy-Item .env.example $EnvFile
    Set-Setting 'POSTGRES_PASSWORD' (New-Secret 24)
    Set-Setting 'SETUP_CODE' (New-Secret 8)
    if ($FromSource) { Set-Setting 'COMPOSE_PATH_SEPARATOR' ':'; Set-Setting 'COMPOSE_FILE' 'docker-compose.yml:docker-compose.build.yml' }
  }
  Set-Setting 'OPENREGIA_VERSION' $v
  if ($Domain) { Set-Setting 'DOMAIN' $Domain }
  if ($HttpPort) { Set-Setting 'HTTP_PORT' $HttpPort }
  if ($HttpsPort) { Set-Setting 'HTTPS_PORT' $HttpsPort }
  Start-Radio; Show-Address
}

function Update-Radio {
  Assert-Docker
  if (-not (Test-Path $EnvFile)) { Stop-Script 'OpenRegia is not installed here: use .\openregia.ps1 install' }
  $images = @()
  if (docker compose ps -q --status running openregia) {
    Write-Host 'Saving a backup of the data, without the music...'
    Backup-Radio
    $images = @(docker compose ps -aq | ForEach-Object { docker inspect -f '{{.Image}} {{.Config.Image}}' $_ } | Where-Object { $_ -match 'ghcr.io/branchscope/openregia' }) # what is running now
  }
  if ($FromSource) {
    Write-Host 'Source install: update with git pull; rebuilding what is here.'
    Start-Radio
    docker compose up -d --force-recreate --wait nginx
    Show-Address
    return
  }
  $before = Join-Path ([IO.Path]::GetTempPath()) ('openregia-' + [Guid]::NewGuid().ToString('n'))
  New-Item -ItemType Directory $before | Out-Null
  Copy-Item docker-compose.yml, $EnvFile, nginx $before -Recurse
  try {
    Get-Release (Get-Setting 'OPENREGIA_VERSION')
    docker compose pull
    if ($LASTEXITCODE -eq 0) { docker compose up -d --wait --remove-orphans }
    if ($LASTEXITCODE -eq 0) { docker compose up -d --force-recreate --wait nginx }
    if ($LASTEXITCODE -ne 0) {
      if (-not $images) { Stop-Script 'It did not start: look at .\openregia.ps1 logs' }
      Write-Host "`nThe new version did not start: going back to the one before."
      docker compose logs --tail 30 openregia
      Copy-Item "$before\*" . -Recurse -Force
      foreach ($i in $images) { $id, $name = $i -split ' '; docker tag $id $name }
      docker compose up -d --wait --remove-orphans
      $script:Argument = $script:Saved; $env:OPENREGIA_YES = '1'
      Restore-Radio # the new version may have changed the data
      docker compose up -d --force-recreate --wait nginx
      Stop-Script "OpenRegia is back as it was before the update. Tell us what happened: https://github.com/$Repo/issues"
    }
  } finally { Remove-Item -Recurse -Force $before }
  foreach ($i in $images) { # the old images take up a lot of room
    $id = ($i -split ' ')[0]
    if (-not (docker ps -aq --filter "ancestor=$id")) { $ErrorActionPreference = 'Continue'; docker rmi $id *> $null; $ErrorActionPreference = 'Stop' }
  }
  Show-Address
}

function Backup-Radio {
  $extra = @(); if ($Media) { $extra = @('--media') }
  $out = docker compose exec -T openregia openregia backup @extra | Out-String
  if ($LASTEXITCODE -ne 0 -or $out -notmatch 'openregia-[a-z0-9_-]*\.tar\.gz(\.age)?') { Stop-Script 'The backup failed: look at .\openregia.ps1 logs' }
  $f = $Matches[0]
  New-Item -ItemType Directory -Force backups | Out-Null
  docker compose cp "openregia:/var/openregia/backups/$f" "backups/$f"
  if ($LASTEXITCODE -ne 0) { exit 1 }
  docker compose exec -T openregia rm -f "/var/openregia/backups/$f" # it now lives outside the container
  $script:Saved = "backups\$f"
  Write-Host "Backup saved to $script:Saved"
}

function Restore-Radio {
  if (-not $Argument) { Show-Usage; exit 1 }
  if (-not (Test-Path $Argument)) { Stop-Script "File $Argument not found" }
  Assert-Docker
  $f = Get-Item $Argument
  if (-not (Confirm-Choice "Everything here will be replaced by the contents of $($f.Name). Continue?")) { exit 1 }
  docker compose stop openregia
  $t = if ([Console]::IsInputRedirected) { '-T' } else { '-i' } # it may ask for the recovery code
  docker compose run --rm $t -e RECOVERY_CODE -v "$($f.DirectoryName):/restore:ro" openregia restore "/restore/$($f.Name)"
  $ok = $LASTEXITCODE -eq 0
  docker compose up -d --wait
  if (-not $ok) { Stop-Script 'The restore failed.' }
  Show-Address
}

function Set-Bots {
  if ($Argument -notin 'on', 'off') { Show-Usage; exit 1 }
  Assert-Docker
  if (-not (Test-Path $EnvFile)) { Stop-Script 'OpenRegia is not installed here: use .\openregia.ps1 install' }
  if ($Argument -eq 'on') {
    Set-Profile 'bots' $true
    Start-Radio
    Write-Host 'The bots are on. Set them up in your station, under Integrations > Calls.'
  } else {
    docker compose --profile bots rm -sf bots
    Set-Profile 'bots' $false
    Write-Host 'The bots are off. Their settings are still here.'
  }
}

function Set-Updates {
  if ($Argument -notin 'on', 'off') { Show-Usage; exit 1 }
  Assert-Docker
  if (-not (Test-Path $EnvFile)) { Stop-Script 'OpenRegia is not installed here: use .\openregia.ps1 install' }
  if ($Argument -eq 'on') {
    if ($FromSource) { Stop-Script 'This copy is built from its source: update it with git pull, then .\openregia.ps1 update' }
    if (-not (Test-Path openregia.sh)) { Get-Release (Get-Setting 'OPENREGIA_VERSION') }
    $here = (Get-Location).Path -replace '\\', '/'
    Set-Setting 'HERE' $here
    # How Docker Desktop calls this folder from the inside: C:/radio is /run/desktop/mnt/host/c/radio
    Set-Setting 'HERE_INSIDE' ('/run/desktop/mnt/host/' + $here.Substring(0, 1).ToLower() + $here.Substring(2))
    Set-Profile 'updates' $true
    Start-Radio
    Write-Host 'Now you can update from the control panel, under System > Updates.'
  } else {
    docker compose --profile updates rm -sf updater
    Set-Profile 'updates' $false
    Write-Host 'The button is off: update with .\openregia.ps1 update'
  }
}

function Uninstall-Radio {
  Assert-Docker
  docker compose --profile bots --profile updates down --remove-orphans
  Write-Host 'OpenRegia is stopped. Your data (music, settings, statistics) is still here.'
  if (Confirm-Choice 'Delete the data too? It cannot be recovered.' -Always) { docker compose --profile bots --profile updates down -v; Write-Host 'Data deleted.' }
}

switch ($Command) {
  'install' { Install-Radio }
  'update' { Update-Radio }
  'start' { Assert-Docker; docker compose up -d --wait; Show-Address }
  'stop' { Assert-Docker; docker compose stop }
  'restart' { Assert-Docker; docker compose restart; Show-Address }
  'status' { Assert-Docker; docker compose ps }
  'logs' { Assert-Docker; docker compose logs -f --tail 100 }
  'backup' { Assert-Docker; Backup-Radio }
  'restore' { Restore-Radio }
  'recovery-code' { Assert-Docker; docker compose exec -T openregia openregia recovery-code }
  'reset-password' { if (-not $Argument) { Show-Usage; exit 1 }; Assert-Docker; docker compose exec openregia openregia reset-password $Argument }
  'bots' { Set-Bots }
  'updates' { Set-Updates }
  'uninstall' { Uninstall-Radio }
  default { Show-Usage }
}
