param(
    [string]$InputPptx = '.local/acceptance/selection-groups/group-native.pptx',
    [string]$OutputDirectory = '.local/acceptance/selection-groups-office'
)
$ErrorActionPreference = 'Stop'
$sourcePath = (Resolve-Path -LiteralPath $InputPptx).Path
$reviewPath = [IO.Path]::GetFullPath($OutputDirectory)
[IO.Directory]::CreateDirectory($reviewPath) | Out-Null
$nativeApp = $null
$presentation = $null
$reopened = $null
$ownsApplication = $false
$report = [ordered]@{input=$sourcePath;officeVersion='';processPath='';opened=$false;nativeGroup=$false;children=0;textEdited=$false;tableEdited=$false;groupMoved=$false;reopened=$false;ungrouped=$false;render='';nativeVisual='unchecked';error=$null}
try {
    if (Get-Process -Name POWERPNT,wpp -ErrorAction SilentlyContinue) { throw 'Native group test needs an isolated presentation application; existing presentation windows are left untouched.' }
    $nativeApp = New-Object -ComObject PowerPoint.Application
    $ownsApplication = $true
    $report.officeVersion = $nativeApp.Version
    $report.processPath = (Get-Process -Name POWERPNT,wpp -ErrorAction SilentlyContinue | Select-Object -First 1).Path
    $presentation = $nativeApp.Presentations.Open($sourcePath,0,0,0)
    $report.opened = $true
    $slide = $presentation.Slides.Item(1)
    $group = $null
    foreach ($candidate in $slide.Shapes) { if ($candidate.Name -eq 'native-group') { $group=$candidate;break } }
    if ($null -eq $group -or $group.Type -ne 6) { throw 'Expected native group was not recognized.' }
    $report.nativeGroup=$true
    $report.children=$group.GroupItems.Count
    if ($report.children -ne 3) { throw 'Native child count changed.' }
    $textChild=$null
    $tableChild=$null
    foreach ($child in $group.GroupItems) {
        if ($child.Name -eq 'group-title') { $textChild=$child }
        if ($child.Name -eq 'group-table') { $tableChild=$child }
    }
    if ($null -eq $textChild -or $null -eq $tableChild) { throw 'Editable native children missing.' }
    $textChild.TextFrame.TextRange.Text='组合内改字'
    $report.textEdited=$true
    $tableChild.Table.Cell(2,2).Shape.TextFrame.TextRange.Text='组内表格修改'
    $report.tableEdited=$true
    $oldLeft=$group.Left
    $group.Left=$oldLeft+12
    $report.groupMoved=([Math]::Abs($group.Left-$oldLeft-12) -lt 0.1)
    if (-not $report.groupMoved) { throw 'Native group did not move.' }
    $pngPath=Join-Path $reviewPath 'native-group-edited.png'
    $slide.Export($pngPath,'PNG',1600,900)
    $report.render=$pngPath
    $editedPath=Join-Path $reviewPath 'native-group-edited.pptx'
    $presentation.SaveAs($editedPath,24,0)
    $presentation.Close();$presentation=$null
    $reopened=$nativeApp.Presentations.Open($editedPath,-1,0,0)
    $savedGroup=$null
    foreach ($candidate in $reopened.Slides.Item(1).Shapes) { if ($candidate.Name -eq 'native-group') { $savedGroup=$candidate;break } }
    if ($null -eq $savedGroup -or $savedGroup.Type -ne 6) { throw 'Group lost on save/reopen.' }
    $savedText=$false
    $savedTable=$false
    foreach ($child in $savedGroup.GroupItems) {
        if ($child.Name -eq 'group-title') { $savedText=($child.TextFrame.TextRange.Text -eq '组合内改字') }
        if ($child.Name -eq 'group-table') { $savedTable=($child.Table.Cell(2,2).Shape.TextFrame.TextRange.Text -eq '组内表格修改') }
    }
    $report.reopened=($savedText -and $savedTable)
    if (-not $report.reopened) { throw 'Child edits did not persist.' }
    $ungrouped=$savedGroup.Ungroup()
    $report.ungrouped=($ungrouped.Count -eq 3)
    if (-not $report.ungrouped) { throw 'Native ungroup did not recover all children.' }
} catch { $report.error=$_.Exception.Message }
finally {
    if ($null -ne $reopened) { $reopened.Close() }
    if ($null -ne $presentation) { $presentation.Close() }
    if ($ownsApplication -and $null -ne $nativeApp) { $nativeApp.Quit();[Runtime.InteropServices.Marshal]::FinalReleaseComObject($nativeApp) | Out-Null }
    $report | ConvertTo-Json -Depth 8 | Set-Content -LiteralPath (Join-Path $reviewPath 'office-report.json') -Encoding utf8
}
$report | ConvertTo-Json -Depth 8
if ($report.error) { exit 1 }
