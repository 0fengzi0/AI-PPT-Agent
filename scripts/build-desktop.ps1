param(
    [string]$Output = "dist/AI-PPT-Agent.exe"
)

$ErrorActionPreference = "Stop"
$projectRoot = Split-Path $PSScriptRoot -Parent
$oldBuildVersion = $env:APP_BUILD_VERSION
Push-Location $projectRoot
try {
    if ([Environment]::OSVersion.Platform -ne [PlatformID]::Win32NT) {
        throw "This script builds the Windows desktop application."
    }
    $versionScript = Join-Path $PSScriptRoot 'next-build-version.ps1'
    $version = (& $versionScript | Select-Object -Last 1).ToString().Trim()
    if ($version -notmatch '^V[0-9]{6}_[0-9]{4}(?:0[1-9]|[1-9][0-9])$') { throw "Build version allocation failed: $version" }
    $requestedOutput = [IO.Path]::GetFullPath($Output)
    $outputDirectory = [IO.Path]::GetDirectoryName($requestedOutput)
    [IO.Directory]::CreateDirectory($outputDirectory) | Out-Null
    $extension = [IO.Path]::GetExtension($requestedOutput)
    if ([string]::IsNullOrWhiteSpace($extension)) { $extension = '.exe' }
    $versionedOutput = Join-Path $outputDirectory (([IO.Path]::GetFileNameWithoutExtension($requestedOutput)) + '-' + $version + $extension)
    $env:APP_BUILD_VERSION = $version
    npm --prefix frontend run check
    if ($LASTEXITCODE -ne 0) { throw "Frontend type check failed." }
    npm --prefix frontend run build
    if ($LASTEXITCODE -ne 0) { throw "Frontend build failed." }
    go generate ./cmd/desktop
    if ($LASTEXITCODE -ne 0) { throw "Windows icon resource generation failed." }
    go test ./cmd/desktop -run '^TestWindowsWindowAndTaskbarIcons$' -count=1
    if ($LASTEXITCODE -ne 0) { throw "Windows window/taskbar icon validation failed." }
    go build -tags "desktop,production" -ldflags "-H windowsgui -X ai-ppt-agent/internal/buildinfo.Version=$version" -o $versionedOutput ./cmd/desktop
    if ($LASTEXITCODE -ne 0) { throw "Desktop build failed." }
    Write-Host "Build version: $version"
    Write-Host "Built desktop application: $versionedOutput"
} finally {
    if ($null -eq $oldBuildVersion) { Remove-Item Env:APP_BUILD_VERSION -ErrorAction SilentlyContinue } else { $env:APP_BUILD_VERSION = $oldBuildVersion }
    Pop-Location
}
