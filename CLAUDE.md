# CLAUDE.md — Akvarell (formerly aquapx)

Context for Claude Code. This project was started in the Claude app (Cowork) and continues here.

## What this is

- A CoolerControl plugin (plugin id `akvarell`; `aquapx` up to 1.x) for Aqua Computer devices: D5 Next, LEAKSHIELD, Farbwerk.
- Repo: https://github.com/Leiesoldat/akvarell (renamed 2026-12-22; formerly aquafarbwerk, before that aquafabwerk). It began as a fork of hirparak/aquapx; from 2.0 on it's independent of it (decided 2026-12-22).
- End goal: in effect, port aquasuite to Linux (Aqua Computer won't make one). CoolerControl's curve controllers drive the lighting, so every device's sensors, brightness and lighting channels stay exposed in CoolerControl.
- Parts: the plugin, the `akvarell` CLI, and the settings window "Akvarell Settings" (iced, Rust).

## Environment

- Host OS: Bazzite (immutable Fedora). GPU is AMD.
- Local clone: `~/opt/aquafarbwerk`.
- Builds and compiles happen in a **Fedora distrobox**, not on the host.
- The `akvarell` CLI is installed to `/usr/local/bin`, where only root can change it (`~/.local/bin` up to 2.2).
- Running aquasuite means a full reboot into Windows, so prefer `akvarell` CLI commands over changing settings in aquasuite.
- The aquaero is currently disabled in CoolerControl after a kernel change to the d5next driver.
- My D5 Next has only the RGBpx header, USB and power connected (nothing on its fan header).
- Farbwerk: an RGB accessory on RGB output 4; no temperature sensors plugged in.

## Rules

- **PRs go only to Leiesoldat/akvarell. Never open PRs on hirparak/aquapx**, and don't merge from it. Keep the README's Origin section and the GPL-3.0 license: they credit the original author.
- `Leiesoldat/cc-plugins` is a reference copy of CoolerControl's cc-plugins. Changes there stay in my copy and are never pushed to the original repo.
- Use **American English** in plugin, settings window and docs text (color, gray, optimized), not the upstream plugin's British spelling.
- Keep the to-do list in `claude/todo.md` and update it whenever the list changes.
- I delete branches on the GitHub website, and I've published releases there because `gh` hasn't been signed in. Ask before pushing, tagging or releasing.

## Status (as of 2027-01-02)

- **v2.1.0 released** on 2026-12-28 (PR #19): the plugin page as a full settings screen, the LEAKSHIELD's alarms on it, and the Alarm Status sensor.
- **v2.0.1 released** on 2026-12-27 (PR #18): security fix, the backup location is only set with sudo and must be a folder only root can change (`internal/aqua/backupdir.go`). v2.0.0 on 2026-12-24 (PR #17; v1.2.0 on 2026-12-22, PR #16; v1.1.0, PR #15; v1.0.0, PR #9). The repo is no longer a fork on GitHub.
- **v2.2.0 released** on 2026-12-29 (PR #20): the settings window in iced (`ui-iced/`), one AppImage for Wayland and X11.
- **v2.3.0 released** on 2027-01-02 (PR #22): the displays of the LEAKSHIELD and the D5 Next, the LEAKSHIELD's alarms in the window, and the CLI in `/usr/local/bin`.
- **Work branches: `test/release-2.4`** (from `main` at v2.3.0; the High Flow Next, which I have on order, 2027-01-02) and **`test/release-3.0`** (from `main` at v2.2.0). The full list is in `claude/todo.md` (in the claude.ai project, not in this repo).
- **The README is short on purpose**: what it is, install, build. Everything else (CLI commands, devices, backups, alarms, troubleshooting) is in the GitHub wiki, which is its own Git repo; update the page there when something changes.
- **The plugin page is a full settings screen since 2.1**, for remote and headless systems too. The settings window stays as well: I find it valuable next to the page (2026-12-28). The page talks to the plugin through CoolerControl's plugin data proxy (`internal/service/pageapi.go`).
- **The rename and the 1.x upgrade are in place** (`install.sh`, `internal/aqua/migrate.go`), and my own system was upgraded with it on 2026-12-22. "aquapx" stays only where 1.x is meant (the upgrade, old backups' names, script variables, the window's old theme setting and desktop entries).
- Distribution: a plugin + CLI tarball, plus the settings window as AppImages so Debian, Fedora and Arch users don't have to compile. The AppImage name stays fixed except for the version, so Gear Lever can update it.
- Settings window: **one AppImage for Wayland and X11** (iced, `ui-iced/`) from 2.2 on. The same file is also published under the old `-x11-` and `-wayland-` names during 2.x, so those users' updaters bring them over; drop the copies in 3.0. The A/B trial of two Qt AppImages ended with 2.1.
- During development I run the locally built window, not the AppImage.

## Roadmap

### Release 2.0 (released 2026-12-24)
- Rename to **Akvarell** (plugin, CLI, settings window, sockets, folders, release files), with a migration for existing installs. Keep the CoolerControl channel names unchanged.
- Stable device UIDs (`uid_info`: the USB serial, or the plugin's device ID if there is none), in the same release as the rename. The installer moves the saved CoolerControl settings to the new UIDs (`internal/aqua/ccmigrate.go`; `akvarell migrate --check` shows the plan without changing anything).
- LEAKSHIELD alarms: decoded 2026-12-22 (`re/PROTOCOL.md`); `akvarell ls alarms` and the plugin log's alarm messages are in (`internal/aqua/leakshield_alarms.go`), tested on hardware with the fill level warning.
- The settings window stays Qt6.

### Release 2.1 (released 2026-12-28)
- The plugin page as a full settings screen: direct line to the plugin (done), a tab per device in the window's layout with changes applied on their own (D5 Next, LEAKSHIELD and Farbwerk done), and the LEAKSHIELD alarms (done; `internal/service/pagealarms.go`; on the page only until 2.3).
- Active LEAKSHIELD alarms in CoolerControl (done): the read-only "Alarm Status" sensor (0 no data, 1 no alarm, 5 warning, 10 alarm), which the user makes one CoolerControl alert on.

### Release 2.2 (released 2026-12-29)
- Settings window rewrite from Qt6 to iced (Rust), in `ui-iced/`. Done and passed on my system; the Qt window's code (`ui-qt/`) was removed on 2026-12-29 and stays in the Git history (last in 5124ce0).

### Release 2.3 (released 2027-01-02)
- The LEAKSHIELD's alarms in the settings window (`ui-iced/src/alarms.rs`). The settings socket can be used by any program of the user's, so the plugin asks polkit for a password for each set of changes, restores included (`internal/service/approve.go`, `polkit/`).
- The displays of the LEAKSHIELD and the D5 Next (done): Display tabs in the window (`ui-iced/src/display.rs`, `pictures.rs`) and on the page, `akvarell ls display` and `akvarell d5 display`; decoded in `re/PROTOCOL.md`, in `internal/aqua/leakshield_display.go`, `leakshield_texts.go`, `leakshield_pictures.go`, `d5next_display.go`. Aqua Computer's pictures aren't shipped. **Keep aquasuite's pace with the LEAKSHIELD** (0.6 s before a save, 2 s after it): without it, it stopped answering until a USB reset (2026-12-31).
- The CLI moved to `/usr/local/bin` (done).

### Release 2.4
- The High Flow Next, once mine is in the loop: its lighting effects, its display, a tab in the window and on the page, and the fix for #14 tested on hardware. First `akvarell hfn probe`, before aquasuite or Akvarell changes anything on it; then the captures (`claude/high-flow-next-checklist.md` in the claude.ai project).

### Release 3.0 (idea)
- Go backend to Rust, after the iced window has proved out.

### Waiting for CoolerControl
- The plugin creates the alert on the LEAKSHIELD's Alarm Status by itself ("option B", decided 2026-12-28). **Depends on CoolerControl's planned UI flow for granting tokens to plugins**; not before that's released.
- Installing Akvarell from CoolerControl's UI (likely 5.3.0): needs a new manifest and packaging, once codifryed publishes the format.
- Test with the next CoolerControl release: its new plugin device UIDs. Until then don't change the plugin ID, `uid_info` or the device names.

### Backlog / later
- Cooling Delta (not blocking): soft sensor 1 in my aquasuite = Cooling Delta, ambient vs water. Needs the aquaero back in CoolerControl; watch for a kernel fix to the d5next driver.
- Webview settings window (`test/popout-webview`): undecided whether it stays, since the settings window is working well. Keep it in step with UI changes in case I test it.
- Sound effects and AMBIENTpx are disabled: their audio goes through a display device (VISION, or an aquaero with a display), and VISION isn't part of the plugin.
