param([Parameter(Mandatory=$true)][string]$Origin)
$ErrorActionPreference='Stop'
$ProgressPreference='SilentlyContinue'
if((Get-CimInstance Win32_ComputerSystemProduct).UUID -ne '@VM@'){throw 'Disposable CI guest identity mismatch'}
$expectedUser='@USER@'
if($env:COMPUTERNAME -ne '@HOST@' -or [Security.Principal.WindowsIdentity]::GetCurrent().Name -ne $expectedUser){throw 'Unexpected guest or interactive test account'}
if(!(Get-Process explorer -ErrorAction SilentlyContinue)){throw 'Guest desktop is unavailable'}
$root=Join-Path $PSScriptRoot 'qa-@RUN@'
$script=Join-Path $root 'native_windows_case.ps1'
function Pull($name,$path){
 & curl.exe --noproxy '*' -fsS --max-time 40 --output "$path" "$Origin/$name"
 if($LASTEXITCODE){throw "Unable to receive $name"}
}
function Push($name,$path){
 & curl.exe --noproxy '*' -fsS --max-time 40 --request POST --data-binary "@$path" "$Origin/$name"
 if($LASTEXITCODE){throw "Unable to retain $name"}
}
$summary=@{passed=$false;case_count=0;computer=$env:COMPUTERNAME;account=$expectedUser;remaining=1;id="@RUN@";vm="@VM@";rounds=@()}
try{
 if(Test-Path -LiteralPath $root){throw 'Private case root already exists'}
 New-Item -ItemType Directory -Path $root | Out-Null
 Pull 'candidate.json' "$root\candidate.json"
 if((Get-FileHash -LiteralPath "$root\candidate.json").Hash.ToLowerInvariant() -ne '@MANIFEST@'){throw 'Frozen candidate manifest digest differs'}
 Pull 'native_windows_case.ps1' $script
 if((Get-FileHash -LiteralPath $script).Hash.ToLowerInvariant() -ne '@DRIVER@'){throw 'Frozen native scenario driver digest differs'}
 $manifest=(Get-Content "$root\candidate.json" -Raw|ConvertFrom-Json).assets
 Add-Type -AssemblyName System.IO.Compression.FileSystem
 for($i=1; $i -le @ROUNDS@; $i++){
 $clock=[Diagnostics.Stopwatch]::StartNew()
 foreach($arch in @('arm64','amd64')){
  $rows=@($manifest|Where-Object arch -eq $arch);if($rows.Count -ne 1){throw 'Missing archive identity'}
  $row=$rows[0]
  if($row.source_sha -ne '@SOURCE@'){throw 'Unexpected release source'}
  $archive=Join-Path $root $row.name
  $caseRoot=Join-Path $root "$arch-r$i"
  if(Test-Path -LiteralPath $caseRoot){throw 'Case root already occupied'}
  $pinned=Join-Path $root "pinned-$arch"
  if($i -eq 1){
   Pull $row.name $archive
   if((Get-FileHash -LiteralPath $archive).Hash.ToLowerInvariant() -ne $row.sha256){throw 'Archive SHA-256 differs'}
   [IO.Compression.ZipFile]::ExtractToDirectory($archive,$pinned)
  }
  New-Item -ItemType Directory -Path $caseRoot|Out-Null
  $exe=Join-Path $caseRoot 'zwai.exe'
  [IO.File]::Copy("$pinned\zwai.exe",$exe,$false)
  if((Get-FileHash -LiteralPath $exe).Hash.ToLowerInvariant() -ne $row.exe_sha256){throw 'Executable SHA-256 differs'}
  if($i -eq 1 -and (& $exe version|Out-String).Trim() -ne 'zwai @VERSION@'){throw 'Executable version differs'}
  $exePS="$env:SystemRoot\System32\WindowsPowerShell\v1.0\powershell.exe"
  & $exePS -NoProfile -ExecutionPolicy Bypass -File $script -Arch $arch -Round $i
  $rc=$LASTEXITCODE
  $caseEvidence=Join-Path $caseRoot 'evidence'
  $bundle=Join-Path $root "$arch-$i.zip"
  Compress-Archive -Path "$caseEvidence\*" -DestinationPath $bundle
  Push "$arch-$i.zip" $bundle
  $cleanup=Get-Content "$caseEvidence\cleanup.json" -Raw|ConvertFrom-Json
  if($rc -ne 0 -or !$cleanup.job_closed -or !$cleanup.passed -or $cleanup.scenario_error -or @($cleanup.remaining).Count){throw 'Case did not pass or left owned processes'}
  # Emulated executables may remain mapped after the Job closes.
  # Wait for writable access without touching bytes. Deletion still has to succeed.
  for($probe=0; $probe -lt 20; $probe++){
   try {
    $handle=[IO.File]::Open($exe,'Open','ReadWrite','None')
    $handle.Dispose()
    break
   }catch{
    if(!$probe){$summary["busy_$arch-$i"]=$_.Exception.Message}
    Start-Sleep -Milliseconds 100
   }
  }
  $removeFailure = $null
  for($try = 1; $try -le 5 -and (Test-Path -LiteralPath $caseRoot); $try++){
   try { Remove-Item -LiteralPath $caseRoot -Recurse -Force -ErrorAction Stop }
   catch { if(!$removeFailure){$removeFailure = $_.Exception.ToString()}; Start-Sleep -Milliseconds 500 }
  }
  if(Test-Path -LiteralPath $caseRoot){throw "Case data remained after cleanup. $removeFailure"}
  if($removeFailure){$summary["cleanup_retry_$arch-$i"] = $removeFailure}
  $summary.case_count++
 }
 $summary.rounds+=$clock.Elapsed.TotalSeconds
 }
 $summary.passed=$true
 $summary.remaining=0
}catch{
 $summary.error=$_.Exception.ToString()
}finally{
 $path=Join-Path $root 'summary.json'
 $summary|ConvertTo-Json -Depth 5|Set-Content -LiteralPath $path -Encoding UTF8
 Push 'summary.json' $path
}
if(!$summary.passed -or $summary.case_count -ne (2*@ROUNDS@) -or $summary.remaining -ne 0 -or $LASTEXITCODE -ne 0){exit 1}
exit 0
