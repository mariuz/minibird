# Installs minibird, Firebird SQL as a single executable, on Windows.
#
#   irm https://raw.githubusercontent.com/mariuz/minibird/main/install.ps1 | iex
#
# Environment:
#   MINIBIRD_VERSION      release to install, e.g. v0.3.0 (default: the latest)
#   MINIBIRD_INSTALL_DIR  where to put minibird.exe
#                         (default: %LOCALAPPDATA%\Programs\minibird)
#
# Downloads minibird-windows-x64.exe, checks it against the release's
# SHA256SUMS, installs it as minibird.exe and adds the folder to your user
# PATH. Later updates: "minibird update".

$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue' # much faster Invoke-WebRequest

$repo = 'mariuz/minibird'
$asset = 'minibird-windows-x64.exe'
$version = if ($env:MINIBIRD_VERSION) { $env:MINIBIRD_VERSION } else { 'latest' }
$dir = if ($env:MINIBIRD_INSTALL_DIR) { $env:MINIBIRD_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'Programs\minibird' }
$releases = if ($env:MINIBIRD_RELEASES_URL) { $env:MINIBIRD_RELEASES_URL.TrimEnd('/') } else { "https://github.com/$repo/releases" }

$cpu = $env:PROCESSOR_ARCHITECTURE
if ($env:PROCESSOR_ARCHITEW6432) { $cpu = $env:PROCESSOR_ARCHITEW6432 }
if ($cpu -eq 'ARM64') {
  Write-Host 'Windows on arm64: installing the x64 build, which Windows runs under emulation.'
} elseif ($cpu -ne 'AMD64') {
  throw "minibird install: unsupported CPU $cpu (there is only an x64 build)"
}

if ($version -eq 'latest') {
  $base = "$releases/latest/download"
} else {
  if (-not $version.StartsWith('v')) { $version = "v$version" }
  $base = "$releases/download/$version"
}

[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
$tmp = Join-Path ([IO.Path]::GetTempPath()) ("minibird-" + [Guid]::NewGuid())
New-Item -ItemType Directory -Path $tmp | Out-Null
try {
  $file = Join-Path $tmp $asset
  Write-Host "Downloading $asset ($version)"
  Invoke-WebRequest -UseBasicParsing -Uri "$base/$asset" -OutFile $file

  $sums = Join-Path $tmp 'SHA256SUMS'
  $haveSums = $true
  try {
    Invoke-WebRequest -UseBasicParsing -Uri "$base/SHA256SUMS" -OutFile $sums
  } catch {
    $haveSums = $false
  }
  if ($haveSums) {
    $want = $null
    foreach ($line in Get-Content $sums) {
      $f = $line -split '\s+'
      if ($f.Count -ge 2 -and $f[1].TrimStart('*') -eq $asset) { $want = $f[0].ToLower() }
    }
    if (-not $want) { throw "minibird install: SHA256SUMS has no $asset" }
    $got = (Get-FileHash -Algorithm SHA256 $file).Hash.ToLower()
    if ($got -ne $want) { throw "minibird install: checksum mismatch for ${asset}: got $got, want $want" }
    Write-Host 'Checksum OK'
  } else {
    Write-Host 'Warning: the release has no SHA256SUMS: checksum not checked'
  }

  & $file version | Out-Null
  if ($LASTEXITCODE -ne 0) { throw 'minibird install: the downloaded binary does not run on this system' }

  New-Item -ItemType Directory -Force -Path $dir | Out-Null
  $target = Join-Path $dir 'minibird.exe'
  # A running minibird.exe can be renamed but not overwritten.
  if (Test-Path $target) {
    $old = "$target.old"
    Remove-Item -Force -ErrorAction SilentlyContinue $old
    Move-Item -Force $target $old
  }
  Move-Item -Force $file $target
  Write-Host "Installed $(& $target version) as $target"

  $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
  $parts = @()
  if ($userPath) { $parts = $userPath -split ';' | Where-Object { $_ } }
  if ($parts -notcontains $dir) {
    [Environment]::SetEnvironmentVariable('Path', (($parts + $dir) -join ';'), 'User')
    $env:Path = "$env:Path;$dir"
    Write-Host "Added $dir to your user PATH (new terminals see it)."
  }
} finally {
  Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $tmp
}
