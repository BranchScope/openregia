# OpenRegia: install, update and manage your web radio on Windows.
# https://github.com/BranchScope/openregia
param(
  [Parameter(Position = 0)][string]$Command = 'help',
  [Parameter(Position = 1)][string]$Argument = '',
  [string]$Domain = '',
  [string]$Version = '',
  [int]$HttpPort = 0,
  [int]$HttpsPort = 0,
  [switch]$Media,
  [switch]$Unsigned,
  [switch]$NoCheck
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
  check [-Domain radio.example.com]     look at this computer, and change nothing
  update [-Unsigned]                    take a backup and move to the latest version;
                                        if it does not start, everything goes back
  start | stop | restart | status       turn on, turn off, restart, show status
  logs                                  follow the logs (Ctrl+C to quit)
  backup [-Media]                       save a backup in .\backups (-Media: music too)
  restore FILE                          put everything back as it was in that backup
  restore "2026-12-31 09:42"            go back to a moment of the continuous backup
  recovery-code                         make a new code that opens keys, passwords and
                                        encrypted backups if this server gets lost
  reset-password EMAIL                  choose a new password for a user
  bots on | off                         play the station in Telegram and Discord calls
  http3 on | off                        whoever changes network goes on listening (UDP port 443)
  updates on | off                      update from the control panel, with a button
  card on | off                         let the NVIDIA card of this computer make the live videos
  small on | off                        for a computer with about 1 GB of memory
  database                              which PostgreSQL this is, and whether there is a newer one
  database update                       move to it: the old database stays until you say
  database back | forget                go back to the old one, or delete it
  uninstall                             stop everything; asks before deleting data

Install options: -Version 1.8.0|latest|edge, -HttpPort N, -HttpsPort N, -Unsigned,
-NoCheck (without looking at the computer first)
Every version is signed: -Unsigned installs one even if its signature can't be checked.
'@
}

$FromSource = (Test-Path Dockerfile) -and (Test-Path backend)
$EnvFile = Join-Path (Get-Location) '.env'
$CardFile = 'docker-compose.card.yml'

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

# Every version is built and signed by the workflows of this repository on GitHub, with a certificate that says which one it was
# and for which version. https://docs.sigstore.dev
$Cosign = 'ghcr.io/sigstore/cosign/cosign@sha256:14c59b6bf8c81a92558aef3628978860e0ca4997797cff8d1bb363d61266134d' # v3.1.7: it checks the signatures
$Why = "Either somebody changed it on the way, or this computer can't reach the servers of Sigstore (tuf-repo-cdn.sigstore.dev). Try again later. If you know what you are doing, add -Unsigned."
$script:Checked = $false
function Test-HasSignature($v) { -not $Unsigned -and $v -notmatch '^(0\.|1\.[0-7](\.|$))' } # they began with 1.8
function Test-Proof($v, [string[]]$What, [string[]]$Files) { # asks Cosign; the files are copied next to it
  $ref = switch ($v) { 'latest' { 'tags/v[0-9.]+' } 'edge' { 'heads/main' } default { 'tags/v' + $v.Replace('.', '[.]') } }
  $old = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
  try {
    $id = docker create --pull missing $Cosign $What[0] --certificate-oidc-issuer https://token.actions.githubusercontent.com --certificate-identity-regexp "^https://github[.]com/$Repo/[.]github/workflows/(image|release)[.]yml@refs/$ref`$" @($What | Select-Object -Skip 1)
    if ($LASTEXITCODE -ne 0) { return $false }
    $ok = $true
    foreach ($f in $Files) { docker cp $f "${id}:/$(Split-Path $f -Leaf)" *> $null; $ok = $ok -and $LASTEXITCODE -eq 0 }
    if ($ok) { $said = docker start -a $id 2>&1 | Out-String; $ok = $LASTEXITCODE -eq 0; if (-not $ok) { Write-Host ($said.Trim() -split "`n" | Select-Object -Last 1) } }
    docker rm $id *> $null
    return $ok
  } finally { $ErrorActionPreference = $old }
}
function Test-Signed { # are the images just downloaded the ones this repository built?
  $v = Get-Setting 'OPENREGIA_VERSION'; if (-not $v) { $v = 'latest' }
  if ($script:Checked -or -not (Test-HasSignature $v)) { return $true }
  Write-Host 'Checking the signatures...'
  $d = @(foreach ($i in (docker compose config --images | Where-Object { $_ -like 'ghcr.io/branchscope/openregia:*' } | Sort-Object -Unique)) {
      docker image inspect -f '{{range .RepoDigests}}{{println .}}{{end}}' $i | Where-Object { $_ -like 'ghcr.io/branchscope/openregia@*' } | Select-Object -First 1
    })
  if (-not $d -or -not (Test-Proof $v (@('verify') + $d) @())) { return $false }
  $script:Checked = $true
  $old = $ErrorActionPreference; $ErrorActionPreference = 'Continue'; docker rmi $Cosign *> $null; $ErrorActionPreference = $old # it takes up room, and is needed once in a while
  return $true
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
    if ((Test-HasSignature $v) -and $v -ne 'edge') { # that one is the repository itself, as it is now
      $ok = $false
      try { Invoke-WebRequest -UseBasicParsing "$url.sigstore.json" -OutFile "$t\o.json"; $ok = Test-Proof $v @('verify-blob', '--bundle', '/o.json', '/o.zip') @("$t\o.json", "$t\o.zip") } catch { }
      if (-not $ok) { Stop-Script "The signature of version $v is not right: nothing was changed. $Why" }
    }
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
    if ($LASTEXITCODE -eq 0) {
      if (-not (Test-Signed)) { Stop-Script "The signature is not right: nothing was started. $Why" }
      docker compose up -d --wait --remove-orphans
    }
  }
  if ($LASTEXITCODE -ne 0) {
    Stop-Script "`nIt did not start. If you see `"address already in use`" or `"port is already allocated`" above, another program owns that port: change it in the .env file and try again. Otherwise look at .\openregia.ps1 logs"
  }
}

function Update-Front($before) { # nginx reads its file again only if it is another one. Who is connected stays connected
  docker compose up -d --wait nginx
  if ($before -and (docker compose ps -q http3) -and (Test-Path "$before\nginx\http3.conf") -and (Get-FileHash "$before\nginx\http3.conf").Hash -ne (Get-FileHash nginx\http3.conf).Hash) { docker compose up -d --force-recreate http3 }
  if ($LASTEXITCODE -ne 0) { return }
  if ($before -and (Get-FileHash "$before\nginx\nginx.conf").Hash -eq (Get-FileHash nginx\nginx.conf).Hash) { return }
  if (-not ((docker compose config nginx) -match '^ *- nginx$')) { # somebody starts it their own way
    docker compose up -d --force-recreate --wait nginx
    return
  }
  docker compose exec -T nginx nginx -t -q
  if ($LASTEXITCODE -eq 0) { docker compose exec -T nginx nginx -s reload }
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

# ---- before an installation: everything is looked at, and nothing is changed
$Hosting = "https://github.com/$Repo/blob/main/docs/hosting.md"
$script:No = 0; $script:Doubts = 0; $script:Free = @()
function Write-Good($t) { Write-Host "  [ok] $t" }
function Write-Doubt($t) { $script:Doubts++; Write-Host "  [??] $t" }
function Write-Bad($t) { $script:No++; Write-Host "  [no] $t" }
function Test-Port($port, $name) { # is it free? With the name it has in .env, when it is not one of the two for the web
  $n = [int]("$port" -split ':')[-1]
  $who = @(Get-NetTCPConnection -State Listen -LocalPort $n -ErrorAction SilentlyContinue | ForEach-Object { (Get-Process -Id $_.OwningProcess -ErrorAction SilentlyContinue).ProcessName } | Where-Object { $_ } | Select-Object -Unique)
  $ours = if ($script:Docker) { docker ps --filter "publish=$n" --format '{{.Names}} {{.Labels}}' | Select-Object -First 1 }
  $p = if ($env:COMPOSE_PROJECT_NAME) { $env:COMPOSE_PROJECT_NAME } else { 'openregia' }
  if ($ours -and $ours -match "[ ,]com\.docker\.compose\.project=$p(,|$)") { $script:Free += $n; return }
  if ($ours) { $who = @("the container $(($ours -split ' ')[0])") }
  if (-not $who) {
    foreach ($l in (netsh int ipv4 show excludedportrange protocol=tcp)) {
      if ($l -match '^\s*(\d+)\s+(\d+)' -and $n -ge [int]$Matches[1] -and $n -le [int]$Matches[2]) { $who = @('Windows, which keeps it aside') }
    }
  }
  if (-not $who) { $script:Free += $n; return }
  $w = $who -join ', '; if ($w -eq 'System') { $w = 'Windows itself, almost always for IIS (World Wide Web Publishing Service: stop it in Services)' }
  if ($name) { Write-Bad "Port $n is used by $w. Give OpenRegia another one by writing it before the command: `$env:$name = $($n + 1000); .\openregia.ps1 install" }
  else { Write-Bad "Port $n is used by $w. Close it, or give OpenRegia other ports: -HttpPort 8080 -HttpsPort 8443" }
}
function Test-Reach($url) { # any answer will do, also a "no"
  try { Invoke-WebRequest -UseBasicParsing -TimeoutSec 10 $url | Out-Null; return $true } catch { return $null -ne $_.Exception.Response }
}

function Test-Computer($domain, $http, $https) {
  Write-Host 'Looking at this computer: nothing is changed until this is over.'
  [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
  if ([Environment]::Is64BitOperatingSystem) { Write-Good "Processor: $env:PROCESSOR_ARCHITECTURE" } else { Write-Bad 'OpenRegia needs Windows with 64 bits.' }
  $old = $ErrorActionPreference; $ErrorActionPreference = 'Continue'; $script:Docker = $false
  if (-not (Get-Command docker -ErrorAction SilentlyContinue)) { Write-Bad 'Docker Desktop is missing: get it from https://www.docker.com/products/docker-desktop' }
  else {
    docker info *> $null; $script:Docker = $LASTEXITCODE -eq 0
    if ($script:Docker) { Write-Good 'Docker: it answers' } else { Write-Bad 'Docker is installed but not responding: open Docker Desktop and wait until it is ready.' }
  }
  # What counts is what Docker was given, not what the computer has.
  $m = 0; if ($script:Docker) { $m = [int]([long]"0$(docker info -f '{{.MemTotal}}')" / 1MB) }
  $ErrorActionPreference = $old
  if (-not $m) { try { $m = [int]((Get-CimInstance Win32_ComputerSystem).TotalPhysicalMemory / 1MB) } catch { } }
  if ($m -and $m -lt 700) { Write-Bad "Memory: $m MB are too few. OpenRegia needs 1 GB, and is comfortable with 2." }
  elseif ($m -and $m -lt 1500) { Write-Doubt "Memory: $m MB. It is enough for one station without video. In Docker Desktop, Settings > Resources gives it more." }
  elseif ($m) { Write-Good "Memory: $m MB" }
  $d = [int][math]::Floor((Get-PSDrive $env:SystemDrive[0]).Free / 1GB)
  if ($d -lt 4) { Write-Bad "Disk: $d GB free on $env:SystemDrive. OpenRegia alone takes about 3, and then there is the music: make some room." }
  elseif ($d -lt 10) { Write-Doubt "Disk: $d GB free on $env:SystemDrive. It is enough to begin, but 10 GB hold only about a thousand tracks." }
  else { Write-Good "Disk: $d GB free" }
  if (-not (Test-Reach 'https://github.com')) { Write-Bad "github.com can't be reached from here: look at the network and the firewall of this computer." }
  elseif (-not (Test-Reach 'https://ghcr.io/v2/')) { Write-Bad "ghcr.io can't be reached from here. OpenRegia is downloaded from there: a firewall may be in the way." }
  else { Write-Good 'Network: the addresses OpenRegia is downloaded from answer' }
  $out = ''
  try {
    $r = Invoke-WebRequest -UseBasicParsing -TimeoutSec 8 'https://1.1.1.1/cdn-cgi/trace'
    if ("$($r.Content)" -match '(?m)^ip=([\d.]+)\s*$') { $out = $Matches[1] }
    $off = [int][math]::Abs(([DateTimeOffset]::UtcNow - [DateTimeOffset]::Parse("$($r.Headers['Date'])", [Globalization.CultureInfo]::InvariantCulture)).TotalSeconds)
    if ($off -gt 120) { Write-Doubt "The clock is wrong by $off seconds: programs would start at the wrong time. Settings > Time & language > Date & time > Sync now" } else { Write-Good 'Clock: right' }
  } catch { }
  Test-Port $http; Test-Port $https
  foreach ($x in @('STREAM_PORT', 8000), @('SHOUTCAST_PORT', 8001), @('SFTP_PORT', 2022)) {
    $n = [Environment]::GetEnvironmentVariable($x[0]); if (-not $n) { $n = Get-Setting $x[0] }; if (-not $n) { $n = $x[1] }
    Test-Port $n $x[0]
  }
  if ($script:Free) { Write-Good "Free ports: $($script:Free -join ' ')" }
  $mine = @(Get-NetIPAddress -AddressFamily IPv4 -ErrorAction SilentlyContinue | ForEach-Object { $_.IPAddress })
  if (-not $out) { Write-Doubt "I can't tell the address of this computer on the internet." }
  elseif ($mine -contains $out) { Write-Good "Address on the internet: $out" }
  else { Write-Doubt "This computer is behind a router: from outside it is $out. Listeners come in only if the router passes ports $http, $https and 8000 on to it. $Hosting says how, and how to know whether your line allows it." }
  if ($domain) {
    $to = @(Resolve-DnsName $domain -Type A -DnsOnly -ErrorAction SilentlyContinue | Where-Object { $_.Type -eq 'A' } | ForEach-Object { $_.IPAddress })
    $six = @(Resolve-DnsName $domain -Type AAAA -DnsOnly -ErrorAction SilentlyContinue | Where-Object { $_.Type -eq 'AAAA' } | ForEach-Object { $_.IPAddress })
    $server = ''; if ($to) { try { $server = "$((Invoke-WebRequest -UseBasicParsing -TimeoutSec 8 "http://$domain").Headers['Server'])" } catch { if ($_.Exception.Response) { $server = "$($_.Exception.Response.Headers['Server'])" } } }
    if (-not $to) { Write-Doubt "$domain does not lead anywhere yet. Where you bought it, add a record of type A with value $(if ($out) { $out } else { 'the address of this computer' }). Until then the radio works at the address of the computer." }
    elseif ($server -eq 'cloudflare') { Write-Doubt "$domain goes through the proxy of Cloudflare: the certificate may not arrive, and programs for DJs can't connect. In its DNS page press the orange cloud, so that it becomes grey (DNS only)." }
    elseif (-not $out) { Write-Doubt "$domain leads to $($to -join ' '): check that it is this computer." }
    elseif ($to.Count -eq 1 -and $to[0] -eq $out) { Write-Good "$domain leads here" }
    else { Write-Doubt "$domain leads to $($to -join ' '), and this computer is $out. Where you bought the domain, leave only one record of type A, with value $out. If you have just changed it, it can take an hour." }
    $ours6 = @(Get-NetIPAddress -AddressFamily IPv6 -ErrorAction SilentlyContinue | ForEach-Object { $_.IPAddress })
    if ($six -and $server -ne 'cloudflare' -and $ours6 -notcontains $six[0]) { Write-Doubt "$domain has a record of type AAAA too, for IPv6, and it leads to another computer: $($six[0]). Delete it, or the certificate does not arrive." }
  }
  Write-Host "  [  ] From here nobody can tell whether the ports are open from outside. Once it is installed, the Check-up of the station tries.`n"
}
function Show-Computer {
  $h = if ($HttpPort) { $HttpPort } else { Get-Setting 'HTTP_PORT' }; $s = if ($HttpsPort) { $HttpsPort } else { Get-Setting 'HTTPS_PORT' }
  Test-Computer $(if ($Domain) { $Domain } else { Get-Setting 'DOMAIN' }) $(if ($h) { $h } else { 80 }) $(if ($s) { $s } else { 443 })
  if ($script:No) { Stop-Script 'OpenRegia would not work here yet: put right what has [no].' }
  if ($script:Doubts) { Write-Host 'OpenRegia can be installed. Read what has [??] first.' } else { Write-Host 'OpenRegia can be installed.' }
}

function Assert-Alone { # without its .env a new installation would take over the one that is already here, and lock it out of its own data
  $p = if ($env:COMPOSE_PROJECT_NAME) { $env:COMPOSE_PROJECT_NAME } else { 'openregia' }
  if (-not (docker volume ls -q --filter "name=^${p}_db(18)?`$")) { return }
  $id = docker ps -aq --filter "label=com.docker.compose.project=$p" | Select-Object -First 1
  $dir = if ($id) { docker inspect -f '{{index .Config.Labels "com.docker.compose.project.working_dir"}}' $id }
  if ($dir -and $dir -ne (Get-Location).Path) {
    Stop-Script "OpenRegia is already installed on this computer, in ${dir}: go there and use .\openregia.ps1 update. To move it here, copy that whole folder, .env included."
  }
  $all = (docker volume ls -q --filter "label=com.docker.compose.project=$p") -join ' '
  Stop-Script "The data of an OpenRegia installed earlier is still on this computer, but its .env file, which has the password of the database, is not in this folder. Copy it here and run this again. To start over without that data: docker volume rm $all"
}

function Install-Radio {
  if ($Domain -and $Domain -notmatch '^([a-z0-9-]+\.)+[a-z0-9-]+$') { Stop-Script 'Write only the domain, for example radio.example.com' }
  if (-not (Test-Path $EnvFile) -and -not $NoCheck) {
    Test-Computer $Domain $(if ($HttpPort) { $HttpPort } else { 80 }) $(if ($HttpsPort) { $HttpsPort } else { 443 })
    if ($script:No) { Stop-Script 'Nothing was changed. Put right what has [no] and run this again, or add -NoCheck to go on anyway.' }
    if ($script:Doubts -and [Environment]::UserInteractive -and -not [Console]::IsInputRedirected -and -not (Confirm-Choice 'Go on with the installation?')) { Stop-Script 'Nothing was changed.' }
  }
  Assert-Docker
  $v = $Version -replace '^v', ''
  if (-not $v) { $v = Get-Setting 'OPENREGIA_VERSION' }
  if (-not $v) { $v = 'latest' }
  if (-not (Test-Path $EnvFile)) { Assert-Alone }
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
  foreach ($k in 'STREAM_PORT', 'SHOUTCAST_PORT', 'SFTP_PORT') { $x = [Environment]::GetEnvironmentVariable($k); if ($x) { Set-Setting $k $x } }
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
    Update-Front
    Show-Address
    return
  }
  $before = Join-Path ([IO.Path]::GetTempPath()) ('openregia-' + [Guid]::NewGuid().ToString('n'))
  New-Item -ItemType Directory $before | Out-Null
  Copy-Item docker-compose.yml, $EnvFile, nginx $before -Recurse
  $arrived = $false
  try {
    $v = Get-Setting 'OPENREGIA_VERSION'
    if ($v -and (Get-Setting 'OPENREGIA_FOLLOWS') -eq "latest@$v") { $v = 'latest'; Set-Setting 'OPENREGIA_VERSION' $v } # an update by itself had chosen the number
    Get-Release $v
    docker compose pull
    if ($LASTEXITCODE -ne 0) { Stop-Script 'The new version did not arrive whole, and nothing was changed. The reason is above: no room left on the disk, perhaps, or no network.' }
    if (-not (Test-Signed)) { Stop-Script "The new version was not installed, and nothing was changed. $Why" }
    $arrived = $true
    $new = [regex]::Match((Get-Content -Raw docker-compose.yml), '(?m)^\s*image:.*:(carrier-\d+)\s*$').Groups[1].Value
    $id = docker compose ps -q carrier
    if ($id -and $new -and -not (docker inspect -f '{{.Config.Image}}' $id).EndsWith(":$new")) {
      Write-Host "`nThis update also replaces the part that keeps the connections: this once, listeners, live shows and calls stop for a few seconds. From here on they no longer will."
      $on = @(docker compose exec -T openregia openregia on-air | Where-Object { $_ -match '^live: ' } | ForEach-Object { $_.Trim() -replace '^live: ' })
      if ($on -and -not (Confirm-Choice "Somebody is live now on $($on -join ', '). Update anyway?")) { $arrived = $false; Stop-Script 'Nothing was changed: run this again when the live is over.' }
    }
    if ($images) { # what takes long is done now, while the version before is still on air. If it fails, the new version does it when it starts
      Write-Host 'Getting ready: the radio is still on air...'
      docker compose run --rm --no-deps -T openregia prepare
    }
    docker compose up -d --wait --remove-orphans
    if ($LASTEXITCODE -eq 0) { Update-Front $before }
    if ($LASTEXITCODE -ne 0) {
      if (-not $images) { Stop-Script 'It did not start: look at .\openregia.ps1 logs' }
      Write-Host "`nThe new version did not start: going back to the one before."
      docker compose logs --tail 30 openregia
      $front = New-Item -ItemType Directory (Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid())); Copy-Item nginx $front -Recurse # what nginx may be using now
      Copy-Item "$before\*" . -Recurse -Force
      foreach ($i in $images) { $id, $name = $i -split ' '; docker tag $id $name }
      docker compose up -d --wait --remove-orphans
      $script:Argument = $script:Saved; $env:OPENREGIA_YES = '1'
      Restore-Radio # the new version may have changed the data
      Update-Front $front # replaced, it would refuse everybody for some seconds
      Remove-Item $front -Recurse -Force
      Stop-Script "OpenRegia is back as it was before the update. Tell us what happened: https://github.com/$Repo/issues"
    }
  } finally {
    if (-not $arrived) { # Ctrl+C, a full disk, no network: what runs is still the version before, and its files have to be too
      Copy-Item "$before\*" . -Recurse -Force
      foreach ($i in $images) { $id, $name = $i -split ' '; docker tag $id $name }
    }
    Remove-Item -Recurse -Force $before
  }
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

# After a long stop nginx says it is unwell, and Compose would not wait for it.
function Start-Again { docker compose up -d; docker compose up -d --wait openregia }

function Restore-Moment {
  Assert-Docker
  if (-not (Confirm-Choice "Settings, playlists, schedule and statistics will go back to $Argument. Continue?")) { exit 1 }
  $at = [datetime]::ParseExact($Argument, 'yyyy-MM-dd HH:mm', [cultureinfo]::InvariantCulture).ToUniversalTime().ToString('yyyy-MM-dd HH:mm', [cultureinfo]::InvariantCulture)
  $ok = $false
  try {
    docker compose stop openregia
    $t = if ([Console]::IsInputRedirected) { '-T' } else { '-i' } # it may ask for the recovery code
    docker compose run --rm $t -e RECOVERY_CODE -e TZ=UTC openregia restore $at # the time on the clock of this computer
    $ok = $LASTEXITCODE -eq 0
  } finally { Start-Again } # also after Ctrl+C: the station goes back on air
  if (-not $ok) { Stop-Script 'Nothing was changed.' }
  Show-Address
}

function Restore-Radio {
  if (-not $Argument) { Show-Usage; exit 1 }
  if (-not (Test-Path $Argument) -and $Argument -match '^\d{4}-\d\d-\d\d \d\d:\d\d$') { Restore-Moment; return }
  if (-not (Test-Path $Argument)) { Stop-Script "File $Argument not found" }
  Assert-Docker
  $f = Get-Item $Argument
  if (-not (Confirm-Choice "Everything here will be replaced by the contents of $($f.Name). Continue?")) { exit 1 }
  $ok = $false
  try {
    docker compose stop openregia
    $t = if ([Console]::IsInputRedirected) { '-T' } else { '-i' } # it may ask for the recovery code
    docker compose run --rm $t -e RECOVERY_CODE -v "$($f.DirectoryName):/restore:ro" openregia restore "/restore/$($f.Name)"
    $ok = $LASTEXITCODE -eq 0
  } finally { Start-Again } # also after Ctrl+C: the station goes back on air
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

function Set-Http3 { # on its own, and not with the rest: if the port is taken nobody else has to notice
  if ($Argument -notin 'on', 'off') { Show-Usage; exit 1 }
  Assert-Docker
  if (-not (Test-Path $EnvFile)) { Stop-Script 'OpenRegia is not installed here: use .\openregia.ps1 install' }
  if ($Argument -eq 'on') {
    docker compose --profile http3 up -d --wait --no-deps http3
    if ($LASTEXITCODE -ne 0) {
      docker compose --profile http3 rm -sf http3
      Stop-Script 'HTTP/3 did not start, and everything else goes on as before. If you see "address already in use" above, another program, a VPN perhaps, owns that UDP port.'
    }
    Set-Profile 'http3' $true
    Write-Host 'HTTP/3 is running. Open UDP port 443 in the firewall too, and turn the switch on under System > Settings.'
  } else {
    docker compose --profile http3 rm -sf http3
    Set-Profile 'http3' $false
    Write-Host 'HTTP/3 is off: the browsers go on with HTTP/2.'
  }
}

function Set-ExtraFile($name, [bool]$on) { # one more Compose file, next to those already in use
  $s = Get-Setting 'COMPOSE_PATH_SEPARATOR'; if (-not $s) { $s = ';' } # the one of Windows
  $own = @('compose.override.yml', 'compose.override.yaml', 'docker-compose.override.yml', 'docker-compose.override.yaml' | Where-Object { Test-Path $_ } | Select-Object -First 1)
  $usual = (@('docker-compose.yml') + $own) -join $s # what Compose reads when nobody says anything
  $now = Get-Setting 'COMPOSE_FILE'; if (-not $now) { $now = $usual }
  $l = @($now.Split($s) | Where-Object { $_ -and $_ -ne $name })
  if ($on) { $l += $name }
  $new = $l -join $s
  if ($new -ne $usual) { Set-Setting 'COMPOSE_PATH_SEPARATOR' $s; Set-Setting 'COMPOSE_FILE' $new }
  else { [IO.File]::WriteAllText($EnvFile, (@([IO.File]::ReadAllLines($EnvFile) | Where-Object { -not $_.StartsWith('COMPOSE_FILE=') }) -join "`n") + "`n", $Utf8) }
}

function Test-Card { # Docker Desktop hands over the cards of NVIDIA, and no others
  $image = docker compose config --images | Where-Object { $_ -notmatch 'postgres|nginx|carrier|bots|updater' } | Select-Object -First 1
  docker run --rm --gpus all --entrypoint true $image | Out-Null
  $LASTEXITCODE -eq 0
}
function Start-Up { # a card that is no longer there must not keep the station off the air
  docker compose up -d --wait
  if ($LASTEXITCODE -eq 0 -or -not (Test-Path $CardFile) -or (Test-Card)) { return }
  Set-ExtraFile $CardFile $false; Remove-Item $CardFile
  Write-Host 'The graphics card does not answer: going on without it. When it is back: .\openregia.ps1 card on'
  docker compose up -d --wait
}

function Set-Card {
  if ($Argument -notin 'on', 'off') { Show-Usage; exit 1 }
  Assert-Docker
  if (-not (Test-Path $EnvFile)) { Stop-Script 'OpenRegia is not installed here: use .\openregia.ps1 install' }
  if ($Argument -eq 'on') {
    if (-not (Test-Card)) { Stop-Script 'Docker cannot hand a graphics card over, and nothing was changed: it needs an NVIDIA card, with its driver up to date, and Docker Desktop with WSL 2. The videos go on as before.' }
    [IO.File]::WriteAllText((Join-Path (Get-Location) $CardFile), @'
# Written by .\openregia.ps1 card on: it hands the graphics card of this computer to OpenRegia. .\openregia.ps1 card off takes it away.
services:
  openregia:
    environment: { NVIDIA_DRIVER_CAPABILITIES: "video,compute,utility" }
    deploy: { resources: { reservations: { devices: [{ driver: nvidia, count: all, capabilities: [gpu] }] } } }
'@, $Utf8)
    Set-ExtraFile $CardFile $true
    Start-Again
    Write-Host 'OpenRegia can use the graphics card. Now turn it on in the control panel, under Integrations > Live video.'
  } else {
    Set-ExtraFile $CardFile $false
    Remove-Item $CardFile -ErrorAction SilentlyContinue
    Start-Again
    Write-Host 'The processor makes the videos again.'
  }
}

function Set-Small {
  if ($Argument -notin 'on', 'off') { Show-Usage; exit 1 }
  Assert-Docker
  if (-not (Test-Path $EnvFile)) { Stop-Script 'OpenRegia is not installed here: use .\openregia.ps1 install' }
  Set-Setting 'SMALL' $(if ($Argument -eq 'on') { '1' } else { '' })
  Start-Again; docker compose restart db; Start-Again # the database divides the memory when it starts
  if ($Argument -eq 'on') { Write-Host 'OpenRegia now keeps within a small server. What each feature costs is under System > Server status.' }
  else { Write-Host 'OpenRegia uses the memory it likes again.' }
}

function Update-Database { # openregia.sh knows how: it runs inside the helper of the updates, which has what it needs
  if ($Argument -notin '', 'update', 'back', 'forget') { Show-Usage; exit 1 }
  Assert-Docker
  if (-not (Test-Path $EnvFile)) { Stop-Script 'OpenRegia is not installed here: use .\openregia.ps1 install' }
  if (-not (Test-Path openregia.sh)) { Get-Release (Get-Setting 'OPENREGIA_VERSION') }
  $here = (Get-Location).Path -replace '\\', '/'
  $inside = '/run/desktop/mnt/host/' + $here.Substring(0, 1).ToLower() + $here.Substring(2)
  $v = Get-Setting 'OPENREGIA_VERSION'; if (-not $v) { $v = 'latest' }
  docker run --rm -it -v /var/run/docker.sock:/var/run/docker.sock -v "${here}:$inside" -w $inside -e OPENREGIA_YES --entrypoint bash "ghcr.io/branchscope/openregia:updater-$v" openregia.sh database $(if ($Argument) { $Argument })
  if ($LASTEXITCODE -ne 0) { exit 1 }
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
  docker compose --profile bots --profile http3 --profile updates down --remove-orphans
  Write-Host 'OpenRegia is stopped. Your data (music, settings, statistics) is still here.'
  if (Confirm-Choice 'Delete the data too? It cannot be recovered.' -Always) { docker compose --profile bots --profile http3 --profile updates down -v; Write-Host 'Data deleted.' }
}

switch ($Command) {
  'install' { Install-Radio }
  'check' { Show-Computer }
  'update' { Update-Radio }
  'start' { Assert-Docker; Start-Up; Show-Address }
  'stop' { Assert-Docker; docker compose stop }
  'restart' { # not the carrier, nginx and the bots, which keep listeners, lives and calls connected
    Assert-Docker
    $on = @(docker compose ps --services | Where-Object { $_ -notin 'carrier', 'nginx', 'http3', 'bots' })
    if ($on) { docker compose restart @on; Update-Front } else { Start-Up }
    Show-Address
  }
  'status' { Assert-Docker; docker compose ps }
  'logs' { Assert-Docker; docker compose logs -f --tail 100 }
  'backup' { Assert-Docker; Backup-Radio }
  'restore' { Restore-Radio }
  'recovery-code' { Assert-Docker; docker compose exec -T openregia openregia recovery-code }
  'reset-password' { if (-not $Argument) { Show-Usage; exit 1 }; Assert-Docker; docker compose exec openregia openregia reset-password $Argument }
  'bots' { Set-Bots }
  'http3' { Set-Http3 }
  'updates' { Set-Updates }
  'card' { Set-Card }
  'small' { Set-Small }
  'database' { Update-Database }
  'uninstall' { Uninstall-Radio }
  default { Show-Usage }
}
