# The console's Windows update, replayed on a real Windows (#465).
#
# A KubeTower 0.6.x hands its update to a hidden PowerShell that waits for the
# console to exit, then runs the new setup silently into the folder it ran
# from:  Start-Process <setup> -ArgumentList '/S','/D=<folder>' -Wait
# (internal/updater, setupScript). That command line is fixed in every build
# already shipped, so the new setup is what has to succeed under it.
#
# This script installs an old release, keeps its kubetower.exe held by a
# `kubetower mcp` (what an assistant keeps running), then:
#   1. runs the old release's own setup the same way: the failure #465 saw,
#      exit code 2 and nothing changed (skipped with -SkipRepro);
#   2. runs the new setup the same way: exit code 0, the new version in place,
#      the holder still running on the old file set aside;
#   3. runs it again with /D= the folder's short (8.3) name, where Windows
#      gives one: the same install, accepted (with -RequireShortName, a
#      volume that gives none is a failure, not a skip);
#   4. runs it with /D= a folder holding kubetower.exe beside another
#      product's uninstall.exe (the portable zip unpacked there): refused,
#      exit code 2, that uninstall.exe and the registry untouched.
#
# It installs KubeTower for the current user (HKCU, Start-menu shortcut): run
# it on a CI runner or in Windows Sandbox, never on a machine whose KubeTower
# matters. It refuses to run where KubeTower is already installed.
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File test-update.ps1 `
#     -OldSetup kubetower-0.6.1-setup.exe -NewSetup kubetower-setup.exe -NewVersion 0.0.0-ci.123
#
# Where GITHUB_STEP_SUMMARY is set (a CI step), each check is also written
# there.

param(
  [Parameter(Mandatory = $true)][string]$OldSetup,
  [Parameter(Mandatory = $true)][string]$NewSetup,
  [Parameter(Mandatory = $true)][string]$NewVersion,
  [switch]$SkipRepro,
  [switch]$RequireShortName
)

$ErrorActionPreference = 'Stop'
$failed = 0
function Check($ok, $what) {
  if ($ok) { $line = "ok   $what" } else { $line = "FAIL $what"; $script:failed++ }
  Write-Host $line
  if ($env:GITHUB_STEP_SUMMARY) { Add-Content -LiteralPath $env:GITHUB_STEP_SUMMARY -Value ("    " + $line) }
}
if ($env:GITHUB_STEP_SUMMARY) { Add-Content -LiteralPath $env:GITHUB_STEP_SUMMARY -Value "### The Windows update, replayed`n" }

$key = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\KubeTower'
if (Test-Path $key) {
  throw "KubeTower is installed for this user ($((Get-ItemProperty $key).InstallLocation)): run this on a runner or in Windows Sandbox"
}

$OldSetup = (Resolve-Path $OldSetup).Path
$NewSetup = (Resolve-Path $NewSetup).Path
# A long name with a space, so Windows gives the folder a distinct short name.
$dir = Join-Path $env:LOCALAPPDATA ('KubeTower Update Test ' + [guid]::NewGuid().ToString('N').Substring(0, 8))
$exe = Join-Path $dir 'kubetower.exe'

# Exactly what 0.6.x's helper runs.
function Run-Setup($setup, $folder) {
  $p = Start-Process -FilePath $setup -ArgumentList '/S', ('/D=' + $folder) -Wait -PassThru
  return $p.ExitCode
}

function Version-Of($path) {
  $out = Join-Path $env:TEMP ('kt-version-' + [guid]::NewGuid().ToString('N') + '.txt')
  Start-Process -FilePath $path -ArgumentList '--version' -RedirectStandardOutput $out -Wait -NoNewWindow | Out-Null
  $v = (Get-Content -Raw $out).Trim()
  Remove-Item $out -Force
  return $v
}

$holder = $null
$other = $null
try {
  Check ((Run-Setup $OldSetup $dir) -eq 0) "the old release installs into $dir"
  $oldVersion = Version-Of $exe
  Write-Host "     installed: $oldVersion"

  # The holder: `kubetower mcp` serves on stdin until it closes, from the
  # installed file, as an assistant runs it.
  $si = New-Object System.Diagnostics.ProcessStartInfo
  $si.FileName = $exe
  $si.Arguments = 'mcp'
  $si.UseShellExecute = $false
  $si.RedirectStandardInput = $true
  $si.RedirectStandardOutput = $true
  $si.RedirectStandardError = $true
  $holder = [System.Diagnostics.Process]::Start($si)
  Start-Sleep -Seconds 2
  Check (-not $holder.HasExited) "kubetower mcp runs from the installed file (pid $($holder.Id))"
  $held = $false
  try { [System.IO.File]::Delete($exe) } catch { $held = $true }
  Check $held 'the installed kubetower.exe cannot be deleted while it runs'

  if (-not $SkipRepro) {
    $code = Run-Setup $OldSetup $dir
    Check ($code -eq 2) "the old setup, file held: exit code $code (2 is #465: nothing changed)"
  }

  $code = Run-Setup $NewSetup $dir
  Check ($code -eq 0) "the new setup, file held: exit code $code"
  $now = Version-Of $exe
  Check ($now -match [regex]::Escape($NewVersion)) "kubetower.exe is now the new build: $now"
  Check (-not $holder.HasExited) 'the holder still runs, on the file set aside'
  $aside = @(Get-ChildItem -LiteralPath $dir -Filter 'kubetower.exe*.old' | ForEach-Object { $_.Name })
  Check ($aside.Count -ge 1) "the held file was set aside: $($aside -join ', ')"
  $loc = (Get-ItemProperty $key).InstallLocation
  Check ($loc -eq $dir) "the registry names the folder: $loc"

  $short = (New-Object -ComObject Scripting.FileSystemObject).GetFolder($dir).ShortPath
  if ($short -and $short -ne $dir) {
    $code = Run-Setup $NewSetup $short
    Check ($code -eq 0) "the new setup with /D=$short (short name): exit code $code"
  } elseif ($RequireShortName) {
    Check $false "a short (8.3) name for $dir, which -RequireShortName asks for: this volume gives none"
  } else {
    Write-Host "skip no short name on this volume, the folder's spelling case is not tested"
  }

  $other = Join-Path $env:TEMP ('KubeTower Update Test other ' + [guid]::NewGuid().ToString('N').Substring(0, 8))
  New-Item -ItemType Directory -Path $other | Out-Null
  Copy-Item -LiteralPath (Join-Path $dir 'kubetower.exe') -Destination $other
  $theirs = Join-Path $other 'uninstall.exe'
  Set-Content -LiteralPath $theirs -Value 'another product' -NoNewline
  $code = Run-Setup $NewSetup $other
  Check ($code -eq 2) "the new setup with /D= a folder beside another product's uninstall.exe: exit code $code (2: refused)"
  Check ((Get-Content -LiteralPath $theirs -Raw) -eq 'another product') "that product's uninstall.exe is untouched"
  $loc = (Get-ItemProperty $key).InstallLocation
  Check (($loc -eq $dir) -or ($loc -eq $short)) "the registry still names the install folder: $loc"
}
finally {
  if ($holder -and -not $holder.HasExited) {
    $holder.StandardInput.Close()
    if (-not $holder.WaitForExit(10000)) { $holder.Kill() }
  }
  $un = Join-Path $dir 'uninstall.exe'
  if (Test-Path $un) {
    Start-Process -FilePath $un -ArgumentList '/S', ('_?=' + $dir) -Wait | Out-Null
  }
  Remove-Item -LiteralPath $dir -Recurse -Force -ErrorAction SilentlyContinue
  if ($other) { Remove-Item -LiteralPath $other -Recurse -Force -ErrorAction SilentlyContinue }
  Remove-Item -Path $key -Recurse -Force -ErrorAction SilentlyContinue
}

if ($failed -gt 0) { Write-Host "$failed check(s) failed"; exit 1 }
Write-Host 'every check passed'
