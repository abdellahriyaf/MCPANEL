# Tasks, in order
1. Install Update 81 (raises limits: upload 4 GB, editor 20 MB, CurseForge zips 2 GB; adds Replace).
   Set `client_max_body_size 4g` in the nginx panel file. If limits are still too low, ask which file failed.
2. Make the GitHub repo private.
3. Dropbox: get the exact error. Redirect URI in the Dropbox app must be https://vxd-panel.duckdns.org/oauth/cloud.
   Permissions: account_info.read, files.content.read, files.content.write, files.metadata.write, sharing.write
   (press Submit, then connect again).
4. Backblaze B2: connect (Key ID + Application key). Enter credentials in the panel, never in chat.
5. Upload and restore test for MEGA, Dropbox, B2; click Restore from a cloud copy in a browser (Drive first).
6. File editing for any type (see DECISIONS.md).
7. Modded biome colours (real colours, or a stable distinct colour per unknown biome).
8. Modded block textures that look wrong: need a mod + block name or a screenshot.
9. Compatibility: pre-1.13 inventory, 1.21.5+ inventory editing, 1.13-1.15 global-palette sections,
   modded dimensions, loader/version checks.
10. Browser/server tests: staff limits, Mods tabs, real CurseForge API, My account password/2FA,
    pre-1.13 map, Biomes button, real 1.13-1.20.4 and 1.21.5 player files. Staff 2FA setup is missing.
11. Keep a copy of the restic password file off the server.
12. AI assistant design: not approved, no code. Git history: nothing found in checked repos on the server.

Update 82: cloud setup (3-5) reported working by owner; item 7 done in code (distinct colours, not real mod colours), needs owner check.
Next: item 8 (needs mod + block name) or item 9.

Update 83: item 9 done in code except 1.7 inventory, modded dimensions, global palette, loader/version checks. Needs owner check.

Update 84 (includes 83): 1.12+ is the target; 1.7 and older dropped. Delivered, not confirmed installed.

Update 85 delivered (not confirmed). Keep 1.12+ and future versions working; see docs/VERSIONS.md.

Current task list: "Next steps" in HANDOFF.md.
