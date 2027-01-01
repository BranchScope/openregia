# What linux.sh does, for the script of Windows: powershell -ExecutionPolicy Bypass -File backend\livetest\install\windows.ps1
# The real Docker is out of reach: nothing in PATH leads to it, and a function has its name.
param($Script = (Resolve-Path "$PSScriptRoot\..\..\..\openregia.ps1").Path)
$env:PATH = "$env:SystemRoot\System32"; $env:DOCKER_HOST = 'tcp://127.0.0.1:1'; $env:OPENREGIA_YES = '1'
if (Get-Command docker -ErrorAction SilentlyContinue) { 'docker can be reached: stopping'; exit 2 }
function global:docker {
  $a = $args -join ' '; $global:log += $a; $global:LASTEXITCODE = 0
  foreach ($k in $global:fail.Keys) { if ($a -like $k) { if ($global:fail[$k] -eq 'throw') { throw 'interrupted' }; $global:LASTEXITCODE = 1; return } }
  switch -Wildcard ($a) {
    'compose ps -q --status running openregia' { 'abc' }
    'compose ps -aq' { 'abc' }
    'compose ps --services' { 'nginx', 'carrier', 'openregia', 'postgres' }
    'inspect -f {{.Image}}*' { 'sha256:old ghcr.io/branchscope/openregia:latest' }
    'inspect -f {{index*' { $global:other }
    'ps -aq --filter label*' { if ($global:other) { 'abc' } }
    'volume ls*' { $global:volume }
    'compose stop openregia' { $global:radio = 'off' }
    'compose up*' { $global:radio = 'on' }
    'compose exec -T openregia openregia backup*' { 'saved openregia-data-2027-01-01_00-00-00.tar.gz' }
  }
}
function global:Invoke-WebRequest { param($Uri, $OutFile, [switch]$UseBasicParsing, $TimeoutSec)
  if ($Uri -like "*cdn-cgi*") { return @{ Content = "fl=1`nip=203.0.113.7`n"; Headers = @{ Date = [DateTime]::UtcNow.AddMinutes($global:late).ToString("r") } } }; if (-not $OutFile) { return @{ Headers = @{} } }
  if ($Uri -like '*.sigstore.json') { throw 'no' }; Copy-Item "$env:TEMP\ags-new.zip" $OutFile }
function global:Invoke-RestMethod { @{ setup_done = $true } }
# The computer: all free, and the domain leads here.
function global:netsh { }
function global:Get-NetTCPConnection { param($State, $LocalPort, $ErrorAction) if ($global:busy -contains $LocalPort) { @{ OwningProcess = $PID } } }
function global:Get-NetIPAddress { param($AddressFamily, $ErrorAction) @{ IPAddress = $global:mine } }
function global:Resolve-DnsName { param($Name, $Type, [switch]$DnsOnly, $ErrorAction) if ($Type -eq "A") { @{ Type = "A"; IPAddress = $global:leads } } }
$global:busy = @(); $global:mine = "203.0.113.7"; $global:leads = "203.0.113.7"; $global:late = 0
$n = "$env:TEMP\ags-n"; Remove-Item -Recurse -Force $n, "$env:TEMP\ags-new.zip" -ErrorAction SilentlyContinue
New-Item -ItemType Directory "$n\o\nginx" | Out-Null; foreach ($f in 'docker-compose.yml', '.env.example', 'nginx\nginx.conf', 'openregia.sh') { Set-Content "$n\o\$f" '# NEW' }; Copy-Item $Script "$n\o\openregia.ps1"
Compress-Archive "$n\o" "$env:TEMP\ags-new.zip"
$bad = 0
function Try-It($name, $fail, $other, $volume, [hashtable]$what, $check, [switch]$NoEnv, [scriptblock]$Before) {
  $d = "$env:TEMP\ags radio"; Set-Location $env:TEMP; Remove-Item -Recurse -Force $d -ErrorAction SilentlyContinue; New-Item -ItemType Directory "$d\nginx" | Out-Null; Set-Location $d
  foreach ($f in 'docker-compose.yml', '.env.example', 'nginx\nginx.conf') { Set-Content $f '# old' }; if (-not $NoEnv) { Set-Content .env "POSTGRES_PASSWORD=secret`nOPENREGIA_VERSION=latest`nHTTP_PORT=8080" }; Set-Content b.tar.gz b
  if ($Before) { & $Before }
  Copy-Item $Script openregia.ps1; $global:log = @(); $global:fail = $fail; $global:other = $other; $global:volume = $volume; $global:radio = 'on'
  $o = try { & "$d\openregia.ps1" @what *>&1 | Out-String } catch { "$_" }
  if (& $check $o) { "  ok   $name" } else { $script:bad++; "  FAIL $name"; ($o.Trim() -split "`n")[-1] }
}
$same = { (Get-Content docker-compose.yml) -eq '# old' -and (Get-Content nginx\nginx.conf) -eq '# old' -and (Get-Content .env)[0] -eq 'POSTGRES_PASSWORD=secret' -and ($global:log -like 'tag sha256:old*') }
Try-It 'restore: interrupted at the question, the station is on again' @{ 'compose run*' = 'throw' } $null $null @{ Command = 'restore'; Argument = 'b.tar.gz' } { $global:radio -eq 'on' -and $global:log -contains 'compose stop openregia' }
Try-It 'restore: it fails, the station is on again' @{ 'compose run*' = 1 } $null $null @{ Command = 'restore'; Argument = 'b.tar.gz' } { $global:radio -eq 'on' -and $args[0] -match 'restore failed' }
Try-It 'update: interrupted while it downloads, the files are those of before' @{ 'compose pull*' = 'throw' } $null $null @{ Command = 'update'; Unsigned = $true } $same
Try-It 'update: the disk is full' @{ 'compose pull*' = 1 } $null $null @{ Command = 'update'; Unsigned = $true } { (& $same) -and $args[0] -notmatch 'Sigstore' }
Try-It 'update: all well' @{} $null $null @{ Command = 'update'; Unsigned = $true } { (Get-Content docker-compose.yml) -eq '# NEW' -and $args[0] -match 'is running' }
Try-It 'install: another one is here' @{} 'C:\Radio' 'openregia_db' @{ Command = 'install'; Unsigned = $true } { -not ($global:log -like 'compose up*') -and $args[0] -match 'C:\\Radio' } -NoEnv
Try-It 'install: data without its .env' @{} $null 'openregia_db' @{ Command = 'install'; Unsigned = $true } { -not ($global:log -like 'compose up*') -and $args[0] -match '\.env' } -NoEnv
Try-It 'install: the first time' @{} $null $null @{ Command = 'install'; Unsigned = $true } { $global:log -like 'compose up*' -and (Get-Content .env) -like 'POSTGRES_PASSWORD=*' } -NoEnv
Try-It 'restart: who listens stays connected' @{} $null $null @{ Command = 'restart' } { ($global:log -like 'compose restart*') -eq 'compose restart openregia postgres' -and @($global:log -like 'compose restart*').Count -eq 1 }
$card = { (Test-Path docker-compose.card.yml) -and [bool](@(Get-Content .env) -like 'COMPOSE_FILE=*docker-compose.card.yml') }
Try-It 'card on: one more Compose file, and the others stay' @{} $null $null @{ Command = 'card'; Argument = 'on' } { (& $card) -and (Get-Content .env) -contains 'COMPOSE_FILE=docker-compose.yml;docker-compose.card.yml' -and $global:radio -eq 'on' -and $args[0] -match 'can use the graphics card' }
Try-It 'card on: there is none, and nothing has changed' @{ 'run --rm --gpus*' = 1 } $null $null @{ Command = 'card'; Argument = 'on' } { -not (& $card) -and -not ($global:log -like 'compose up*') -and $args[0] -match 'nothing was changed' }
$with = { Set-Content docker-compose.card.yml 'services: {}'; Add-Content .env "COMPOSE_PATH_SEPARATOR=;`nCOMPOSE_FILE=docker-compose.yml;docker-compose.card.yml" }
Try-It 'card off: everything as it was' @{} $null $null @{ Command = 'card'; Argument = 'off' } { -not (Test-Path docker-compose.card.yml) -and -not (@(Get-Content .env) -like 'COMPOSE_FILE=*') -and $global:radio -eq 'on' } -Before $with
Try-It 'start: the card is gone, and it goes on without it' @{ 'compose up*' = 1; 'run --rm --gpus*' = 1 } $null $null @{ Command = 'start' } { -not (Test-Path docker-compose.card.yml) -and -not (@(Get-Content .env) -like 'COMPOSE_FILE=*') -and @($global:log -like 'compose up*').Count -eq 2 -and $args[0] -match 'going on without it' } -Before $with
Try-It 'start: it fails for another reason, and the card stays' @{ 'compose up*' = 1 } $null $null @{ Command = 'start' } { (& $card) -and @($global:log -like 'compose up*').Count -eq 1 } -Before $with
Try-It 'small on' @{} $null $null @{ Command = 'small'; Argument = 'on' } { (Get-Content .env) -contains 'SMALL=1' -and $global:log -contains 'compose restart db' -and $global:radio -eq 'on' }
$still = { -not (Test-Path .env) -and (Get-Content docker-compose.yml) -eq "# old" -and -not ($global:log -notmatch "^(info|ps) ?") }
Try-It 'check: all well, and nothing has changed' @{} $null $null @{ Command = 'check'; Domain = 'radio.example.com' } { (& $still) -and $args[0] -match 'Free ports: 80 443 8000 8001 2022' -and $args[0] -match 'leads here' -and $args[0] -match 'can be installed\.' } -NoEnv
$global:mine = '192.168.1.20'; $global:leads = '203.0.113.99'; $global:late = 60
Try-It 'check: behind a router, the domain elsewhere, the clock late' @{} $null $null @{ Command = 'check'; Domain = 'radio.example.com' } { $args[0] -match 'behind a router' -and $args[0] -match 'leads to 203\.0\.113\.99, and this computer is 203\.0\.113\.7' -and $args[0] -match 'clock is wrong by 3[56]\d\d' } -NoEnv
$global:busy = @(80, 2022)
Try-It 'install: two ports are taken, and it stops before changing anything' @{} $null $null @{ Command = 'install'; Unsigned = $true } { (& $still) -and ($said = $args[0] -replace "\r?\n") -match 'Port 80 is used by' -and $said -match 'SFTP_PORT = 3022' -and $args[0] -match 'Nothing was changed' } -NoEnv
Try-It 'install: Docker is off' @{ info = 1 } $null $null @{ Command = 'install'; Unsigned = $true } { (& $still) -and $args[0] -match 'open Docker Desktop' } -NoEnv
Try-It 'install: without looking' @{} $null $null @{ Command = 'install'; Unsigned = $true; NoCheck = $true } { $global:log -like 'compose up*' -and $args[0] -notmatch 'Looking at' } -NoEnv
"--- $bad failed"
Set-Location $env:TEMP; Remove-Item -Recurse -Force "$env:TEMP\ags radio", $n, "$env:TEMP\ags-new.zip"
exit $bad
