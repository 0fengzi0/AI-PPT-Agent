param(
    [string]$StatePath = (Join-Path (Split-Path $PSScriptRoot -Parent) '.local/build-version.json'),
    # An explicit instant is useful for reproducible tests; production uses the clock after locking.
    [DateTimeOffset]$At,
    [ValidateRange(1, 60000)]
    [int]$LockTimeoutMilliseconds = 30000
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version 2.0
$invariant = [Globalization.CultureInfo]::InvariantCulture
$stateFile = [IO.Path]::GetFullPath($StatePath)
$stateDirectory = [IO.Path]::GetDirectoryName($stateFile)
[IO.Directory]::CreateDirectory($stateDirectory) | Out-Null

# A named mutex waits without polling. The separate exclusive file handle also
# protects the state when two path aliases happen to produce different mutex names.
$lockIdentity = $stateFile
if ([Environment]::OSVersion.Platform -eq [PlatformID]::Win32NT) {
    $lockIdentity = $lockIdentity.ToLowerInvariant()
}
$sha = [Security.Cryptography.SHA256]::Create()
try {
    $lockHash = [BitConverter]::ToString($sha.ComputeHash([Text.Encoding]::UTF8.GetBytes($lockIdentity))).Replace('-', '')
} finally {
    $sha.Dispose()
}
$lockName = 'AI-PPT-Agent-build-version-' + $lockHash
if ([Environment]::OSVersion.Platform -eq [PlatformID]::Win32NT) { $lockName = 'Global\' + $lockName }
$mutex = [Threading.Mutex]::new($false, $lockName)
$acquired = $false
$lockStream = $null
$temporaryFile = $null
try {
    try {
        $acquired = $mutex.WaitOne($LockTimeoutMilliseconds)
    } catch [Threading.AbandonedMutexException] {
        # The previous process exited. Atomic replacement leaves either complete state.
        $acquired = $true
    }
    if (-not $acquired) { throw "Timed out waiting for build-version state lock: $stateFile" }
    $lockStream = [IO.File]::Open($stateFile + '.lock', [IO.FileMode]::OpenOrCreate, [IO.FileAccess]::ReadWrite, [IO.FileShare]::None)

    $minutes = [ordered]@{}
    if ([IO.File]::Exists($stateFile)) {
        try {
            $stored = ConvertFrom-Json -InputObject ([IO.File]::ReadAllText($stateFile)) -ErrorAction Stop
            if ($null -eq $stored -or $stored -isnot [pscustomobject] -or
                $stored.PSObject.Properties.Name -notcontains 'schemaVersion' -or
                $stored.PSObject.Properties.Name -notcontains 'timeZone' -or
                $stored.PSObject.Properties.Name -notcontains 'minutes') { throw 'Missing state fields.' }
            if (($stored.schemaVersion -isnot [int] -and $stored.schemaVersion -isnot [long]) -or
                $stored.schemaVersion -ne 1 -or $stored.timeZone -cne 'Asia/Shanghai' -or
                $null -eq $stored.minutes -or $stored.minutes -isnot [pscustomobject]) { throw 'Unsupported state format.' }
            foreach ($entry in $stored.minutes.PSObject.Properties) {
                $parsedMinute = [DateTime]::MinValue
                if ($entry.Name -cnotmatch '^[0-9]{8}_[0-9]{4}$' -or
                    -not [DateTime]::TryParseExact($entry.Name, 'yyyyMMdd_HHmm', $invariant, [Globalization.DateTimeStyles]::None, [ref]$parsedMinute) -or
                    ($entry.Value -isnot [int] -and $entry.Value -isnot [long]) -or
                    $entry.Value -lt 1 -or $entry.Value -gt 99) { throw 'Invalid minute counter.' }
                $minutes[$entry.Name] = [int]$entry.Value
            }
        } catch {
            throw "Build-version state is corrupt or unsupported; refusing to reset counters: $stateFile. $($_.Exception.Message)"
        }
    }

    try {
        $zone = [TimeZoneInfo]::FindSystemTimeZoneById('Asia/Shanghai')
    } catch [TimeZoneNotFoundException] {
        $zone = [TimeZoneInfo]::FindSystemTimeZoneById('China Standard Time')
    }
    $instant = [DateTimeOffset]::UtcNow
    if ($PSBoundParameters.ContainsKey('At')) { $instant = $At }
    $shanghai = [TimeZoneInfo]::ConvertTime($instant, $zone)
    $minute = $shanghai.ToString('yyyyMMdd_HHmm', $invariant)
    $serial = 1
    if ($minutes.Contains($minute)) { $serial = $minutes[$minute] + 1 }
    if ($serial -gt 99) {
        throw "Build-version serial exhausted: $minute Asia/Shanghai already has 99 builds. No version was allocated."
    }
    $minutes[$minute] = $serial
    $version = 'V{0}{1:D2}' -f $shanghai.ToString('yyMMdd_HHmm', $invariant), $serial
    $json = ConvertTo-Json -InputObject ([ordered]@{schemaVersion = 1; timeZone = 'Asia/Shanghai'; minutes = $minutes}) -Depth 4
    $temporaryFile = $stateFile + '.' + [Guid]::NewGuid().ToString('N') + '.tmp'
    $bytes = [Text.UTF8Encoding]::new($false).GetBytes($json + [Environment]::NewLine)
    $writer = [IO.File]::Open($temporaryFile, [IO.FileMode]::CreateNew, [IO.FileAccess]::Write, [IO.FileShare]::None)
    try {
        $writer.Write($bytes, 0, $bytes.Length)
        $writer.Flush($true)
    } finally {
        $writer.Dispose()
    }
    if ([IO.File]::Exists($stateFile)) {
        # Some PowerShell/.NET combinations reject a null backup path. Keep the
        # same atomic replacement while giving the platform a real backup path.
        $backupFile = $temporaryFile + '.bak'
        try {
            [IO.File]::Replace($temporaryFile, $stateFile, $backupFile)
        } finally {
            if ([IO.File]::Exists($backupFile)) { [IO.File]::Delete($backupFile) }
        }
    } else {
        [IO.File]::Move($temporaryFile, $stateFile)
    }
    $temporaryFile = $null
    # Only the reserved version is written to the success stream. Failed builds
    # deliberately keep their serial reserved, rather than reusing an identity.
    Write-Output $version
} finally {
    if ($null -ne $temporaryFile -and [IO.File]::Exists($temporaryFile)) { [IO.File]::Delete($temporaryFile) }
    if ($null -ne $lockStream) { $lockStream.Dispose() }
    if ($acquired) { $mutex.ReleaseMutex() }
    $mutex.Dispose()
}
