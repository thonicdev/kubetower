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
#      the holder still running on the old file set aside; a person's text
#      file under a name KubeTower also uses is as it was, and an old
#      executable nothing runs is cleared;
#   3. runs it again with /D= the folder's short (8.3) name, where Windows
#      gives one: the same install, accepted (with -RequireShortName, a
#      volume that gives none is a failure, not a skip);
#   4. runs it with /D= a folder holding kubetower.exe beside another
#      product's uninstall.exe (the portable zip unpacked there): refused,
#      exit code 2, that uninstall.exe and the registry untouched;
#   5. runs it with the registry naming another folder (a moved profile, a
#      subst drive): refused alone, accepted with /OWNFOLDER, which the
#      console passes once it read the setup's own uninstaller there (#562);
#   5a. runs it with /OWNFOLDER and /D= a copy of the install folder, the
#      registered one still holding KubeTower: refused, exit code 2, the
#      install and the registry untouched;
#   5b. runs it with /D= a drive letter `subst` made for the install folder:
#      the same install, kept under the registry's name;
#   6. runs it with /D= a new folder while the holder still runs the old
#      file: the install moves, and the old folder, still holding what was
#      set aside, is named under the key (AsideIn, one value per folder);
#   7. holds the new install's executable too, then moves again: both old
#      folders are named; uninstalls silently while only an old folder's
#      executable runs: refused, exit code 2, nothing removed; then, once
#      nothing runs, the uninstall removes every folder and the key, but
#      for the folder that holds the person's file, left with it alone.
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

function Run-Setup-Own($setup, $folder) {
  $p = Start-Process -FilePath $setup -ArgumentList '/S', '/OWNFOLDER', ('/D=' + $folder) -Wait -PassThru
  return $p.ExitCode
}

# `kubetower mcp` from $path, kept running on its stdin, as an assistant does.
function Start-Holder($path) {
  $si = New-Object System.Diagnostics.ProcessStartInfo
  $si.FileName = $path
  $si.Arguments = 'mcp'
  $si.UseShellExecute = $false
  $si.RedirectStandardInput = $true
  $si.RedirectStandardOutput = $true
  $si.RedirectStandardError = $true
  return [System.Diagnostics.Process]::Start($si)
}

function Stop-Holder($h) {
  if ($h -and -not $h.HasExited) {
    $h.StandardInput.Close()
    if (-not $h.WaitForExit(10000)) { $h.Kill() }
  }
}

function Uninstall($folder) {
  $p = Start-Process -FilePath (Join-Path $folder 'uninstall.exe') -ArgumentList '/S', ('_?=' + $folder) -Wait -PassThru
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
$holder2 = $null
$other = $null
$moved = $null
$moved2 = $null
$copy = $null
try {
  Check ((Run-Setup $OldSetup $dir) -eq 0) "the old release installs into $dir"
  $oldVersion = Version-Of $exe
  Write-Host "     installed: $oldVersion"

  # The holder: `kubetower mcp` serves on stdin until it closes, from the
  # installed file, as an assistant runs it.
  $holder = Start-Holder $exe
  Start-Sleep -Seconds 2
  Check (-not $holder.HasExited) "kubetower mcp runs from the installed file (pid $($holder.Id))"
  $held = $false
  try { [System.IO.File]::Delete($exe) } catch { $held = $true }
  Check $held 'the installed kubetower.exe cannot be deleted while it runs'

  if (-not $SkipRepro) {
    $code = Run-Setup $OldSetup $dir
    Check ($code -eq 2) "the old setup, file held: exit code $code (2 is #465: nothing changed)"
  }

  # A person's own file under the first name an executable is set aside to,
  # and an old executable nothing runs under a later one.
  $notes = Join-Path $dir 'kubetower.exe.old'
  Set-Content -LiteralPath $notes -Value 'my notes' -NoNewline
  $unused = Join-Path $dir 'kubetower.exe.5.old'
  Copy-Item -LiteralPath $exe -Destination $unused

  $code = Run-Setup $NewSetup $dir
  Check ($code -eq 0) "the new setup, file held: exit code $code"
  Check ((Get-Content -LiteralPath $notes -Raw) -eq 'my notes') "a person's text file, kubetower.exe.old, is as it was"
  Check (-not (Test-Path $unused)) 'an old executable nothing runs, kubetower.exe.5.old, is cleared'
  $now = Version-Of $exe
  Check ($now -match [regex]::Escape($NewVersion)) "kubetower.exe is now the new build: $now"
  Check (-not $holder.HasExited) 'the holder still runs, on the file set aside'
  $aside = @(Get-ChildItem -LiteralPath $dir -Filter 'kubetower.exe*.old' | ForEach-Object { $_.Name } | Where-Object { $_ -ne 'kubetower.exe.old' })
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

  # 5. The registry names a folder that is not this one any more.
  $stale = Join-Path $env:TEMP ('KubeTower Update Test gone ' + [guid]::NewGuid().ToString('N').Substring(0, 8))
  Set-ItemProperty -Path $key -Name InstallLocation -Value $stale
  $code = Run-Setup $NewSetup $dir
  Check ($code -eq 2) "the new setup, registry naming another folder, without /OWNFOLDER: exit code $code (2: refused)"
  $code = Run-Setup-Own $NewSetup $dir
  Check ($code -eq 0) "the new setup, registry naming another folder, with /OWNFOLDER: exit code $code"
  $loc = (Get-ItemProperty $key).InstallLocation
  Check ($loc -eq $dir) "the registry names the install folder again: $loc"

  # 5a. A copy of the install folder, updated from its own console, while the
  # registered folder still holds KubeTower.
  $copy = Join-Path $env:LOCALAPPDATA ('KubeTower Update Test copy ' + [guid]::NewGuid().ToString('N').Substring(0, 8))
  Copy-Item -LiteralPath $dir -Destination $copy -Recurse
  $code = Run-Setup-Own $NewSetup $copy
  Check ($code -eq 2) "the new setup with /OWNFOLDER on a copy of the install: exit code $code (2: refused)"
  Check (Test-Path $exe) "kubetower.exe is still in $dir"
  Check (Test-Path (Join-Path $dir 'LICENSING.md')) "LICENSING.md is still in $dir"
  $loc = (Get-ItemProperty $key).InstallLocation
  Check ($loc -eq $dir) "the registry still names the install folder: $loc"
  Remove-Item -LiteralPath $copy -Recurse -Force -ErrorAction SilentlyContinue

  # 5b. The same folder through a drive letter `subst` made for it.
  $letter = 'KLMNOPQRSTUVWXYZ'.ToCharArray() | ForEach-Object { [string]$_ } | Where-Object { -not (Test-Path ($_ + ':\')) } | Select-Object -First 1
  if ($letter) {
    subst "${letter}:" $dir | Out-Null
    try {
      $code = Run-Setup $NewSetup ($letter + ':\')
      Check ($code -eq 0) "the new setup with /D= ${letter}:\, a subst of the install folder: exit code $code"
      $loc = (Get-ItemProperty $key).InstallLocation
      Check ($loc -eq $dir) "the registry still names the install folder, not the subst letter: $loc"
      Check (Test-Path $exe) "kubetower.exe is still in $dir"
      Check (-not (Test-Path (Join-Path $dir 'kubetower-same-folder.probe'))) 'no probe file is left'
    }
    finally { subst "${letter}:" /D | Out-Null }
  } else {
    Check $false 'a free drive letter for subst'
  }

  # 6. A move while the holder still runs the file set aside in $dir.
  $moved = Join-Path $env:LOCALAPPDATA ('KubeTower Update Test moved ' + [guid]::NewGuid().ToString('N').Substring(0, 8))
  $code = Run-Setup $NewSetup $moved
  Check ($code -eq 0) "the new setup with /D= a new folder: exit code $code"
  Check (Test-Path (Join-Path $moved 'kubetower.exe')) "kubetower.exe is in $moved"
  $loc = (Get-ItemProperty $key).InstallLocation
  Check ($loc -eq $moved) "the registry names the new folder: $loc"
  Check (-not (Test-Path $exe)) 'the old folder holds no kubetower.exe'
  $asideKey = Join-Path $key 'AsideIn'
  $aside = @((Get-Item -LiteralPath $asideKey -ErrorAction SilentlyContinue).Property)
  Check ($aside -contains $dir) "the old folder, still holding what was set aside, is named under the key: $($aside -join ', ')"

  # 7. The new install's executable held too, then a second move: both old
  # folders stay named.
  $holder2 = Start-Holder (Join-Path $moved 'kubetower.exe')
  Start-Sleep -Seconds 2
  $code = Run-Setup $NewSetup $moved
  Check ($code -eq 0) "the new setup over itself, file held: exit code $code"
  $moved2 = Join-Path $env:LOCALAPPDATA ('KubeTower Update Test moved again ' + [guid]::NewGuid().ToString('N').Substring(0, 8))
  $code = Run-Setup $NewSetup $moved2
  Check ($code -eq 0) "the new setup with /D= a third folder: exit code $code"
  $aside = @((Get-Item -LiteralPath $asideKey -ErrorAction SilentlyContinue).Property)
  Check (($aside -contains $dir) -and ($aside -contains $moved)) "both folders the moves left are named: $($aside -join ', ')"
  # Only the old folders' executables run, none of the install's own.
  $code = Uninstall $moved2
  Check ($code -eq 2) "the uninstall, executables set aside in old folders still running: exit code $code (2: refused)"
  Check (Test-Path (Join-Path $moved2 'kubetower.exe')) 'nothing was uninstalled'
  Check (Test-Path $key) 'the Apps & features entry is still there'
  Stop-Holder $holder2
  Start-Sleep -Seconds 1
  # One old folder's executable still runs.
  $code = Uninstall $moved2
  Check ($code -eq 2) "the uninstall, an executable set aside in the first folder still running: exit code $code (2: refused)"
  Check (Test-Path (Join-Path $moved2 'kubetower.exe')) 'nothing was uninstalled'
  Stop-Holder $holder
  Start-Sleep -Seconds 1
  $code = Uninstall $moved2
  Check ($code -eq 0) "the uninstall, nothing running: exit code $code"
  # Run with _?=, the uninstaller does not delete itself: it is all that is left.
  $left = @(Get-ChildItem -LiteralPath $moved2 -Force | ForEach-Object { $_.Name })
  Check (($left.Count -eq 1) -and ($left[0] -eq 'uninstall.exe')) "$moved2 holds only the uninstaller: $($left -join ', ')"
  $left = @(Get-ChildItem -LiteralPath $dir -Force | ForEach-Object { $_.Name })
  Check (($left.Count -eq 1) -and ($left[0] -eq 'kubetower.exe.old')) "$dir, the folder the first move left, holds only the person's file: $($left -join ', ')"
  Check ((Get-Content -LiteralPath $notes -Raw) -eq 'my notes') 'and that file is as it was'
  Check (-not (Test-Path $moved)) "$moved, the folder the second move left, is removed"
  Check (-not (Test-Path $key)) 'the Apps & features entry is removed'
}
finally {
  Stop-Holder $holder2
  Stop-Holder $holder
  $un = Join-Path $dir 'uninstall.exe'
  if (Test-Path $un) {
    Start-Process -FilePath $un -ArgumentList '/S', ('_?=' + $dir) -Wait | Out-Null
  }
  Remove-Item -LiteralPath $dir -Recurse -Force -ErrorAction SilentlyContinue
  if ($other) { Remove-Item -LiteralPath $other -Recurse -Force -ErrorAction SilentlyContinue }
  if ($moved) {
    if (Test-Path (Join-Path $moved 'uninstall.exe')) { Uninstall $moved | Out-Null }
    Remove-Item -LiteralPath $moved -Recurse -Force -ErrorAction SilentlyContinue
  }
  if ($copy) { Remove-Item -LiteralPath $copy -Recurse -Force -ErrorAction SilentlyContinue }
  if ($moved2) {
    if (Test-Path (Join-Path $moved2 'uninstall.exe')) { Uninstall $moved2 | Out-Null }
    Remove-Item -LiteralPath $moved2 -Recurse -Force -ErrorAction SilentlyContinue
  }
  Remove-Item -Path $key -Recurse -Force -ErrorAction SilentlyContinue
}

if ($failed -gt 0) { Write-Host "$failed check(s) failed"; exit 1 }
Write-Host 'every check passed'
