<script>
  import pack from '../../../scripts/pc-backup/mcpanel-pack.py?raw';
  import serverSetup from '../../../scripts/pc-backup/install-server.sh?raw';
  import pcSetup from '../../../scripts/pc-backup/install-pc.ps1?raw';
  import pcBackup from '../../../scripts/pc-backup/pc-backup.ps1?raw';
  const files = [['mcpanel-pack.py', pack], ['install-server.sh', serverSetup], ['install-pc.ps1', pcSetup], ['pc-backup.ps1', pcBackup]];
  const link = (body) => `data:application/octet-stream,${encodeURIComponent(body)}`;
  let login = `ubuntu@${window.location.hostname}`, key = 'my-key.key';
  $: keyPath = `"$HOME\\Downloads\\${key}"`;
  $: upload = `cd $HOME\\Downloads
ssh -i ${keyPath} ${login} "mkdir -p pc-setup"
scp -i ${keyPath} mcpanel-pack.py install-server.sh ${login}:pc-setup/
ssh -i ${keyPath} ${login} "sudo sh pc-setup/install-server.sh"`;
  $: schedule = `cd $HOME\\Downloads
powershell -ExecutionPolicy Bypass -File .\\install-pc.ps1 -Server ${login} -Key ${keyPath}`;
  $: manual = `scp -r -i ~/Downloads/${key} ${login}:mc-backups ~/mc-backups`;
  export let inst; export let owner = false;
  const mine = [
    ['Download the newest server backup to your PC now', "Start-ScheduledTask -TaskName 'Minecraft PC backup'"],
    ['See what the PC backup did', 'Get-Content "$HOME\\mc-backups\\log.txt" -Tail 10'],
    ['Open the folder with your PC backups', 'explorer "$HOME\\mc-backups"'],
  ];
  const keepCommand = `$n = 5
$t = Get-ScheduledTask -TaskName 'Minecraft PC backup'
$a = New-ScheduledTaskAction -Execute $t.Actions[0].Execute -Argument (($t.Actions[0].Arguments -replace ' -Keep \\d+', '') + " -Keep $n")
Set-ScheduledTask -TaskName 'Minecraft PC backup' -Action $a | Out-Null`;
</script>
<div class="card" role="region" aria-label="Downloads and commands">
  <h2>Downloads and commands</h2>
  <p><a class="mc-btn mc-btn-primary" href={`/api/instances/${inst.id}/live/history?range=today`} download="performance-today.json">Download today's performance log</a></p>
  <p class="mute">TPS, memory and CPU load since midnight, averaged, as a JSON file.</p>
  {#if owner}
    <details>
      <summary>How to download a backup and set how many are kept</summary>
      <h3>One server backup, from this page</h3>
      <ol><li>Press Download next to the backup in the list.</li><li>Your browser saves a .zip file in Downloads.</li><li>Open the .zip. The server folder is inside, under srv.</li></ol>
      <h3>How many this page keeps</h3>
      <ol><li>Type a number in "Most backups to keep".</li><li>Press Save limit.</li></ol>
    </details>
    <details>
      <summary>Automatic copy to your own computer: what it is and how to set it up</summary>
      <p>If the server is lost, backups kept on it are lost too. This keeps a copy on your computer. The server packs your worlds once a day, and your computer fetches the newest pack when you sign in and every hour while it is on.</p>
      <p>You need the server's login, its SSH key file in your Downloads folder, and a server running Ubuntu with the login "ubuntu".</p>
      <p><label for="login">Server login (user@address)</label> <input id="login" bind:value={login}></p>
      <p><label for="keyfile">Name of your key file in Downloads</label> <input id="keyfile" bind:value={key}></p>
      <h3>Windows</h3>
      <ol>
        <li>Download these four files into your Downloads folder. If a name gets a number like (1), delete the old copy and download again.
          <p>{#each files as [name, body]}<a class="mc-btn xs" href={link(body)} download={name}>{name}</a> {/each}</p></li>
        <li>Open the Start menu, type PowerShell and open it.</li>
        <li>Set up the server. Paste this. It should end with SERVER BACKUP READY.<pre class="log">{upload}</pre></li>
        <li>Set up your PC. Paste this. It should say PC BACKUP SCHEDULED.<pre class="log">{schedule}</pre></li>
        <li>Wait a few minutes, then check. You want a line with "downloaded".<pre class="log">{mine[1][1]}</pre></li>
      </ol>
      <h3>Everyday use</h3>
      <p>Nothing to do: it runs by itself. A file named MC-BACKUP-WARNING.txt on your Desktop means no fresh copy for 3 days.</p>
      {#each mine as [what, command]}<p>{what}</p><pre class="log">{command}</pre>{/each}
      <p>Your PC keeps 2 copies. To change that, change 5 to your number and paste:</p>
      <pre class="log">{keepCommand}</pre>
      <h3>Mac or Linux</h3>
      <p>There is no automatic schedule yet. Do the server setup above from a terminal (use ~/Downloads/ in place of $HOME\Downloads\), then run this whenever you want a copy. This has not been tested.</p>
      <pre class="log">{manual}</pre>
      <h3>No computer of your own</h3>
      <p>Use the Download button next to a backup and keep the .zip somewhere safe.</p>
      <h3>If you need to restore</h3>
      <p>Do not delete anything on the server or PC first. A set is core.tar.gz and regions.tar.gz from one folder under mc-backups\sets, plus the extras file named in its manifest.txt. The full steps are in docs/RESTORE-FROM-PC.md in the panel's download.</p>
    </details>
  {/if}
</div>
