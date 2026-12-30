param([Parameter(Mandatory)][string]$Server, [Parameter(Mandatory)][string]$Key)
$ErrorActionPreference = 'Stop'
$dir = Join-Path $HOME 'mc-backups'
New-Item -ItemType Directory -Force $dir | Out-Null
Copy-Item "$PSScriptRoot\pc-backup.ps1" $dir -Force
Unblock-File "$dir\pc-backup.ps1"
$action = New-ScheduledTaskAction -Execute 'conhost.exe' -Argument "--headless powershell.exe -NoProfile -WindowStyle Hidden -ExecutionPolicy Bypass -File `"$dir\pc-backup.ps1`" -Server $Server -Key `"$Key`""
$hourly = New-ScheduledTaskTrigger -Once -At (Get-Date).AddHours(1) -RepetitionInterval (New-TimeSpan -Hours 1) -RepetitionDuration (New-TimeSpan -Days 3650)
$logon = New-ScheduledTaskTrigger -AtLogOn -User "$env:USERDOMAIN\$env:USERNAME"
$settings = New-ScheduledTaskSettingsSet -StartWhenAvailable -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit (New-TimeSpan -Hours 2)
Register-ScheduledTask -TaskName 'Minecraft PC backup' -Action $action -Trigger $hourly, $logon -Settings $settings -Force | Out-Null
Start-ScheduledTask -TaskName 'Minecraft PC backup'
"PC BACKUP SCHEDULED. Files go to $dir"
