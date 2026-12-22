# CLAUDE.md — aquafarbwerk (aquapx)

Context for Claude Code. This project was started in the Claude app (Cowork) and continues here.

## What this is

- A CoolerControl plugin (plugin id `aquapx`) for Aqua Computer devices: D5 Next, LEAKSHIELD, Farbwerk.
- Repo: https://github.com/Leiesoldat/aquafarbwerk (my fork; formerly named aquafabwerk).
- End goal: in effect, port aquasuite to Linux (Aqua Computer won't make one). CoolerControl's curve controllers drive the lighting, so every device's sensors, brightness and lighting channels stay exposed in CoolerControl.
- Parts: the plugin, the `aquapx` CLI, and the settings window "Aquapx Settings" (Qt).

## Environment

- Host OS: Bazzite (immutable Fedora). GPU is AMD.
- Local clone: `~/opt/aquafarbwerk`.
- Builds and compiles happen in a **Fedora distrobox**, not on the host.
- The `aquapx` CLI is installed to `~/.local/bin`.
- Running aquasuite means a full reboot into Windows, so prefer `aquapx` CLI commands over changing settings in aquasuite.
- The aquaero is currently disabled in CoolerControl after a kernel change to the d5next driver.
- My D5 Next has only the RGBpx header, USB and power connected (nothing on its fan header).
- Farbwerk: an RGB accessory on RGB output 4; no temperature sensors plugged in.

## Rules

- **PRs go only to my fork (Leiesoldat/aquafarbwerk). Never open PRs on the upstream repo it was forked from.**
- `Leiesoldat/cc-plugins` is a reference copy of CoolerControl's cc-plugins. Changes there stay in my copy and are never pushed to the original repo.
- Use **American English** in plugin, settings window and docs text (color, gray, optimized), not the upstream plugin's British spelling.
- Keep the to-do list in `claude/todo.md` and update it whenever the list changes.
- I delete branches on the GitHub website, and I've published releases there because `gh` hasn't been signed in. Ask before pushing, tagging or releasing.

## Status (as of 2026-12-22)

- **v1.1.0 released** on 2026-12-21 (PR #15 merged; v1.0.0 on 2026-12-06, PR #9).
- **Current work branch: `test/release-1.2`** (copied from `test/release-1.1`).
- D5 Next hardware testing is done.
- **Release 1.2 is feature-complete and tested on hardware**; the release candidate `v1.2.0-rc1` comes next, then the PR `test/release-1.2` → main. The to-do list (`claude/todo.md`) has the details.
- Distribution: a plugin + CLI tarball, plus the settings window as AppImages so Debian, Fedora and Arch users don't have to compile. The AppImage name stays fixed except for the version, so Gear Lever can update it.
- Settings window ships as **two AppImages: X11 (older Qt) and Wayland (newer Qt)**, as an A/B test. Download counts decide whether the Wayland one is kept.
- During development I run the distrobox-compiled Qt window, not the AppImage.

## Roadmap

### Release 1.2 (done, release candidate next)
- Profile backup and restore: the plugin's own settings and the devices' configs (needed before the 2.0 rename), with Sanoid-style schedules and pruning.
- Adjustable System Load / Gaming Load thresholds and smoothing.
- The refactors deferred from the 1.0 review (one device base, one sensor table); liquidctl pump speed steady over long runs.

### Backlog / later
- Cooling Delta (not blocking): soft sensor 1 in my aquasuite = Cooling Delta, ambient vs water. Needs the aquaero back in CoolerControl; watch for a kernel fix to the d5next driver.
- Webview settings window (`test/popout-webview`): undecided whether it stays, since the Qt window is working well. Keep it in step with UI changes in case I test it.
- Sound effects and AMBIENTpx are disabled: their audio goes through a display device (VISION, or an aquaero with a display), and VISION isn't part of the plugin.
- 2.0: rename the plugin (Akvarell) with stable device IDs, and add features beyond RGB (some CoolerControl functions in the window, first the LEAKSHIELD's alarms).
- 2.1: High Flow Next support (I don't own one yet).
- 2.0: consider rewriting the settings window from Qt6 to Rust with iced (first candidate since 2026-12-22, before that Floem). Prototype and the checks to do on Bazzite: `ui-iced/` on `test/iced-window`.
