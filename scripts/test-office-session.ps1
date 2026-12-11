$ErrorActionPreference='Stop'
. (Join-Path $PSScriptRoot 'office-session.ps1')
$passed=0;$failures=@()
function Test-Case([string]$Name,[scriptblock]$Action){
    try {& $Action;$script:passed++;Write-Output ('PASS '+$Name)}
    catch {$script:failures+=($Name+': '+$_.Exception.Message);Write-Output ('FAIL '+$Name+': '+$_.Exception.Message)}
}
function Assert-Equal($Actual,$Expected){if($Actual -cne $Expected){throw ('Expected ['+$Expected+'], got ['+$Actual+']')}}
function Fake-Application([int]$OpenPresentations=0){
    $app=[pscustomobject]@{Presentations=[pscustomobject]@{Count=$OpenPresentations};QuitCalls=0}
    $app|Add-Member -MemberType ScriptMethod -Name Quit -Value {$this.QuitCalls++}
    return $app
}
Test-Case 'existing WPS presentation blocks before COM activation' {
    function Get-PresentationProcesses { @([pscustomobject]@{Id=111;ProcessName='wpp'}) }
    function New-Object {throw 'COM must not be activated'}
    $caught=$null
    try {New-IsolatedPresentationSession|Out-Null}catch{$caught=$_.Exception.Message}
    if($caught -notlike 'OFFICE_INSTANCE_BUSY:*'){throw ('Unexpected result: '+$caught)}
}
Test-Case 'unowned application is never quit' {
    $app=Fake-Application
    Assert-Equal (Close-IsolatedPresentationSession ([pscustomobject]@{Application=$app;OwnsApplication=$false})) 'unowned-left-open'
    Assert-Equal $app.QuitCalls 0
}
Test-Case 'already exited owned application does not call disconnected COM' {
    function Get-Process {return $null}
    $app=Fake-Application
    Assert-Equal (Close-IsolatedPresentationSession ([pscustomobject]@{Application=$app;OwnsApplication=$true;Identity=@{processId=123}})) 'owned-application-already-exited'
    Assert-Equal $app.QuitCalls 0
}
Test-Case 'reused process id is left untouched' {
    $at=[DateTime]::Parse('2026-12-11T00:00:00Z').ToUniversalTime()
    function Get-Process {[pscustomobject]@{Id=123;StartTime=$at.AddMinutes(1)}}
    $app=Fake-Application
    Assert-Equal (Close-IsolatedPresentationSession ([pscustomobject]@{Application=$app;OwnsApplication=$true;Identity=@{processId=123;processStartedAt=$at.ToString('o')}})) 'process-id-reused-left-untouched'
    Assert-Equal $app.QuitCalls 0
}
Test-Case 'new user presentation prevents application shutdown' {
    $at=[DateTime]::Parse('2026-12-11T00:00:00Z').ToUniversalTime()
    function Get-Process {[pscustomobject]@{Id=123;StartTime=$at}}
    $app=Fake-Application 1
    Assert-Equal (Close-IsolatedPresentationSession ([pscustomobject]@{Application=$app;OwnsApplication=$true;Identity=@{processId=123;processStartedAt=$at.ToString('o')}})) 'open-presentations-left-untouched'
    Assert-Equal $app.QuitCalls 0
}
Test-Case 'owned empty application shuts down once' {
    $at=[DateTime]::Parse('2026-12-11T00:00:00Z').ToUniversalTime()
    function Get-Process {[pscustomobject]@{Id=123;StartTime=$at}}
    $app=Fake-Application
    Assert-Equal (Close-IsolatedPresentationSession ([pscustomobject]@{Application=$app;OwnsApplication=$true;Identity=@{processId=123;processStartedAt=$at.ToString('o')}})) 'owned-application-closed'
    Assert-Equal $app.QuitCalls 1
}
Write-Output ('Passed '+$passed+' groups; failed '+$failures.Count)
if($failures.Count){throw ($failures -join [Environment]::NewLine)}
