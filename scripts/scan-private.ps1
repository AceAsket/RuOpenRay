$ErrorActionPreference = 'Stop'

$repoRoot = (& git rev-parse --show-toplevel 2>$null)
if ($LASTEXITCODE -ne 0 -or -not $repoRoot) {
  Write-Error "Unable to determine Git repository root."
  exit 1
}
$repoRoot = $repoRoot.Trim()

$gitUserName = (& git -C $repoRoot config --get user.name 2>$null)
$gitUserEmail = (& git -C $repoRoot config --get user.email 2>$null)
if ($gitUserName -ne 'AceAsket' -or $gitUserEmail -notmatch '(?i)^(?:\d+\+)?aceasket@users\.noreply\.github\.com$') {
  Write-Error "Unexpected Git identity ($gitUserName <$gitUserEmail>). Configure local repo user.name='AceAsket' and user.email='AceAsket@users.noreply.github.com'."
  exit 1
}

$checks = @(
  [pscustomobject]@{
    Name = 'proxy share link'
    Pattern = '(?i)\b(?:vless|vmess|trojan|ss)://(?<value>[^\s"''<>]+)'
    ValueGroup = 'value'
    # Reserved example names and documentation-only IP ranges are test fixtures.
    Allow = '(?i)^\.\.\.$|^[^/?#\\]*@(?:(?:[a-z0-9-]+\.)*example(?:\.(?:com|net|org|test))?|localhost|127\.0\.0\.1|(?:192\.0\.2|198\.51\.100|203\.0\.113)\.\d{1,3}|\[2001:db8:[a-f0-9:]*\])(?::\d+)?(?:[/?#\\]|$)'
  },
  [pscustomobject]@{
    Name = 'AmneziaWG private key'
    Pattern = '(?im)^\s*PrivateKey\s*=\s*(?<value>[A-Za-z0-9+/]{40,}={0,2})\s*$'
    ValueGroup = 'value'
    Allow = ''
  },
  [pscustomobject]@{
    Name = 'AmneziaWG preshared key'
    Pattern = '(?im)^\s*PresharedKey\s*=\s*(?<value>[A-Za-z0-9+/]{40,}={0,2})\s*$'
    ValueGroup = 'value'
    Allow = ''
  },
  [pscustomobject]@{
    Name = 'private tunnel endpoint'
    Pattern = '(?im)^\s*Endpoint\s*=\s*(?<value>(?:\[[0-9a-fA-F:]+\]|[A-Za-z0-9.-]+):\d+)\s*$'
    ValueGroup = 'value'
    Allow = '(?i)^(?:[a-z0-9-]+\.)*example(?:\.(?:com|net|org))?:\d+$|^localhost:\d+$|^127\.0\.0\.1:\d+$|^\[(?:2001:db8:[a-f0-9:]*|::1)\]:\d+$'
  }
)

if ($env:RUOPENRAY_PRIVATE_PATTERNS) {
  $extraPatterns = $env:RUOPENRAY_PRIVATE_PATTERNS -split "[\r\n,;]+" | ForEach-Object { $_.Trim() } | Where-Object { $_ }
  foreach ($extra in $extraPatterns) {
    $checks += [pscustomobject]@{
      Name = 'custom private pattern'
      Pattern = $extra
      ValueGroup = ''
      Allow = ''
    }
  }
}

$tracked = & git -C $repoRoot -c core.quotepath=false ls-files
if ($LASTEXITCODE -ne 0) {
  Write-Error "git ls-files failed with exit code $LASTEXITCODE"
  exit 1
}
$untracked = & git -C $repoRoot -c core.quotepath=false ls-files --others --exclude-standard
if ($LASTEXITCODE -ne 0) {
  Write-Error "git ls-files --others failed with exit code $LASTEXITCODE"
  exit 1
}

$files = @($tracked) + @($untracked) |
  Where-Object { $_ -and $_ -ne 'scripts/scan-private.ps1' } |
  Sort-Object -Unique

$hits = @()
foreach ($relative in $files) {
  $fullPath = Join-Path $repoRoot $relative
  if (-not (Test-Path -LiteralPath $fullPath)) { continue }
  $item = Get-Item -LiteralPath $fullPath -Force -ErrorAction SilentlyContinue
  if ($null -eq $item -or $item.PSIsContainer) { continue }
  $text = Get-Content -Raw -LiteralPath $fullPath -Force -ErrorAction SilentlyContinue
  if ($null -eq $text) { continue }
  foreach ($check in $checks) {
    foreach ($match in [regex]::Matches($text, $check.Pattern)) {
      $value = if ($check.ValueGroup) { $match.Groups[$check.ValueGroup].Value } else { $match.Value }
      if ($check.Allow -and $value -match $check.Allow) { continue }
      $hits += [pscustomobject]@{ file = $relative; check = $check.Name }
    }
  }
}

if ($hits.Count) {
  $hits | Format-Table -AutoSize
  Write-Error "Private server material found in files that Git can see. Move it to .private/, .tmp-xray-tests/, data/, or another ignored path."
  exit 1
}

Write-Host "No private server material found in Git-visible files." -ForegroundColor Green
