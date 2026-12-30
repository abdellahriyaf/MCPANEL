# Remove the old server address from git history

This rewrites history. Do it on the PC that has the git repository, with no uncommitted work.

```powershell
pip install git-filter-repo
git clone --mirror <your repository URL> history-backup.git
git clone <your repository URL> clean
cd clean
Set-Content ..\replace.txt "OLD_SERVER_ADDRESS==>SERVER_IP"
git filter-repo --replace-text ..\replace.txt
git log --all -S "OLD_SERVER_ADDRESS" --oneline
```

The last command should print nothing. Then add the remote again and push:

```powershell
git remote add origin <your repository URL>
git push --force --all
git push --force --tags
```

Delete old clones afterwards. The hosting site may keep old commits cached; keep the repository private.
