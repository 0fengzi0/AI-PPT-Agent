param()

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version 2.0
$projectRoot = Split-Path $PSScriptRoot -Parent
$generator = Join-Path $PSScriptRoot 'next-build-version.ps1'
$testRoot = Join-Path $projectRoot ('.local/build-version-tests/' + [Guid]::NewGuid().ToString('N'))
[IO.Directory]::CreateDirectory($testRoot) | Out-Null
Write-Host "Isolated test data (retained): $testRoot"
$at = [DateTimeOffset]::Parse('2026-12-10T09:24:00Z')
$passed = 0
$failures = @()

function Assert-Equal($Actual, $Expected, [string]$Message) {
    if ($Actual -cne $Expected) { throw "${Message}: expected [$Expected], got [$Actual]" }
}
function Assert-Fails([scriptblock]$Action, [string]$Pattern) {
    $caught = $null
    try { & $Action | Out-Null } catch { $caught = $_ }
    if ($null -eq $caught -or $caught.Exception.Message -notmatch $Pattern) {
        throw "Expected failure matching [$Pattern], got [$caught]"
    }
}
function Pass([string]$Name) { $script:passed++; Write-Host "PASS $Name" }
function Test-Case([string]$Name, [scriptblock]$Action) {
    try { & $Action; Pass $Name } catch {
        $script:failures += "${Name}: $($_.Exception.Message)"
        Write-Host "FAIL ${Name}: $($_.Exception.Message)"
    }
}

Test-Case 'fixed Beijing time, increment and minute reset' {
$state = Join-Path $testRoot 'fixed.json'
Assert-Equal (& $generator -StatePath $state -At $at) 'V261210_172401' 'First Beijing version'
Assert-Equal (& $generator -StatePath $state -At $at) 'V261210_172402' 'Second Beijing version'
Assert-Equal (& $generator -StatePath $state -At $at.AddMinutes(1)) 'V261210_172501' 'Next minute'
Assert-Equal (& $generator -StatePath $state -At $at) 'V261210_172403' 'Returning to an earlier minute'
}

Test-Case '99 succeeds; 100 fails without overwriting state' {
$boundary = Join-Path $testRoot 'boundary.json'
for ($serial = 1; $serial -le 99; $serial++) {
    Assert-Equal (& $generator -StatePath $boundary -At $at) ('V261210_1724{0:D2}' -f $serial) 'Boundary sequence'
}
$before = [Convert]::ToBase64String([IO.File]::ReadAllBytes($boundary))
Assert-Fails { & $generator -StatePath $boundary -At $at } 'serial exhausted'
Assert-Equal ([Convert]::ToBase64String([IO.File]::ReadAllBytes($boundary))) $before 'Exhausted state unchanged'
Assert-Equal (& $generator -StatePath $boundary -At $at.AddMinutes(1)) 'V261210_172501' 'Minute after exhaustion'
}

Test-Case 'invalid JSON and invalid counter preserved byte for byte' {
$corrupt = Join-Path $testRoot 'corrupt.json'
foreach ($invalid in @('{broken', '{"schemaVersion":1,"timeZone":"Asia/Shanghai","minutes":{"20261210_1724":100}}')) {
    [IO.File]::WriteAllText($corrupt, $invalid)
    $before = [Convert]::ToBase64String([IO.File]::ReadAllBytes($corrupt))
    Assert-Fails { & $generator -StatePath $corrupt -At $at } 'corrupt or unsupported'
    Assert-Equal ([Convert]::ToBase64String([IO.File]::ReadAllBytes($corrupt))) $before 'Corrupt state unchanged'
}
}

# Start independent OS processes against the same state; no jobs/runspaces sharing a mutex owner.
Test-Case 'eight independent processes allocate unique consecutive versions' {
$engine = (Get-Process -Id $PID).Path
$concurrent = Join-Path $testRoot 'concurrent.json'
$children = @()
try {
    for ($index = 0; $index -lt 8; $index++) {
        $command = "& '$($generator.Replace("'", "''"))' -StatePath '$($concurrent.Replace("'", "''"))' -At '2026-12-10T09:24:00Z'"
        $info = [Diagnostics.ProcessStartInfo]::new()
        $info.FileName = $engine
        $info.Arguments = '-NoProfile -NonInteractive -EncodedCommand ' + [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($command))
        $info.UseShellExecute = $false
        $info.CreateNoWindow = $true
        $info.RedirectStandardOutput = $true
        $info.RedirectStandardError = $true
        $child = [Diagnostics.Process]::new()
        $child.StartInfo = $info
        if (-not $child.Start()) { throw 'Unable to start concurrency worker.' }
        $children += $child
    }
    $versions = foreach ($child in $children) {
        if (-not $child.WaitForExit(150000)) { throw 'Concurrency worker timed out.' }
        $stdout = $child.StandardOutput.ReadToEnd().Trim()
        $stderr = $child.StandardError.ReadToEnd()
        if ($child.ExitCode -ne 0) { throw "Concurrency worker failed (exit $($child.ExitCode)); stdout: $stdout; stderr: $stderr" }
        $stdout
    }
    Assert-Equal (($versions | Sort-Object) -join ',') ((1..8 | ForEach-Object { 'V261210_1724{0:D2}' -f $_ }) -join ',') 'Concurrent allocations'
    $stored = ConvertFrom-Json ([IO.File]::ReadAllText($concurrent))
    Assert-Equal $stored.minutes.'20261210_1724' 8 'Concurrent persisted count'
} finally {
    foreach ($child in $children) {
        if (-not $child.HasExited) { $child.Kill(); $child.WaitForExit() }
        $child.Dispose()
    }
}
}

# Execute the real build script body in memory, substituting only fixture paths.
# npm/go are scoped test doubles: no frontend outputs, Go resources or EXEs are written.
function Test-BuildIntegration([bool]$HasOldValue, [bool]$AllocationFails, [bool]$BuildFails) {
    $originalEnv = $env:APP_BUILD_VERSION
    $originalLocation = (Get-Location).Path
    $originalExitCode = Get-Variable LASTEXITCODE -Scope Global -ErrorAction SilentlyContinue
    try {
        if ($HasOldValue) { $env:APP_BUILD_VERSION = 'original-test-value' }
        else { Remove-Item Env:APP_BUILD_VERSION -ErrorAction SilentlyContinue }
        $allocator = Join-Path $testRoot 'allocator-fixture.ps1'
        $fixture = if ($AllocationFails) { "throw 'fixture allocation failed'" } else { "Write-Output 'V261210_172401'" }
        [IO.File]::WriteAllText($allocator, $fixture)
        $source = [IO.File]::ReadAllText((Join-Path $PSScriptRoot 'build-desktop.ps1'))
        $source = $source.Replace('$projectRoot = Split-Path $PSScriptRoot -Parent', ('$projectRoot = ' + "'$($testRoot.Replace("'", "''"))'"))
        $source = $source.Replace("Join-Path `$PSScriptRoot 'next-build-version.ps1'", "'$($allocator.Replace("'", "''"))'")
        $scriptBody = [scriptblock]::Create($source)
        function npm {
            Assert-Equal $env:APP_BUILD_VERSION 'V261210_172401' 'Frontend injected version'
            if ($BuildFails) { throw 'fixture build failed' }
            $global:LASTEXITCODE = 0
        }
        function go {
            Assert-Equal $env:APP_BUILD_VERSION 'V261210_172401' 'Backend injected version'
            if ($args[0] -eq 'build') {
                if (($args -join ' ') -notlike '*ai-ppt-agent/internal/buildinfo.Version=V261210_172401*') { throw 'Missing Go linker version.' }
                if (($args -join ' ') -notlike '*fixture-V261210_172401.exe*') { throw 'Missing output filename version.' }
            }
            $global:LASTEXITCODE = 0
        }
        $global:LASTEXITCODE = 73
        if ($AllocationFails) { Assert-Fails { & $scriptBody -Output 'fixture.exe' } 'fixture allocation failed' }
        elseif ($BuildFails) { Assert-Fails { & $scriptBody -Output 'fixture.exe' } 'fixture build failed' }
        else { & $scriptBody -Output 'fixture.exe' }
        if ($HasOldValue) { Assert-Equal $env:APP_BUILD_VERSION 'original-test-value' 'Original environment restored' }
        elseif (Test-Path Env:APP_BUILD_VERSION) { throw 'Originally absent environment variable was not removed.' }
        Assert-Equal (Get-Location).Path $originalLocation 'Working directory restored'
    } finally {
        if ($null -eq $originalEnv) { Remove-Item Env:APP_BUILD_VERSION -ErrorAction SilentlyContinue }
        else { $env:APP_BUILD_VERSION = $originalEnv }
        if ($null -eq $originalExitCode) { Remove-Variable LASTEXITCODE -Scope Global -ErrorAction SilentlyContinue }
        else { $global:LASTEXITCODE = $originalExitCode.Value }
    }
}
foreach ($hasOldValue in @($true, $false)) {
    Test-Case "build environment present=$hasOldValue; success and stale exit code" {
    Test-BuildIntegration $hasOldValue $false $false
    }
    Test-Case "build environment present=$hasOldValue; early failure" {
    Test-BuildIntegration $hasOldValue $true $false
    }
    Test-Case "build environment present=$hasOldValue; late failure" {
    Test-BuildIntegration $hasOldValue $false $true
    }
}
Write-Host "Passed $passed test groups; failed $($failures.Count)."
if ($failures.Count -gt 0) { throw ($failures -join [Environment]::NewLine) }
