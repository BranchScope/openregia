# OpenRegia: installa, aggiorna e gestisce la web radio su Windows.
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
$It = (Get-UICulture).TwoLetterISOLanguageName -eq 'it'
$Utf8 = New-Object Text.UTF8Encoding $false

function Write-Say($a, $b) { if ($It) { Write-Host $a } else { Write-Host $b } }
function Stop-Say($a, $b) { Write-Say $a $b; exit 1 }
function Confirm-Say($a, $b, [switch]$Always) {
  if ($env:OPENREGIA_YES -eq '1' -and -not $Always) { return $true }
  if ($It) { (Read-Host "$a [s/N]") -match '^[sSyY]' } else { (Read-Host "$b [y/N]") -match '^[sSyY]' }
}
function Show-Usage {
  Write-Say @'
Uso: .\openregia.ps1 COMANDO

  install [-Domain radio.esempio.it]    installa OpenRegia in questa cartella
  update                                salva un backup e passa all'ultima versione
  start | stop | restart | status       accende, spegne, riavvia, mostra lo stato
  logs                                  mostra cosa succede (Ctrl+C per uscire)
  backup [-Media]                       salva un backup in .\backups (-Media: anche la musica)
  restore FILE                          riporta tutto a com'era in quel backup
  reset-password EMAIL                  sceglie una nuova password per un utente
  uninstall                             ferma tutto; chiede prima di cancellare i dati

Opzioni di install: -Version 1.0.0|latest|edge, -HttpPort N, -HttpsPort N
'@ @'
Usage: .\openregia.ps1 COMMAND

  install [-Domain radio.example.com]   install OpenRegia in this folder
  update                                take a backup and move to the latest version
  start | stop | restart | status       turn on, turn off, restart, show status
  logs                                  follow the logs (Ctrl+C to quit)
  backup [-Media]                       save a backup in .\backups (-Media: music too)
  restore FILE                          put everything back as it was in that backup
  reset-password EMAIL                  choose a new password for a user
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
function New-Secret([int]$n) {
  $b = New-Object byte[] $n
  [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b)
  -join ($b | ForEach-Object { $_.ToString('x2') })
}

function Assert-Docker {
  if (-not (Get-Command docker -ErrorAction SilentlyContinue)) {
    Stop-Say 'Serve Docker Desktop: installalo da https://www.docker.com/products/docker-desktop e rilancia.' 'Docker Desktop is required: get it from https://www.docker.com/products/docker-desktop and run this again.'
  }
  $old = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
  docker info *> $null
  $ok = $LASTEXITCODE -eq 0
  $ErrorActionPreference = $old
  if (-not $ok) { Stop-Say 'Docker è installato ma non risponde: apri Docker Desktop, aspetta che sia pronto e rilancia.' 'Docker is installed but not responding: open Docker Desktop, wait until it is ready and run this again.' }
}

# Scarica i file che accompagnano una versione: Compose, nginx e questo stesso script.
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
    try { Invoke-WebRequest -UseBasicParsing $url -OutFile "$t\o.zip" } catch { Stop-Say "Non riesco a scaricare la versione $v." "Could not download version $v." }
    Expand-Archive "$t\o.zip" "$t\o"
    $src = (Get-ChildItem "$t\o" -Directory | Select-Object -First 1).FullName
    New-Item -ItemType Directory -Force nginx | Out-Null
    Copy-Item "$src\docker-compose.yml", "$src\.env.example", "$src\openregia.ps1" . -Force
    Copy-Item "$src\nginx\*" nginx -Force
  } finally { Remove-Item -Recurse -Force $t }
}

function Start-Radio {
  if ($FromSource) { docker compose up -d --build --wait --remove-orphans }
  else {
    docker compose pull
    if ($LASTEXITCODE -eq 0) { docker compose up -d --wait --remove-orphans }
  }
  if ($LASTEXITCODE -ne 0) {
    Stop-Say "`nNon è partito. Se qui sopra leggi `"address already in use`" o `"port is already allocated`", quella porta è di un altro programma: cambiala nel file .env e rilancia. Altrimenti guarda .\openregia.ps1 logs" "`nIt did not start. If you see `"address already in use`" or `"port is already allocated`" above, another program owns that port: change it in the .env file and try again. Otherwise look at .\openregia.ps1 logs"
  }
}

function Show-Address {
  $port = Get-Setting 'HTTP_PORT'
  $url = if ($port -and $port -ne '80') { "http://localhost:$port" } else { 'http://localhost' }
  $new = $false
  try { $new = -not (Invoke-RestMethod -UseBasicParsing "$url/api/status").setup_done } catch { }
  Write-Host ''
  if ($new) {
    Write-Say 'OpenRegia è pronta. Crea il tuo account da qui:' 'OpenRegia is ready. Create your account here:'
    Write-Host "`n    $url/configurazione?codice=$(Get-Setting 'SETUP_CODE')`n"
    Write-Say "Il codice nel link serve una volta sola: senza, nessuno può creare l'account al posto tuo." 'The code in the link works once: without it nobody else can create the account.'
  } else { Write-Say "OpenRegia è in funzione: $url" "OpenRegia is running: $url" }
  $d = Get-Setting 'DOMAIN'
  if ($d) { Write-Say "Appena il DNS di $d punta a questo computer, il certificato arriva da solo e la radio passa a https://$d" "As soon as the DNS of $d points to this computer, the certificate arrives by itself and your radio moves to https://$d" }
}

function Install-Radio {
  if ($Domain -and $Domain -notmatch '^([a-z0-9-]+\.)+[a-z0-9-]+$') { Stop-Say 'Scrivi solo il dominio, per esempio radio.esempio.it' 'Write only the domain, for example radio.example.com' }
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
  if (-not (Test-Path $EnvFile)) { Stop-Say 'Qui OpenRegia non è installata: usa .\openregia.ps1 install' 'OpenRegia is not installed here: use .\openregia.ps1 install' }
  if (docker compose ps -q --status running openregia) {
    Write-Say 'Salvo un backup dei dati, senza la musica...' 'Saving a backup of the data, without the music...'
    Backup-Radio
  }
  if ($FromSource) { Write-Say "Installazione dal codice: aggiorna con git pull, poi ricostruisco quello che c'è." 'Source install: update with git pull; rebuilding what is here.' }
  else { Get-Release (Get-Setting 'OPENREGIA_VERSION') }
  Start-Radio
  docker compose up -d --force-recreate --wait nginx
  Show-Address
}

function Backup-Radio {
  $extra = @(); if ($Media) { $extra = @('--media') }
  $out = docker compose exec -T openregia openregia backup @extra | Out-String
  if ($LASTEXITCODE -ne 0 -or $out -notmatch 'openregia-[a-z0-9_-]*\.tar\.gz') { Stop-Say 'Il backup non è riuscito: guarda .\openregia.ps1 logs' 'The backup failed: look at .\openregia.ps1 logs' }
  $f = $Matches[0]
  New-Item -ItemType Directory -Force backups | Out-Null
  docker compose cp "openregia:/var/openregia/backups/$f" "backups/$f"
  if ($LASTEXITCODE -ne 0) { exit 1 }
  docker compose exec -T openregia rm -f "/var/openregia/backups/$f" # ora sta fuori dal contenitore
  Write-Say "Backup salvato in backups\$f" "Backup saved to backups\$f"
}

function Restore-Radio {
  if (-not $Argument) { Show-Usage; exit 1 }
  if (-not (Test-Path $Argument)) { Stop-Say "Non trovo il file $Argument" "File $Argument not found" }
  Assert-Docker
  $f = Get-Item $Argument
  if (-not (Confirm-Say "Tutto quello che c'è adesso verrà sostituito dal contenuto di $($f.Name). Continuo?" "Everything here will be replaced by the contents of $($f.Name). Continue?")) { exit 1 }
  docker compose stop openregia
  docker compose run --rm -T -v "$($f.DirectoryName):/restore:ro" openregia restore "/restore/$($f.Name)"
  $ok = $LASTEXITCODE -eq 0
  docker compose up -d --wait
  if (-not $ok) { Stop-Say 'Il ripristino non è riuscito.' 'The restore failed.' }
  Show-Address
}

function Uninstall-Radio {
  Assert-Docker
  docker compose down --remove-orphans
  Write-Say 'OpenRegia è ferma. I dati (musica, impostazioni, statistiche) ci sono ancora.' 'OpenRegia is stopped. Your data (music, settings, statistics) is still here.'
  if (Confirm-Say 'Vuoi cancellare anche i dati? Non si possono recuperare.' 'Delete the data too? It cannot be recovered.' -Always) { docker compose down -v; Write-Say 'Dati cancellati.' 'Data deleted.' }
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
  'reset-password' { if (-not $Argument) { Show-Usage; exit 1 }; Assert-Docker; docker compose exec openregia openregia reset-password $Argument }
  'uninstall' { Uninstall-Radio }
  default { Show-Usage }
}
