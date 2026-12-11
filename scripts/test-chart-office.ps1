param(
    [string]$InputPptx='.local/acceptance/wps-native/fixture/native.pptx',
    [string]$OutputDirectory='.local/acceptance/wps-native/charts'
)
$ErrorActionPreference='Stop'
. (Join-Path $PSScriptRoot 'office-session.ps1')
$source=(Resolve-Path -LiteralPath $InputPptx).Path
$output=[IO.Path]::GetFullPath($OutputDirectory)
[IO.Directory]::CreateDirectory($output)|Out-Null
$session=$null;$presentation=$null;$reopened=$null;$workbook=$null
$ownedProcessIds=@()
$beforeProcesses=@(Get-Process -ErrorAction SilentlyContinue | Select-Object -ExpandProperty Id)
$report=[ordered]@{input=$source;sha256=(Get-FileHash -LiteralPath $source -Algorithm SHA256).Hash.ToLower();application=$null;reopenApplication=$null;opened=$false;tableEdited=$false;tableReopened=$false;charts=@();editedCopy='';nativeVisual='unchecked';auxiliaryCleanup=@();cleanup='not-started';error=$null}
function Open-ChartWorkbook($Chart){
    $Chart.ChartData.Activate()
    $deadline=[DateTime]::UtcNow.AddSeconds(5)
    do {
        $result=$Chart.ChartData.Workbook
        if($null -ne $result){return $result}
        Start-Sleep -Milliseconds 100
    } while([DateTime]::UtcNow -lt $deadline)
    throw 'ChartData.Workbook is unavailable after activation and a five-second readiness wait.'
}
function Find-NamedShape($Presentation,[int]$Page,[string]$Name){
    foreach($shape in $Presentation.Slides.Item($Page).Shapes){if($shape.Name -eq $Name){return $shape}}
    throw ('Missing native object: '+$Name)
}
try {
    if(Get-Process -Name et,EXCEL -ErrorAction SilentlyContinue){throw 'OFFICE_INSTANCE_BUSY: Existing spreadsheet application is left untouched; chart-data testing cannot start.'}
    $session=New-IsolatedPresentationSession
    $ownedProcessIds+=,$session.Identity.processId
    $nativeApp=$session.Application;$report.application=$session.Identity
    $presentation=$nativeApp.Presentations.Open($source,0,0,0);$report.opened=$true
    $table=Find-NamedShape $presentation 2 'editable-table'
    if($table.HasTable -ne -1){throw 'Expected native table missing.'}
    $table.Table.Cell(2,2).Shape.TextFrame.TextRange.Text='37'
    $report.tableEdited=($table.Table.Cell(2,2).Shape.TextFrame.TextRange.Text -eq '37')
    foreach($target in @(@{page=3;name='editable-column';value=13},@{page=4;name='editable-line';value=17})){
        $entry=[ordered]@{page=$target.page;name=$target.name;expected=$target.value;recognized=$false;sourceEdited=$false;seriesReopened=$false;before=$null;after=$null;seriesValue=$null;render='';error=$null}
        $report.charts+=,$entry
        try {
            $shape=Find-NamedShape $presentation $target.page $target.name
            if($shape.HasChart -ne -1){throw 'Expected native chart missing.'}
            $entry.recognized=$true
            $chart=$shape.Chart
            $workbook=Open-ChartWorkbook $chart
            $cell=$workbook.Worksheets.Item(1).Cells.Item(2,2)
            $entry.before=$cell.Value2
            $cell.Value2=$target.value
            $entry.after=$cell.Value2
            $workbook.Close($true);$workbook=$null
            $chart.Refresh()
            $entry.sourceEdited=([double]$entry.after -eq [double]$target.value)
        } catch { $entry.error=$_.Exception.Message; if($workbook){try{$workbook.Close($false)}catch{};$workbook=$null} }
    }
    $edited=Join-Path $output 'chart-data-edited.pptx'
    $presentation.SaveAs($edited,24,0);$report.editedCopy=$edited
    $presentation.Close();$presentation=$null
    $closingProcessId=$session.Identity.processId
    $report.cleanup=Close-IsolatedPresentationSession $session;$session=$null
    $closing=Get-Process -Id $closingProcessId -ErrorAction SilentlyContinue
    if($closing){Wait-Process -Id $closingProcessId -Timeout 5 -ErrorAction SilentlyContinue}
    $session=New-IsolatedPresentationSession;$nativeApp=$session.Application
    $ownedProcessIds+=,$session.Identity.processId;$report.reopenApplication=$session.Identity
    $reopened=$nativeApp.Presentations.Open($edited,-1,0,0)
    $savedTable=Find-NamedShape $reopened 2 'editable-table'
    $report.tableReopened=($savedTable.Table.Cell(2,2).Shape.TextFrame.TextRange.Text -eq '37')
    foreach($entry in $report.charts){
        if(-not $entry.sourceEdited){continue}
        try {
            $shape=Find-NamedShape $reopened $entry.page $entry.name
            $chart=$shape.Chart
            $values=@($chart.SeriesCollection(1).Values);$entry.seriesValue=$values[0]
            $entry.seriesReopened=([double]$entry.seriesValue -eq [double]$entry.expected)
            if(-not $entry.seriesReopened){throw 'Reopened chart series did not retain the edited value.'}
            $png=Join-Path $output ($entry.name+'-edited.png')
            $reopened.Slides.Item($entry.page).Export($png,'PNG',1600,900);$entry.render=$png
        } catch {$entry.error=$_.Exception.Message;if($workbook){try{$workbook.Close($false)}catch{};$workbook=$null}}
    }
    if(-not $report.tableReopened -or @($report.charts|Where-Object {-not $_.seriesReopened -or $_.error}).Count){throw 'Native table/chart acceptance is incomplete; inspect each recorded capability error.'}
} catch {$report.error=$_.Exception.Message}
finally {
    if($workbook){try{$workbook.Close($false)}catch{}}
    if($reopened){try{$reopened.Saved=-1;$reopened.Close()}catch{}}
    if($presentation){try{$presentation.Saved=-1;$presentation.Close()}catch{}}
    if($ownedProcessIds.Count -gt 0){
        # ChartData.Activate can create an invisible spreadsheet OLE server
        # while the workbook starts or fails. Clean up only this test's descendants.
        $processes=@(Get-CimInstance Win32_Process | Where-Object {$_.Name -in @('wps.exe','et.exe','EXCEL.EXE')})
        $ownedParents=$ownedProcessIds+@($processes | Where-Object {$_.Name -eq 'wps.exe' -and $_.ParentProcessId -in $ownedProcessIds -and $_.ProcessId -notin $beforeProcesses} | Select-Object -ExpandProperty ProcessId)
        foreach($process in $processes | Where-Object {$_.Name -in @('et.exe','EXCEL.EXE') -and $_.ParentProcessId -in $ownedParents -and $_.ProcessId -notin $beforeProcesses}){
            $live=Get-Process -Id $process.ProcessId -ErrorAction SilentlyContinue
            if($live -and $live.StartTime.ToUniversalTime().ToString('o') -eq $process.CreationDate.ToUniversalTime().ToString('o') -and $live.MainWindowHandle -eq 0 -and [string]::IsNullOrEmpty($live.MainWindowTitle)){
                Stop-Process -Id $live.Id
                $report.auxiliaryCleanup+=@{processId=$live.Id;status='owned-hidden-chart-helper-stopped'}
            } else {$report.auxiliaryCleanup+=@{processId=$process.ProcessId;status='visible-or-ownership-changed-left-untouched'}}
        }
    }
    if($session){$report.cleanup=Close-IsolatedPresentationSession $session}
    $report|ConvertTo-Json -Depth 12|Set-Content -LiteralPath (Join-Path $output 'report.json') -Encoding utf8
}
$report|ConvertTo-Json -Depth 12
if($report.error){exit 1}
