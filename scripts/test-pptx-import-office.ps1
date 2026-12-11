param(
    [string]$InputDirectory='.local/acceptance/pptx-import',
    [string]$OutputDirectory='.local/acceptance/pptx-import/office'
)
$ErrorActionPreference='Stop'
. (Join-Path $PSScriptRoot 'office-session.ps1')
$inputRoot=[IO.Path]::GetFullPath($InputDirectory)
$output=[IO.Path]::GetFullPath($OutputDirectory)
[IO.Directory]::CreateDirectory($output)|Out-Null
$session=$null;$presentation=$null;$reopened=$null
$report=[ordered]@{application=$null;reopenApplication=$null;sourceRendered=$false;outputOpened=$false;outputPages=0;nativeObjects=@();textEdited=$false;tableEdited=$false;imageMoved=$false;shapeEdited=$false;groupPreserved=$false;savedCopy='';reopened=$false;nativeVisual='unchecked';cleanup='not-started';error=$null}
function Find-NativeObject($Slide,[string]$Type){
    foreach($shape in $Slide.Shapes){
        if($Type -eq 'text' -and $shape.HasTextFrame -eq -1 -and $shape.TextFrame.HasText -eq -1){return $shape}
        if($Type -eq 'table' -and $shape.HasTable -eq -1){return $shape}
        if($Type -eq 'image' -and $shape.Type -eq 13){return $shape}
        if($Type -eq 'group' -and $shape.Type -eq 6){return $shape}
    }
    throw ('NATIVE_OBJECT_MISSING: '+$Type)
}
try{
    $session=New-IsolatedPresentationSession;$app=$session.Application;$report.application=$session.Identity
    $presentation=$app.Presentations.Open((Join-Path $inputRoot 'source-moved.pptx'),-1,0,0)
    foreach($index in @(1,3)){$presentation.Slides.Item($index).Export((Join-Path $output ('source-'+$index+'.png')),'PNG',1600,900)}
    $report.sourceRendered=$true
    $presentation.Close();$presentation=$null
    $presentation=$app.Presentations.Open((Join-Path $inputRoot 'edited.pptx'),0,0,0);$report.outputOpened=$true;$report.outputPages=$presentation.Slides.Count
    if($report.outputPages -ne 2){throw 'OUTPUT_PAGE_COUNT_CHANGED'}
    foreach($index in @(1,2)){$presentation.Slides.Item($index).Export((Join-Path $output ('output-'+$index+'.png')),'PNG',1600,900)}
    $slide=$presentation.Slides.Item(1)
    foreach($shape in $slide.Shapes){$report.nativeObjects+=@{name=[string]$shape.Name;type=[int]$shape.Type}}
    $text=Find-NativeObject $slide 'text';$table=Find-NativeObject $slide 'table';$image=Find-NativeObject $slide 'image';$group=Find-NativeObject $slide 'group'
    $deck=Get-Content -LiteralPath (Join-Path $inputRoot 'edited.deck.json') -Encoding utf8 -Raw | ConvertFrom-Json
    $expectedText=($deck.slides[0].nodes | Where-Object {$_.type -eq 'text'} | Select-Object -First 1).text
    if($text.TextFrame.TextRange.Text -ne $expectedText){throw 'APP_TEXT_EDIT_MISSING'}
    if($table.Table.Cell(2,2).Shape.TextFrame.TextRange.Text -ne '678.90'){throw 'APP_TABLE_EDIT_MISSING'}
    $report.groupPreserved=($group.GroupItems.Count -eq 2)
    if(-not $report.groupPreserved){throw 'NATIVE_GROUP_CHANGED'}
    $textName=$text.Name;$tableName=$table.Name;$imageName=$image.Name;$groupName=$group.Name
    $text.TextFrame.TextRange.Text='Office editable text 2026';$report.textEdited=($text.TextFrame.TextRange.Text -eq 'Office editable text 2026')
    $table.Table.Cell(2,2).Shape.TextFrame.TextRange.Text='901.23';$report.tableEdited=($table.Table.Cell(2,2).Shape.TextFrame.TextRange.Text -eq '901.23')
    $left=[double]$image.Left;$image.Left=$left+8;$report.imageMoved=([Math]::Abs($image.Left-$left-8) -lt 0.1)
    $shapeChild=$group.GroupItems.Item(1);$shapeChild.Fill.ForeColor.RGB=255;$report.shapeEdited=($shapeChild.Fill.ForeColor.RGB -eq 255)
    $presentation.Slides.Item(1).Export((Join-Path $output 'office-edited.png'),'PNG',1600,900)
    $saved=Join-Path $output 'office-edited.pptx';$presentation.SaveAs($saved,24,0);$report.savedCopy=$saved
    $presentation.Close();$presentation=$null
    $closingProcessId=$session.Identity.processId;$report.cleanup=Close-IsolatedPresentationSession $session;$session=$null
    if(Get-Process -Id $closingProcessId -ErrorAction SilentlyContinue){Wait-Process -Id $closingProcessId -Timeout 5 -ErrorAction SilentlyContinue}
    $session=New-IsolatedPresentationSession;$app=$session.Application;$report.reopenApplication=$session.Identity
    $reopened=$app.Presentations.Open($saved,-1,0,0);$slide=$reopened.Slides.Item(1)
    $report.reopened=(
        $slide.Shapes.Item($textName).TextFrame.TextRange.Text -eq 'Office editable text 2026' -and
        $slide.Shapes.Item($tableName).Table.Cell(2,2).Shape.TextFrame.TextRange.Text -eq '901.23' -and
        [Math]::Abs($slide.Shapes.Item($imageName).Left-$left-8) -lt 0.1 -and
        $slide.Shapes.Item($groupName).GroupItems.Item(1).Fill.ForeColor.RGB -eq 255
    )
    if(-not $report.reopened){throw 'OFFICE_EDITS_DID_NOT_PERSIST'}
}catch{$report.error=$_.Exception.Message}
finally{
    if($reopened){try{$reopened.Saved=-1;$reopened.Close()}catch{}}
    if($presentation){try{$presentation.Saved=-1;$presentation.Close()}catch{}}
    if($session){$report.cleanup=Close-IsolatedPresentationSession $session}
    $report|ConvertTo-Json -Depth 10|Set-Content -LiteralPath (Join-Path $output 'report.json') -Encoding utf8
}
$report|ConvertTo-Json -Depth 10
if($report.error){exit 1}
