param([Parameter(Mandatory)][string]$Server, [Parameter(Mandatory)][string]$Key, [ValidateRange(1,200)][int]$Keep = 2)
$ErrorActionPreference = 'Stop'
$dir = Join-Path $HOME 'mc-backups'
New-Item -ItemType Directory -Force "$dir\sets", "$dir\extras" | Out-Null
$warn = Join-Path ([Environment]::GetFolderPath('Desktop')) 'MC-BACKUP-WARNING.txt'
function Log($m) { "$(Get-Date -Format s) $m" | Add-Content "$dir\log.txt" }
$mutex = New-Object Threading.Mutex($false, 'mcpanel-pc-backup')
if (-not $mutex.WaitOne(0)) { exit }
try {
  $opts = @('-i', $Key, '-o', 'BatchMode=yes', '-o', 'ConnectTimeout=20', '-o', 'ServerAliveInterval=30')
  $latest = ssh @opts $Server 'cat mc-backups/latest.txt'
  if ($LASTEXITCODE -ne 0 -or $latest -notmatch '^\d{8}-\d{6}$') { throw 'could not connect or no backup on the server' }
  if (Test-Path "$dir\sets\$latest\manifest.txt") { $done = $true } else { $done = $false }
  if (-not $done) {
    $manifest = @(ssh @opts $Server "cat mc-backups/sets/$latest/manifest.txt")
    if ($LASTEXITCODE -ne 0 -or $manifest.Count -ne 3) { throw 'bad manifest' }
    foreach ($line in $manifest) {
      $hash, $rel = $line -split ' ', 2
      if ($rel -notmatch '^(sets/\d{8}-\d{6}/(core|regions)|extras/extras-[0-9a-f]{16})\.tar\.gz$') { throw "unexpected file $rel" }
      $local = Join-Path $dir $rel.Replace('/', '\')
      if ((Test-Path $local) -and (Get-FileHash $local).Hash -eq $hash) { continue }
      New-Item -ItemType Directory -Force (Split-Path $local) | Out-Null
      scp @opts "${Server}:mc-backups/$rel" "$local.part"
      if ($LASTEXITCODE -ne 0 -or (Get-FileHash "$local.part").Hash -ne $hash) { throw "download failed: $rel" }
      Move-Item -Force "$local.part" $local
    }
    $manifest | Set-Content "$dir\sets\$latest\manifest.txt"
    Log "downloaded $latest"
    $complete = @(Get-ChildItem "$dir\sets" -Directory | Where-Object { Test-Path "$($_.FullName)\manifest.txt" } | Sort-Object Name -Descending)
    $keep = @($complete | Select-Object -First $Keep)
    Get-ChildItem "$dir\sets" -Directory | Where-Object { $keep.Name -notcontains $_.Name } | Remove-Item -Recurse -Force
    $used = $keep | ForEach-Object { Get-Content "$($_.FullName)\manifest.txt" } | ForEach-Object { Split-Path ($_ -split ' ', 2)[1] -Leaf }
    Get-ChildItem "$dir\extras" -File | Where-Object { $used -notcontains $_.Name } | Remove-Item -Force
  }
  $age = (Get-Date) - [datetime]::ParseExact($latest, 'yyyyMMdd-HHmmss', $null)
  if ($age.TotalDays -gt 3) { "The newest server backup is from $latest. Check the server." | Set-Content $warn }
  else { Remove-Item $warn -ErrorAction SilentlyContinue }
} catch {
  Log "ERROR $_"
  $last = Get-ChildItem "$dir\sets\*\manifest.txt" | Sort-Object LastWriteTime | Select-Object -Last 1
  if (-not $last -or ((Get-Date) - $last.LastWriteTime).TotalDays -gt 3) { "No PC backup for 3 days or more. See $dir\log.txt" | Set-Content $warn }
  exit 1
}
