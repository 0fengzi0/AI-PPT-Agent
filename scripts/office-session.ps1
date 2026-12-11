# Shared by native acceptance scripts. A COM display name is not product identity.
function Release-PresentationApplication($Application) {
    if ($null -ne $Application -and [Runtime.InteropServices.Marshal]::IsComObject($Application)) {
        [Runtime.InteropServices.Marshal]::FinalReleaseComObject($Application) | Out-Null
    }
}

function Get-PresentationRegistration {
    $separator = [char]92
    $classes = [Microsoft.Win32.Registry]::ClassesRoot
    $key = $classes.OpenSubKey(('PowerPoint.Application/CLSID').Replace('/', $separator))
    if ($null -eq $key) { throw 'OFFICE_NOT_AVAILABLE: No presentation COM registration.' }
    try { $classId = [string]$key.GetValue('') } finally { $key.Dispose() }
    $server = ''
    foreach ($prefix in @('CLSID/', 'WOW6432Node/CLSID/')) {
        $key = $classes.OpenSubKey(($prefix + $classId + '/LocalServer32').Replace('/', $separator))
        if ($null -ne $key) {
            try { $server = [string]$key.GetValue('') } finally { $key.Dispose() }
            break
        }
    }
    if ($server -notmatch '^[ ]*(?:"([^"]+[.]exe)"|(.+?[.]exe))(?:[ ]|$)') {
        throw 'OFFICE_NOT_AVAILABLE: Cannot identify the registered presentation executable.'
    }
    $executable = if ($Matches[1]) { $Matches[1] } else { $Matches[2] }
    [pscustomobject]@{progId='PowerPoint.Application';classId=$classId;server=$server;executable=[IO.Path]::GetFullPath($executable)}
}

function Get-PresentationProcesses {
    @(Get-Process -Name POWERPNT,wpp -ErrorAction SilentlyContinue)
}

function New-IsolatedPresentationSession {
    $existing = @(Get-PresentationProcesses)
    if ($existing.Count -gt 0) {
        throw 'OFFICE_INSTANCE_BUSY: An existing WPS/PowerPoint presentation process is running; leave it untouched.'
    }
    $registration = Get-PresentationRegistration
    # Some WPS registrations point to the shared suite host. Do not attach to it.
    if ([IO.Path]::GetFileName($registration.executable) -ieq 'wps.exe' -and (Get-Process -Name wps -ErrorAction SilentlyContinue)) {
        throw 'OFFICE_INSTANCE_BUSY: The registered WPS suite host is already running; leave its documents untouched.'
    }
    $before = @(Get-Process -ErrorAction SilentlyContinue | Select-Object -ExpandProperty Id)
    $registeredHash = (Get-FileHash -LiteralPath $registration.executable -Algorithm SHA256).Hash
    $application = $null
    $ownsApplication = $false
    try {
        $application = New-Object -ComObject $registration.progId
        if ($application.Presentations.Count -ne 0) {
            throw 'OFFICE_INSTANCE_BUSY: COM returned an application with open presentations; do not close it.'
        }
        $deadline = [DateTime]::UtcNow.AddSeconds(3)
        do {
            $candidates = @(Get-Process -Name POWERPNT,wpp,wps -ErrorAction SilentlyContinue | Where-Object {
                $_.Id -notin $before -and $_.Path -and
                ((Get-FileHash -LiteralPath $_.Path -Algorithm SHA256).Hash -eq $registeredHash)
            })
            if ($candidates.Count -eq 1) { break }
            Start-Sleep -Milliseconds 50
        } while ([DateTime]::UtcNow -lt $deadline)
        if ($candidates.Count -ne 1) {
            throw 'OFFICE_OWNERSHIP_UNKNOWN: Cannot prove ownership of a new presentation process; do not quit an unidentified application.'
        }
        $process = $candidates[0]
        $ownsApplication = $true
        $version = [Diagnostics.FileVersionInfo]::GetVersionInfo($process.Path)
        $product = if ($process.ProcessName -ieq 'wpp' -or $version.ProductName -match 'WPS|Kingsoft|金山') { 'WPS Presentation' }
            elseif ($process.ProcessName -ieq 'POWERPNT') { 'Microsoft PowerPoint' } else { 'Unknown' }
        $identity = [ordered]@{
            product=$product;applicationName=[string]$application.Name;automationVersion=[string]$application.Version
            processId=$process.Id;processStartedAt=$process.StartTime.ToUniversalTime().ToString('o');processPath=$process.Path;fileVersion=$version.FileVersion;productVersion=$version.ProductVersion
            progId=$registration.progId;registeredServer=$registration.server;verified=$true
        }
        [pscustomobject]@{Application=$application;OwnsApplication=$true;Identity=$identity}
    } catch {
        if ($null -ne $application) {
            if ($ownsApplication) { try { if ($application.Presentations.Count -eq 0) { $application.Quit() } } catch {} }
            Release-PresentationApplication $application
        }
        throw
    }
}

function Close-IsolatedPresentationSession($Session) {
    if ($null -eq $Session -or $null -eq $Session.Application) { return 'not-started' }
    try {
        if (-not $Session.OwnsApplication) { return 'unowned-left-open' }
        $owned = Get-Process -Id $Session.Identity.processId -ErrorAction SilentlyContinue
        if ($null -eq $owned) { return 'owned-application-already-exited' }
        if ($owned.StartTime.ToUniversalTime().ToString('o') -ne $Session.Identity.processStartedAt) { return 'process-id-reused-left-untouched' }
        if ($Session.Application.Presentations.Count -ne 0) { return 'open-presentations-left-untouched' }
        $Session.Application.Quit()
        return 'owned-application-closed'
    } catch {
        if ($null -eq (Get-Process -Id $Session.Identity.processId -ErrorAction SilentlyContinue)) { return 'owned-application-already-exited' }
        return ('cleanup-error: ' + $_.Exception.Message)
    }
    finally { Release-PresentationApplication $Session.Application }
}
