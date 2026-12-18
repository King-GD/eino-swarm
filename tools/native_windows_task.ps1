$ErrorActionPreference='Stop'
$ProgressPreference='SilentlyContinue'
if((Get-CimInstance Win32_ComputerSystemProduct).UUID -ne '@VM@'){throw 'Disposable CI guest identity mismatch'}
$machine=Get-CimInstance Win32_ComputerSystem
$account=$machine.UserName
if($machine.SystemType -notmatch 'ARM64' -or !(Get-NetAdapter -Physical|Where-Object {$_.Status -eq 'Up' -and $_.MacAddress -eq '@MAC@'})){throw 'Unexpected test machine'}
if((Get-Process zwai -ErrorAction SilentlyContinue) -or (Get-Process LogonUI -ErrorAction SilentlyContinue)){throw 'Test desktop is locked or already occupied'}
$root=Join-Path $env:ProgramData 'zwai-@RUN@';$task='zwai-@RUN@'
if($env:COMPUTERNAME -ne '@HOST@' -or $account -ne '@USER@' -or !(Get-Process explorer -ErrorAction SilentlyContinue)){throw 'Interactive console unavailable'}
if('@MODE@' -eq 'finish'){
 for($i=0; $i -lt 30; $i++){
  $job=Get-ScheduledTask -TaskName $task
  if($job.State -ne 'Running'){break}
  Start-Sleep -Milliseconds 250
 }
 if($job.State -eq 'Running' -or $job.State -ne 'Ready' -or !$job.Actions.Arguments.Contains("$root\native_windows_batch.ps1") -or (Get-ScheduledTaskInfo -TaskName $task).LastTaskResult -ne 0){throw 'Unsettled guest task'}
 $report=Get-Content "$root\qa-@RUN@\summary.json" -Raw|ConvertFrom-Json
 if(!$report.passed -or $report.id -ne '@RUN@' -or $report.remaining -ne 0){throw 'Unsettled guest data'}
 Unregister-ScheduledTask -TaskName $task -Confirm:$false
 Remove-Item -LiteralPath $root -Recurse -Force
 if(Test-Path $root){throw 'Guest root remains'}
 Write-Output '@RUN@'
 exit 0
}
if((Test-Path $root) -or (Get-ScheduledTask -TaskName $task -ErrorAction SilentlyContinue)){throw 'Private QA state already exists'}
New-Item -ItemType Directory $root|Out-Null
$acl=Get-Acl $root
$rule=[Security.AccessControl.FileSystemAccessRule]::new($account,'Modify','ContainerInherit,ObjectInherit','None','Allow')
$acl.AddAccessRule($rule);Set-Acl $root $acl
$script=Join-Path $root 'native_windows_batch.ps1'
& curl.exe --noproxy '*' -fsS --max-time 20 --output "$script" '@ORIGIN@/native_windows_batch.ps1'
if($LASTEXITCODE -or (Get-FileHash -LiteralPath $script).Hash.ToLowerInvariant() -ne '@DIGEST@'){throw 'Standalone driver SHA-256 differs'}
$shell="$env:SystemRoot\System32\WindowsPowerShell\v1.0\powershell.exe"
$argument="-NoProfile -ExecutionPolicy Bypass -File `"$script`" -Origin '@ORIGIN@'"
$argument=$argument.Replace("'","")
$action=New-ScheduledTaskAction -Execute $shell -Argument $argument
$principal=New-ScheduledTaskPrincipal -UserId $account -LogonType Interactive -RunLevel Limited
Register-ScheduledTask -TaskName $task -Action $action -Principal $principal|Out-Null
Start-ScheduledTask -TaskName $task
Write-Output '@RUN@'
