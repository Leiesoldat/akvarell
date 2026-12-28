# CLAUDE.md — Akvarell (formerly aquapx)

Context for Claude Code. This project was started in the Claude app (Cowork) and continues here.

## What this is

- A CoolerControl plugin (plugin id `akvarell`; `aquapx` up to 1.x) for Aqua Computer devices: D5 Next, LEAKSHIELD, Farbwerk.
- Repo: https://github.com/Leiesoldat/akvarell (renamed 2026-12-22; formerly aquafarbwerk, before that aquafabwerk). It began as a fork of hirparak/aquapx; from 2.0 on it's independent of it (decided 2026-12-22).
- End goal: in effect, port aquasuite to Linux (Aqua Computer won't make one). CoolerControl's curve controllers drive the lighting, so every device's sensors, brightness and lighting channels stay exposed in CoolerControl.
- Parts: the plugin, the `akvarell` CLI, and the settings window "Akvarell Settings" (Qt).

## Environment

- Host OS: Bazzite (immutable Fedora). GPU is AMD.
- Local clone: `~/opt/aquafarbwerk`.
- Builds and compiles happen in a **Fedora distrobox**, not on the host.
- The `akvarell` CLI is installed to `~/.local/bin`.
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

## Status (as of 2026-12-22)

- **v1.2.0 released** on 2026-12-22 (PR #16; v1.1.0 on 2026-12-21, PR #15; v1.0.0 on 2026-12-06, PR #9).
- **Current work branch: `test/release-2.0`** (from `main` at v1.2.0). Findings and first tasks are in `claude/release-2.0.md`, the full list in `claude/todo.md` (both in the claude.ai project, not in this repo).
- **Release 2.0 is feature-complete and tested on hardware**; the release candidate `v2.0.0-rc1` comes next, then the PR `test/release-2.0` → main.
- **The rename and the 1.x upgrade are in place** (`install.sh`, `internal/aqua/migrate.go`), and my own system was upgraded with it on 2026-12-22. "aquapx" stays only where 1.x is meant (the upgrade, old backups' names, script variables, the window's old theme setting and desktop entries).
- Distribution: a plugin + CLI tarball, plus the settings window as AppImages so Debian, Fedora and Arch users don't have to compile. The AppImage name stays fixed except for the version, so Gear Lever can update it.
- Settings window ships as **two AppImages: X11 (older Qt) and Wayland (newer Qt)**, as an A/B test. Download counts decide whether the Wayland one is kept.
- During development I run the distrobox-compiled Qt window, not the AppImage.

## Roadmap

### Release 2.0 (done, release candidate next)
- Rename to **Akvarell** (plugin, CLI, settings window, sockets, folders, release files), with a migration for existing installs. Keep the CoolerControl channel names unchanged.
- Stable device UIDs (`uid_info`: the USB serial, or the plugin's device ID if there is none), in the same release as the rename. The installer moves the saved CoolerControl settings to the new UIDs (`internal/aqua/ccmigrate.go`; `akvarell migrate --check` shows the plan without changing anything).
- LEAKSHIELD alarms: decoded 2026-12-22 (`re/PROTOCOL.md`); `akvarell ls alarms` and the plugin log's alarm messages are in (`internal/aqua/leakshield_alarms.go`), tested on hardware with the fill level warning.
- The settings window stays Qt6.

### Release 2.1
- Settings window rewrite from Qt6 to iced (Rust); prototype on `test/iced-window`. The LEAKSHIELD alarms' window part is built there.
- Active LEAKSHIELD alarms in CoolerControl: find out what a plugin can show there.
- High Flow Next support (I don't own one yet).

### Release 3.0 (idea)
- Go backend to Rust, after the iced window has proved out.

### Backlog / later
- Cooling Delta (not blocking): soft sensor 1 in my aquasuite = Cooling Delta, ambient vs water. Needs the aquaero back in CoolerControl; watch for a kernel fix to the d5next driver.
- Webview settings window (`test/popout-webview`): undecided whether it stays, since the Qt window is working well. Keep it in step with UI changes in case I test it.
- Sound effects and AMBIENTpx are disabled: their audio goes through a display device (VISION, or an aquaero with a display), and VISION isn't part of the plugin.
