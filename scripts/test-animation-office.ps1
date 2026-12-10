param([string]$InputPptx='.local/acceptance/animation/animation-native.pptx',[string]$ScenePath='.local/acceptance/animation/animation.deck.json',[string]$OutputDirectory='.local/acceptance/animation/native-animation',[switch]$InspectOnly)
$ErrorActionPreference='Stop'
$reviewDirectory=[IO.Path]::GetFullPath($OutputDirectory)
[IO.Directory]::CreateDirectory($reviewDirectory)|Out-Null
$report=[ordered]@{input=[IO.Path]::GetFullPath($InputPptx);sha256=(Get-FileHash -LiteralPath $InputPptx -Algorithm SHA256).Hash.ToLower();application='';version='';server='';stage='startup';effects=@();effectCount=0;expectedCount=0;parametersMatch=$false;opened=$false;slideshowStarted=$false;captures=@();visual='unchecked';error=$null}
$nativeApp=$null;$presentation=$null;$show=$null
try {
    if(Get-Process POWERPNT,wpp -ErrorAction SilentlyContinue){throw 'An existing presentation process is running; the isolated test cannot start.'}
    $deck=Get-Content -LiteralPath $ScenePath -Raw -Encoding UTF8|ConvertFrom-Json
    $report.expectedCount=$deck.slides[0].animations.Count
    $pptClsid=(Get-Item 'Registry::HKEY_CLASSES_ROOT\PowerPoint.Application\CLSID').GetValue('')
    foreach($prefix in @('Registry::HKEY_CLASSES_ROOT\CLSID\','Registry::HKEY_CLASSES_ROOT\WOW6432Node\CLSID\')){
        $key=Get-Item ($prefix+$pptClsid+'\LocalServer32') -ErrorAction SilentlyContinue
        if($key){$report.server=$key.GetValue('');break}
    }
    $nativeApp=New-Object -ComObject PowerPoint.Application
    $report.application=$nativeApp.Name;$report.version=$nativeApp.Version
    $report.stage='open';$presentation=$nativeApp.Presentations.Open($report.input,0,0,$(if($InspectOnly){0}else{-1}));$report.opened=$true
    $slide=$presentation.Slides.Item(1);$sequence=$slide.TimeLine.MainSequence
    $report.effectCount=$sequence.Count
    for($i=1;$i -le $sequence.Count;$i++){
        $effect=$sequence.Item($i)
        $report.effects += [ordered]@{index=$i;shape=$effect.Shape.Name;type=[int]$effect.EffectType;exit=[int]$effect.Exit;duration=$effect.Timing.Duration;delay=$effect.Timing.TriggerDelayTime;trigger=[int]$effect.Timing.TriggerType}
    }
    if($report.effectCount -ne $report.expectedCount){throw ('Native effect count mismatch: '+$report.effectCount+' expected '+$report.expectedCount)}
    $triggerValues=@{'on-click'=1;'with-previous'=2;'after-previous'=3}
    $effectValues=@{'fade-in'=9;'fade-out'=9;'wipe-in'=22;'wipe-out'=22;'spin'=61}
    for($i=0;$i -lt $report.expectedCount;$i++){
        $expected=$deck.slides[0].animations[$i];$actual=$report.effects[$i]
        $expectedExit=if($expected.effect -in @('fade-out','wipe-out')){-1}else{0}
        if($actual.shape -ne $expected.nodeId -or $actual.type -ne $effectValues[$expected.effect] -or $actual.exit -ne $expectedExit -or $actual.trigger -ne $triggerValues[$expected.trigger] -or [Math]::Abs($actual.duration-$expected.durationMs/1000.0) -gt 0.001 -or [Math]::Abs($actual.delay-$expected.delayMs/1000.0) -gt 0.001){throw ('Native animation parameters mismatch at effect '+($i+1))}
    }
    $report.parametersMatch=$true
    $report.stage='effects-recognized'
    if(-not $InspectOnly){
    Add-Type -AssemblyName System.Drawing
    Add-Type @'
using System;
using System.Runtime.InteropServices;
public class AnimationCapture {
 [StructLayout(LayoutKind.Sequential)] public struct RECT {public int Left,Top,Right,Bottom;}
 [DllImport("user32.dll")] public static extern bool GetWindowRect(IntPtr h,out RECT r);
 [DllImport("user32.dll")] public static extern bool PrintWindow(IntPtr h,IntPtr dc,uint flags);
 [DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr h);
}
'@
    $report.stage='slideshow-settings';$presentation.SlideShowSettings.ShowType=2
    $presentation.SlideShowSettings.StartingSlide=1;$presentation.SlideShowSettings.EndingSlide=1
    $presentation.SlideShowSettings.ShowWithAnimation=-1
    $report.stage='slideshow-run';$show=$presentation.SlideShowSettings.Run();$report.slideshowStarted=$true
    $handle=[IntPtr]$show.HWND
    [AnimationCapture]::SetForegroundWindow($handle)|Out-Null
    for($frame=0;$frame -lt 5;$frame++){
        Start-Sleep -Milliseconds $(if($frame -eq 0){200}else{1800})
        $rect=New-Object AnimationCapture+RECT
        if(-not [AnimationCapture]::GetWindowRect($handle,[ref]$rect)){throw 'Cannot read owned slideshow window'}
        $bitmap=New-Object System.Drawing.Bitmap(($rect.Right-$rect.Left),($rect.Bottom-$rect.Top))
        $graphics=[Drawing.Graphics]::FromImage($bitmap);$dc=$graphics.GetHdc()
        try{$printed=[AnimationCapture]::PrintWindow($handle,$dc,2)}finally{$graphics.ReleaseHdc($dc)}
        $capture=Join-Path $reviewDirectory ('show-{0:D2}.png' -f $frame)
        $bitmap.Save($capture,[Drawing.Imaging.ImageFormat]::Png);$graphics.Dispose();$bitmap.Dispose()
        $report.captures += [ordered]@{frame=$frame;path=$capture;printWindow=$printed;page=$show.View.CurrentShowPosition}
        if($frame -gt 0 -and $frame -lt 4){$show.View.Next()}
    }
    $report.stage='captured'
    }
} catch {$report.error=$_.Exception.Message}
finally {
    if($show){try{$show.View.Exit()}catch{}}
    if($presentation){try{$presentation.Saved=-1;$presentation.Close()}catch{}}
    if($nativeApp){$nativeApp.Quit();[Runtime.InteropServices.Marshal]::FinalReleaseComObject($nativeApp)|Out-Null}
    $report|ConvertTo-Json -Depth 10|Set-Content -LiteralPath (Join-Path $reviewDirectory 'report.json') -Encoding UTF8
}
$report|ConvertTo-Json -Depth 10
if($report.error){exit 1}
