# Screen audit (Agent B, 2026-12-28, after Update 117)

How: every page opened in a sample (dev) panel at 1280 px and 390 px wide, with screenshots. Sample data only.

## Fix first (all four fixed in Update 121, not yet tried on a real phone)
1. **Phone tables are cut off** (Players, Backups, Accounts, Audit). Columns such as time, coordinates and action buttons are off screen; you must swipe sideways and nothing says so.
2. **Backups shows "Most backups to keep: 0"** when the backup list cannot load. 0 is not an allowed value and looks like backups are turned off.
3. **Phone top bar:** Start, Restart, Stop and Kill are small icons with no words. A wrong tap is easy.
4. **Small buttons:** most pages have over 10 buttons or boxes under 32 px tall.

## Confusing
- Backups: the error "Restic backups are not configured; configure a repository and protected password file" does not say what to do.
- Mods: "the catalogue is not reachable right now" offers no retry next to the message.
- Files: "Replace" sits loosely under each Download button, so it is unclear which file it belongs to.
- World Map: one long paragraph of instructions before the map.
- Approvals: a wall of technical text for a beginner.

## Hard to read
- Several pages have text under 12 px (most on Overview and Maintenance), mainly the pixel font in labels and badges.

## Not checked
A real server, a real phone, pop-ups, an explored map, a chosen player's inventory, running jobs, the staff and viewer roles.
