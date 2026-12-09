param([Parameter(Mandatory=$true)][string]$InputPptx,[Parameter(Mandatory=$true)][string]$OutputDirectory)
$ErrorActionPreference = 'Stop'
$pptxPath = (Resolve-Path -LiteralPath $InputPptx).Path
$reviewDirectory = [IO.Path]::GetFullPath($OutputDirectory)
[IO.Directory]::CreateDirectory($reviewDirectory) | Out-Null
$nativeApp = $null
$presentation = $null
$reopened = $null
$ownsApplication = $false
$report = [ordered]@{input=$pptxPath;sha256=(Get-FileHash -LiteralPath $pptxPath -Algorithm SHA256).Hash.ToLower();officeVersion='';slides=0;pages=@();opened=$false;edited=$false;reopened=$false;nativeVisual='unchecked';error=$null}
try {
    if (Get-Process POWERPNT -ErrorAction SilentlyContinue) { throw 'Office test requires an isolated PowerPoint instance; close existing PowerPoint windows before running this script.' }
    $nativeApp = New-Object -ComObject PowerPoint.Application
    $ownsApplication = $true
    $report.officeVersion = $nativeApp.Version
    $presentation = $nativeApp.Presentations.Open($pptxPath,0,0,0)
    $report.opened = $true
    $report.slides = $presentation.Slides.Count
    for ($pageIndex=1;$pageIndex -le $presentation.Slides.Count;$pageIndex++) {
        $slide = $presentation.Slides.Item($pageIndex)
        $textCount=0; $shapeCount=0; $tableCount=0; $chartCount=0; $overflows=@()
        foreach ($shape in $slide.Shapes) {
            $shapeCount++
            if ($shape.HasTable -eq -1) { $tableCount++ }
            if ($shape.HasChart -eq -1) { $chartCount++ }
            if ($shape.HasTextFrame -eq -1 -and $shape.TextFrame.HasText -eq -1) {
                $textCount++
                try { if ($shape.TextFrame.TextRange.BoundHeight -gt $shape.Height+2) { $overflows += $shape.Name } } catch {}
            }
        }
        $pngPath = Join-Path $reviewDirectory ('slide-{0:D2}.png' -f $pageIndex)
        $slide.Export($pngPath,'PNG',1600,900)
        $report.pages += [ordered]@{page=$pageIndex;shapes=$shapeCount;textObjects=$textCount;tables=$tableCount;charts=$chartCount;overflowCandidates=$overflows;render=$pngPath}
    }
    $changedShape=$null
    foreach ($shape in $presentation.Slides.Item(1).Shapes) { if ($shape.HasTextFrame -eq -1 -and $shape.TextFrame.HasText -eq -1) { $changedShape=$shape;break } }
    if ($null -eq $changedShape) { throw 'No editable text object found' }
    $marker='OFFICE-EDIT-VERIFIED'
    $changedShape.TextFrame.TextRange.Text=$marker
    $editedPath=Join-Path $reviewDirectory 'office-edited-copy.pptx'
    $presentation.SaveAs($editedPath,24,0)
    $report.edited=$true
    $presentation.Close();$presentation=$null
    $reopened=$nativeApp.Presentations.Open($editedPath,-1,0,0)
    foreach ($shape in $reopened.Slides.Item(1).Shapes) { if ($shape.HasTextFrame -eq -1 -and $shape.TextFrame.HasText -eq -1 -and $shape.TextFrame.TextRange.Text -eq $marker) { $report.reopened=$true } }
    if (-not $report.reopened) { throw 'Saved text edit did not survive reopen' }
} catch { $report.error=$_.Exception.Message }
finally {
    if ($null -ne $reopened) { $reopened.Close() }
    if ($null -ne $presentation) { $presentation.Close() }
    if ($ownsApplication -and $null -ne $nativeApp) { $nativeApp.Quit();[Runtime.InteropServices.Marshal]::FinalReleaseComObject($nativeApp) | Out-Null }
    $report | ConvertTo-Json -Depth 10 | Set-Content -LiteralPath (Join-Path $reviewDirectory 'office-report.json') -Encoding utf8
}
$report | ConvertTo-Json -Depth 10
if ($report.error) { exit 1 }
