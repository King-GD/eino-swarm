param([ValidateSet('arm64','amd64')][string]$Arch,[int]$Round)
$ErrorActionPreference='Stop';$ProgressPreference='SilentlyContinue'
$base=$PSScriptRoot;$caseRoot="$base\$Arch-r$Round";$ev="$caseRoot\evidence";$data="$caseRoot\data";$caseId="$(Split-Path $base -Leaf)-$Arch-r$Round"
New-Item -ItemType Directory -Path $ev,$data,"$caseRoot\cache" -ErrorAction Stop|Out-Null
function Save($name,$value){$tmp="$ev\$name.new";$bytes=[Text.UTF8Encoding]::new($false).GetBytes(($value|ConvertTo-Json -Depth 12));$stream=[IO.FileStream]::new($tmp,[IO.FileMode]::CreateNew,[IO.FileAccess]::Write,[IO.FileShare]::None);try{$stream.Write($bytes,0,$bytes.Length);$stream.Flush($true)}finally{$stream.Dispose()};[IO.File]::Move($tmp,"$ev\$name")}
Save 'controller.json' @{pid=$PID;started=(Get-Process -Id $PID).StartTime.ToUniversalTime().ToString('o');user=[Security.Principal.WindowsIdentity]::GetCurrent().Name;case_id=$caseId}
$code=@'
using System;using System.Text;using System.Runtime.InteropServices;
public class CaseJob:IDisposable{
 [StructLayout(LayoutKind.Sequential,CharSet=CharSet.Unicode)]struct SI{public int cb;public string reserved,desktop,title;public int x,y,xs,ys,xc,yc,fill,flags;public short show,reserved2;public IntPtr reservedp,input,output,error;}
 [StructLayout(LayoutKind.Sequential)]struct PI{public IntPtr process,thread;public uint pid,tid;}
 [StructLayout(LayoutKind.Sequential)]struct BASIC{public long perprocess,perjob;public uint flags;public UIntPtr min,max;public uint active;public UIntPtr affinity;public uint priority,scheduling;}
 [StructLayout(LayoutKind.Sequential)]struct IO{public ulong a,b,c,d,e,f;}
 [StructLayout(LayoutKind.Sequential)]struct EXT{public BASIC basic;public IO io;public UIntPtr processMemory,jobMemory,peakProcess,peakJob;}
 [StructLayout(LayoutKind.Sequential)]struct SA{public int length;public IntPtr descriptor;public int inherit;}
 [DllImport("kernel32.dll",CharSet=CharSet.Unicode,SetLastError=true)]static extern IntPtr CreateFile(string path,uint access,uint share,ref SA sa,uint disposition,uint flags,IntPtr template);
 [DllImport("kernel32.dll",CharSet=CharSet.Unicode,SetLastError=true)]static extern IntPtr CreateJobObject(IntPtr a,string name);
 [DllImport("kernel32.dll",SetLastError=true)]static extern bool SetInformationJobObject(IntPtr h,int cls,ref EXT value,int size);
 [DllImport("kernel32.dll",SetLastError=true)]static extern bool AssignProcessToJobObject(IntPtr h,IntPtr p);
 [DllImport("kernel32.dll",SetLastError=true)]static extern bool TerminateJobObject(IntPtr h,uint code);
 [DllImport("kernel32.dll",CharSet=CharSet.Unicode,SetLastError=true)]static extern bool CreateProcess(string app,StringBuilder cmd,IntPtr pa,IntPtr ta,bool inherit,uint flags,IntPtr env,string cwd,ref SI si,out PI pi);
 [DllImport("kernel32.dll")]static extern bool TerminateProcess(IntPtr h,uint code);
 [DllImport("kernel32.dll")]static extern uint ResumeThread(IntPtr h);
 [DllImport("kernel32.dll")]static extern bool CloseHandle(IntPtr h);
 [DllImport("kernel32.dll")]public static extern uint SetThreadExecutionState(uint flags);
 [DllImport("user32.dll")]public static extern IntPtr WindowFromPoint(POINT point);
 [DllImport("user32.dll")]public static extern IntPtr GetAncestor(IntPtr h,uint flags);
 [DllImport("user32.dll")]public static extern bool SetCursorPos(int x,int y);
 [DllImport("user32.dll")]public static extern void mouse_event(uint flags,uint dx,uint dy,uint data,UIntPtr extra);
 [StructLayout(LayoutKind.Sequential)] struct KBD { public ushort vk,scan; public uint flags,time; public UIntPtr extra; }
 [StructLayout(LayoutKind.Sequential)] struct MOUSE { public int x,y; public uint data,flags,time; public UIntPtr extra; }
 [StructLayout(LayoutKind.Explicit)] struct DATA { [FieldOffset(0)] public KBD key; [FieldOffset(0)] public MOUSE mouse; }
 [StructLayout(LayoutKind.Sequential)] struct INPUT { public uint type; public DATA data; }
 [DllImport("user32.dll",SetLastError=true)] static extern uint SendInput(uint count,INPUT[] input,int size);
 public static uint TypeUnicode(string value) {
   INPUT[] input=new INPUT[value.Length*2];
   for(int i=0;i<value.Length;i++) {
     for(int edge=0;edge<2;edge++) {
       int index=i*2+edge;
       input[index].type=1;
       input[index].data.key.scan=value[i];
       input[index].data.key.flags=(uint)(4+edge*2);
     }
   }
   return SendInput((uint)input.Length,input,Marshal.SizeOf(typeof(INPUT)));
 }

 [StructLayout(LayoutKind.Sequential)]public struct POINT{public int x,y;}
 [DllImport("user32.dll")]public static extern bool SetForegroundWindow(IntPtr h);
 [DllImport("user32.dll")]public static extern IntPtr GetForegroundWindow();
 [DllImport("user32.dll")]public static extern uint GetWindowThreadProcessId(IntPtr h,out uint pid);
 [DllImport("user32.dll")]public static extern bool GetWindowRect(IntPtr h,out RECT rect);
 [StructLayout(LayoutKind.Sequential)]public struct RECT{public int left,top,right,bottom;}
 IntPtr job;
 static void Check(bool ok){if(!ok)throw new System.ComponentModel.Win32Exception(Marshal.GetLastWin32Error());}
 public uint Start(string exe,string args,string cwd){job=CreateJobObject(IntPtr.Zero,null);if(job==IntPtr.Zero)Check(false);EXT e=new EXT();e.basic.flags=0x2000;Check(SetInformationJobObject(job,9,ref e,Marshal.SizeOf(typeof(EXT))));SA sa=new SA();sa.length=Marshal.SizeOf(typeof(SA));sa.inherit=1;IntPtr output=CreateFile(System.IO.Path.Combine(cwd,"native-app.log"),0x40000000,7,ref sa,1,0x80,IntPtr.Zero);if(output==new IntPtr(-1))Check(false);IntPtr input=CreateFile("NUL",0x80000000,3,ref sa,3,0,IntPtr.Zero);if(input==new IntPtr(-1)){CloseHandle(output);Check(false);}SI s=new SI();s.cb=Marshal.SizeOf(typeof(SI));s.desktop=@"winsta0\default";s.flags=0x100;s.input=input;s.output=output;s.error=output;PI p;try{Check(CreateProcess(exe,new StringBuilder("\""+exe+"\" "+args),IntPtr.Zero,IntPtr.Zero,true,4,IntPtr.Zero,cwd,ref s,out p));}finally{CloseHandle(input);CloseHandle(output);}try{Check(AssignProcessToJobObject(job,p.process));if(ResumeThread(p.thread)==0xffffffff)Check(false);return p.pid;}catch{TerminateProcess(p.process,1);throw;}finally{CloseHandle(p.thread);CloseHandle(p.process);}}
 public void Dispose(){if(job!=IntPtr.Zero){TerminateJobObject(job,0);CloseHandle(job);job=IntPtr.Zero;}}
}
'@
Add-Type -TypeDefinition $code
Add-Type -AssemblyName UIAutomationClient,UIAutomationTypes,System.Drawing,System.Windows.Forms
$env:ZWAI_HOME=$data;$env:WEBVIEW2_USER_DATA_FOLDER="$caseRoot\cache"
[IO.File]::WriteAllText("$data\config.yaml","product:`n  mode: local`nui:`n  locale: en`n",[Text.UTF8Encoding]::new($false))
$job=[CaseJob]::new();$nativePid=0;$started=[Diagnostics.Stopwatch]::StartNew();$failed=$null;$clean=$false
function RootWindow{
 do{$p=Get-Process -Id $nativePid -ErrorAction Stop;$p.Refresh();$h=$p.MainWindowHandle;if($h -ne [IntPtr]::Zero){break};if($script:windowObserved -or $started.Elapsed.TotalSeconds -ge $script:windowReadyUntil){throw 'Native window readiness deadline exceeded'};Start-Sleep -Milliseconds 150}while($true);$script:windowObserved=$true
 $element=[Windows.Automation.AutomationElement]::FromHandle($h);if($element.Current.ProcessId -ne $nativePid -or $element.Current.ControlType -ne [Windows.Automation.ControlType]::Window){throw 'Native owner or window role mismatch'}
 return @{element=$element;handle=$h}
}
function Nodes($root){
 $cache=[Windows.Automation.CacheRequest]::new();$cache.TreeScope=[Windows.Automation.TreeScope]::Element;$cache.TreeFilter=[Windows.Automation.Automation]::RawViewCondition
 foreach($prop in @([Windows.Automation.AutomationElement]::NameProperty,[Windows.Automation.AutomationElement]::ControlTypeProperty,[Windows.Automation.AutomationElement]::IsEnabledProperty,[Windows.Automation.AutomationElement]::IsOffscreenProperty,[Windows.Automation.AutomationElement]::BoundingRectangleProperty,[Windows.Automation.AutomationElement]::RuntimeIdProperty,[Windows.Automation.ValuePattern]::ValueProperty)){$cache.Add($prop)}
 $cache.Add([Windows.Automation.ValuePattern]::Pattern)
 $scope=$cache.Activate();try{$all=$root.FindAll([Windows.Automation.TreeScope]::Descendants,[Windows.Automation.Condition]::TrueCondition)}finally{$scope.Dispose()}
 if($all.Count -gt 3000){throw 'UI graph limit exceeded'}
 $out=@();foreach($el in $all){$c=$el.Cached;$v=$null;$pat=$null;if($el.TryGetCachedPattern([Windows.Automation.ValuePattern]::Pattern,[ref]$pat)){$v=$pat.Cached.Value};$r=$c.BoundingRectangle;$rid=$el.GetCachedPropertyValue([Windows.Automation.AutomationElement]::RuntimeIdProperty);$out+=@{runtime_id=($rid-join '.');name=$c.Name;type=$c.ControlType.ProgrammaticName;enabled=$c.IsEnabled;offscreen=$c.IsOffscreen;value=$v;rect=@($r.X,$r.Y,$r.Width,$r.Height);element=$el}};return $out
}
function Snapshot($tag){
 $w=RootWindow;$items=@(Nodes $w.element);[uint32]$fg=0;[CaseJob]::GetWindowThreadProcessId([CaseJob]::GetForegroundWindow(),[ref]$fg)|Out-Null;$r=[CaseJob+RECT]::new();if(-not [CaseJob]::GetWindowRect($w.handle,[ref]$r)){throw 'Native window bounds unavailable'}
 $width=$r.right-$r.left;$height=$r.bottom-$r.top;if($width -lt 300 -or $height -lt 300){throw 'Native window is too small'}
 $bitmap=[Drawing.Bitmap]::new($width,$height);try{$g=[Drawing.Graphics]::FromImage($bitmap);try{$g.CopyFromScreen($r.left,$r.top,0,0,[Drawing.Size]::new($width,$height))}finally{$g.Dispose()};$bitmap.Save("$ev\$tag.png",[Drawing.Imaging.ImageFormat]::Png)}finally{$bitmap.Dispose()}
 $rows=@();foreach($it in $items){$rows+=@{runtime_id=$it.runtime_id;name=$it.name;type=$it.type;enabled=$it.enabled;offscreen=$it.offscreen;value=$it.value;rect=$it.rect}}
 $result=@{case_id=$caseId;native_pid=$nativePid;foreground_pid=$fg;foreground_matches=($fg -eq $nativePid);handle=$w.handle.ToInt64();rect=@($r.left,$r.top,$width,$height);nodes=$rows;elapsed_seconds=$started.Elapsed.TotalSeconds};Save "$tag.json" $result;return $result
}
try{
 $manifest=(Get-Content "$base\candidate.json" -Raw|ConvertFrom-Json).assets;$expected=@();foreach($entry in $manifest){if($entry.arch -eq $Arch){$expected+=,$entry}};if($expected.Count -ne 1){throw 'Candidate manifest identity mismatch'}
 $actual=(Get-FileHash "$caseRoot\zwai.exe" -Algorithm SHA256).Hash.ToLower();Save 'candidate-check.json' @{actual=$actual;expected=$expected[0].exe_sha256;asset=$expected[0].name};if($actual -ne $expected[0].exe_sha256){throw 'Case executable differs from frozen archive'};Save 'candidate.json' @{version=$expected[0].version;asset_name=$expected[0].name;asset_sha256=$expected[0].sha256;executable_sha256=$actual;source_sha=$expected[0].source_sha}
 [CaseJob]::SetThreadExecutionState([uint32]2147483651)|Out-Null
 $nativePid=$job.Start("$caseRoot\zwai.exe","desktop --mock --data-dir `"$data`"",$caseRoot)
 $script:windowObserved=$false;$script:windowReadyUntil=[Math]::Min(900,$started.Elapsed.TotalSeconds+90)
 Save 'launched.json' @{native_pid=$nativePid;controller_pid=$PID;executable="$caseRoot\zwai.exe";data=$data;case_id=$caseId;job_kill_on_close=$true}
 $index=1;$done=$false
 while(-not $done){
  if($started.Elapsed.TotalSeconds -gt 900){throw 'Case whole-round deadline exceeded'}
  $prompt="Run the offline release validation task on Windows $Arch."
  $cmd=@{case_id=$caseId;sequence=$index}
  switch($index) {
   1 {$cmd.action='activate'}
   2 {
    $cmd.action='fill';$cmd.text=$prompt
    $control=@(Nodes (RootWindow).element|Where-Object {$_.type -eq 'ControlType.Edit' -and $_.enabled -and !$_.offscreen -and $_.name -like '*Describe*'})
    if($control.Count -ne 1){throw 'Unique native composer was not present'}
    $cmd.runtime_id=$control[0].runtime_id
   }
   3 {
    $cmd.action='send'
    $control=@(Nodes (RootWindow).element|Where-Object {$_.type -eq 'ControlType.Button' -and $_.enabled -and !$_.offscreen -and $_.name -eq 'Send'})
    if($control.Count -ne 1){throw 'Unique native Send was not present'}
    $cmd.runtime_id=$control[0].runtime_id
   }
   4 {
    $limit=$started.Elapsed.TotalSeconds+75
    $terminal=$null
    do{
     $lease=Get-Content "$data\engine.json" -Raw|ConvertFrom-Json;$url=[Uri]$lease.url
     if($url.Scheme -ne 'http' -or $url.Host -ne '127.0.0.1'){throw 'Unexpected private engine URL'}
     $threads=@((Invoke-RestMethod ($lease.url+'/api/threads') -TimeoutSec 20).threads)
     if($threads.Count -gt 1){throw 'Multiple conversations in a fresh case'}
     if($threads.Count -eq 1){
      $path=$lease.url+'/api/threads/'+$threads[0].id+'/turns'
      $turns=Invoke-RestMethod $path -TimeoutSec 20
      if($turns.PSObject.Properties.Name -contains 'turns'){$turns=$turns.turns}
      $own=@($turns|Where-Object user_text -ceq $prompt)
      if($own.Count -gt 1){throw 'Duplicate native send'}
      if($own.Count -eq 1 -and $own[0].status -in @('done','error','cancelled')){$terminal=$own[0];break}
     }
     Start-Sleep -Milliseconds 150
    }while($started.Elapsed.TotalSeconds -lt $limit)
    if(!$terminal -or $terminal.status -ne 'done'){throw 'Native offline turn did not finish successfully'}
    $trace=Invoke-RestMethod ($lease.url+'/api/trace/'+$terminal.id) -TimeoutSec 20
    if($trace.turn.status -ne 'done' -or !(($trace.events|Where-Object kind -eq 'finished')|Select-Object -First 1)){throw 'Durable trace is missing the completed turn'}
    Save 'trace.json' $trace
    $cmd.action='snapshot'
   }
   5 {$cmd.action='close'}
   default {throw 'Unexpected standalone scenario step'}
  }
  $tag="result-$index";$result=@{case_id=$caseId;sequence=$index;action=$cmd.action;passed=$false}
  try{
   if($cmd.action -eq 'snapshot'){$result.observation=Snapshot $tag}
   elseif($cmd.action -eq 'activate') {
    $w=RootWindow
    $result.activation_requested=[CaseJob]::SetForegroundWindow($w.handle)
    Start-Sleep -Milliseconds 250
    [uint32]$focusPid=0
    [CaseJob]::GetWindowThreadProcessId([CaseJob]::GetForegroundWindow(),[ref]$focusPid)|Out-Null
    if($focusPid -ne $nativePid -and (Get-Process -Id $focusPid).ProcessName -eq 'ShellExperienceHost') {
      $bounds=[CaseJob+RECT]::new()
      if(-not [CaseJob]::GetWindowRect($w.handle,[ref]$bounds)){throw 'Window bounds unavailable'}
      $point=[CaseJob+POINT]::new()
      $point.x=[int](($bounds.left+$bounds.right)/2)
      $point.y=$bounds.top+100
      $at=[CaseJob]::WindowFromPoint($point)
      if([CaseJob]::GetAncestor($at,2) -ne $w.handle){throw 'The intended window does not own the unobstructed activation point'}
      if(-not [CaseJob]::SetCursorPos($point.x,$point.y)){throw 'Cannot point to the verified native window'}
      if([CaseJob]::GetAncestor([CaseJob]::WindowFromPoint($point),2) -ne $w.handle){throw 'Native activation point identity changed'}
      [CaseJob]::mouse_event(2,0,0,0,[UIntPtr]::Zero)
      [CaseJob]::mouse_event(4,0,0,0,[UIntPtr]::Zero)
      $result.interactive_focus_click=@{x=$point.x;y=$point.y;prior_pid=$focusPid;native_pid=$nativePid}
      Start-Sleep -Milliseconds 250
    }
    $readiness=@()
    do{
     $ui=@(Nodes (RootWindow).element)
     $composer=@($ui|Where-Object {$_.type -eq 'ControlType.Edit' -and $_.enabled -and !$_.offscreen -and $_.name -like '*Describe*'})
     $readiness+=@(@{elapsed=$started.Elapsed.TotalSeconds;nodes=$ui.Count;composer=$composer.Count;native_pid=$nativePid})
     if($composer.Count -gt 1){throw 'Non unique composer'}
     if($composer.Count -eq 1){break}
     Start-Sleep -Milliseconds 180
    }while($started.Elapsed.TotalSeconds -lt $script:windowReadyUntil)
    Save 'ready-progression.json' $readiness
    if($composer.Count -ne 1 -or $started.Elapsed.TotalSeconds -ge $script:windowReadyUntil){$null=Snapshot 'composer-absent';throw 'Composer not ready within the original window deadline'}
    $result.observation=Snapshot $tag
   }
   elseif($cmd.action -in @('fill','send')){
    $w=RootWindow;[uint32]$fg=0;[CaseJob]::GetWindowThreadProcessId([CaseJob]::GetForegroundWindow(),[ref]$fg)|Out-Null;if($fg -ne $nativePid){throw 'App is not foreground; refusing input'}
    $found=@(Nodes $w.element|Where-Object runtime_id -eq $cmd.runtime_id);if($found.Count -ne 1 -or -not $found[0].enabled -or $found[0].offscreen){throw 'Native control identity unavailable'}
    $pat=$null;$el=$found[0].element
    if($cmd.action -eq 'fill'){
      if($el.Current.ControlType -ne [Windows.Automation.ControlType]::Edit -or -not $el.TryGetCurrentPattern([Windows.Automation.ValuePattern]::Pattern,[ref]$pat)){throw 'Composer value pattern unavailable'}
      if($pat.Current.Value -ne '' -or $cmd.text -notmatch '^Run the offline release validation task on Windows (arm64|amd64)\.$'){throw 'Unexpected draft at input admission'}
      $b=$el.Current.BoundingRectangle
      $point=[CaseJob+POINT]::new()
      $point.x=[int]($b.Left+$b.Width/2)
      $point.y=[int]($b.Top+$b.Height/2)
      if([CaseJob]::GetAncestor([CaseJob]::WindowFromPoint($point),2) -ne $w.handle){throw 'Composer hit point has a different owner'}
      if(-not [CaseJob]::SetCursorPos($point.x,$point.y)){throw 'Cannot point to the verified composer'}
      if([CaseJob]::GetAncestor([CaseJob]::WindowFromPoint($point),2) -ne $w.handle){throw 'Composer point owner changed'}
      [CaseJob]::mouse_event(2,0,0,0,[UIntPtr]::Zero)
      [CaseJob]::mouse_event(4,0,0,0,[UIntPtr]::Zero)
      $focusDeadline=$started.Elapsed.TotalSeconds+.75
      do{
        $focus=[Windows.Automation.AutomationElement]::FocusedElement
        $focusId=if($focus){$focus.GetRuntimeId() -join '.'}
        if($focusId -eq $cmd.runtime_id){break}
        Start-Sleep -Milliseconds 50
      }while($started.Elapsed.TotalSeconds -lt $focusDeadline)
      [CaseJob]::GetWindowThreadProcessId([CaseJob]::GetForegroundWindow(),[ref]$fg)|Out-Null
      $result.input_guard=@{focus_id=$focusId;expected=$cmd.runtime_id;foreground=$fg;native=$nativePid;point=@($point.x,$point.y)}
      if($fg -ne $nativePid -or $focusId -ne $cmd.runtime_id){throw 'Composer did not receive focus'}
      $result.keyboard_attempted=$true
      $result.keyboard_events=[CaseJob]::TypeUnicode($cmd.text)
      if($result.keyboard_events -ne 2*$cmd.text.Length){throw 'Native Unicode keyboard input was incomplete'}
      $inputStart=$started.Elapsed.TotalSeconds
      $limit=$inputStart+45
      $result.polls=@()
      do{
        $result.value_readback=$pat.Current.Value
        $result.polls+=@(@{elapsed=$started.Elapsed.TotalSeconds-$inputStart;length=$result.value_readback.Length;prefix=$cmd.text.StartsWith($result.value_readback)})
        if($result.value_readback -ceq $cmd.text){break}
        Start-Sleep -Milliseconds 100
      }while($started.Elapsed.TotalSeconds -lt $limit)
      if($result.value_readback -cne $cmd.text){throw 'Native draft differs'}
    }
    else{if($el.Current.ControlType -ne [Windows.Automation.ControlType]::Button -or -not $el.TryGetCurrentPattern([Windows.Automation.InvokePattern]::Pattern,[ref]$pat)){throw 'Send invoke pattern unavailable'};$result.invoke_attempted=$true;$pat.Invoke();$result.invoked=$true}
    $result.observation=Snapshot $tag
   }elseif($cmd.action -eq 'close'){$p=Get-Process -Id $nativePid -ErrorAction SilentlyContinue;if($p){$result.window_close_requested=$p.CloseMainWindow();$null=$p.WaitForExit(3000)};$done=$true}
   else{throw 'Unknown action'}
   if($index -eq 1 -and !$result.observation.foreground_matches){throw 'Did not activate the exact application window'}
   if($index -eq 4 -and (!$result.observation.foreground_matches -or !($result.observation.nodes|Where-Object {$_.name -match 'Checking the workers|researcher|reviewer'}|Select-Object -First 1))){throw 'Native window did not display the completed mock activity'}
   $result.passed=$true;Save "$tag-receipt.json" $result
  }catch{$result.error=$_.Exception.ToString();Save "$tag-receipt.json" $result;throw}
  $index++
 }
}catch{$failed=$_.Exception.ToString();Save 'failure.json' @{error=$failed;case_id=$caseId}}
finally{
 $job.Dispose();[CaseJob]::SetThreadExecutionState([uint32]2147483648)|Out-Null
 $left=@();for($attempt=0;$attempt -lt 50;$attempt++){$left=@(Get-CimInstance Win32_Process|Where-Object {$_.ExecutablePath -and ($_.ExecutablePath.StartsWith($caseRoot+'\',[StringComparison]::OrdinalIgnoreCase) -or  $_.CommandLine -like "*$caseRoot*")});if($left.Count -eq 0){break};Start-Sleep -Milliseconds 100}
 Save 'cleanup.json' @{case_id=$caseId;native_pid=$nativePid;job_closed=$true;remaining=@($left|Select-Object ProcessId,ExecutablePath,CommandLine);passed=($left.Count -eq 0);scenario_error=$failed;elapsed_seconds=$started.Elapsed.TotalSeconds}
}
