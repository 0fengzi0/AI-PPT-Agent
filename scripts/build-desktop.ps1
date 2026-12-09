param(
    [string]$Output = "dist/AI-PPT-Agent.exe"
)

$ErrorActionPreference = "Stop"
$projectRoot = Split-Path $PSScriptRoot -Parent
Push-Location $projectRoot
try {
    if ([Environment]::OSVersion.Platform -ne [PlatformID]::Win32NT) {
        throw "This script builds the Windows desktop application."
    }
    npm --prefix frontend run check
    if ($LASTEXITCODE -ne 0) { throw "Frontend type check failed." }
    npm --prefix frontend run build
    if ($LASTEXITCODE -ne 0) { throw "Frontend build failed." }
    go generate ./cmd/desktop
    if ($LASTEXITCODE -ne 0) { throw "Windows icon resource generation failed." }
    go build -tags "desktop,production" -ldflags "-H windowsgui" -o $Output ./cmd/desktop
    if ($LASTEXITCODE -ne 0) { throw "Desktop build failed." }
    Write-Host "Built desktop application: $Output"
} finally {
    Pop-Location
}
