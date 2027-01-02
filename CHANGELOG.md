# Changelog

## 2.4.0 (in progress)

### New
- `akvarell hfn probe` saves the High Flow Next's settings as they are, without changing anything.

## 2.3.0

### New
- **The LEAKSHIELD's alarms in the settings window:** its tab now has Lighting and Alarms, with the
  same settings as the plugin page. Apply lists the changes, and your desktop asks for a password
  before they're made. An active alarm shows at the top of every tab.
- **The displays of the LEAKSHIELD and the D5 Next**, in the settings window and on the plugin page: a
  Display tab for each.
  - LEAKSHIELD: brightness, time per page, rotation and inversion, and its ten pages with their
    templates, texts, icons and data sources. The tab shows the picture that's on the display, and
    texts can be renamed.
  - **Your own icons and logo on the LEAKSHIELD:** draw them in the Display tab, or choose an image,
    which is fitted to the size. The original pictures are kept and can be put back.
  - D5 Next: the same settings, units, the four charts and which pages are shown, drawn with live
    readings, power, voltage and current included.
  - In the CLI: `akvarell ls display` and `akvarell d5 display`.

### Changed
- Restoring a backup also puts back the display settings of the D5 Next and the LEAKSHIELD, with the
  LEAKSHIELD's texts, logo and icons.
- The plugin log says when the LEAKSHIELD's alarms are watched again after it was off the USB bus.

### Security
- **The `akvarell` command is installed to `/usr/local/bin`**, where only root can change it, and the
  installer removes the old copy from `~/.local/bin`. It's run with `sudo`, so any program of yours
  that replaced the old copy would have become root. If a script or shortcut of yours uses the old
  path, change it.
- **Changes to the LEAKSHIELD's alarms from outside CoolerControl need a password.** Any program you
  run can use the settings window's connection to the plugin, so the plugin asks polkit, and each
  password covers only the changes named in the dialog.
- **Restoring a backup from the settings window could change the alarms without a password.** If the
  alarms in the backup are different, it now asks too; without the password the rest is restored
  and the alarms stay as they are. The backups themselves can only be written by the plugin, so a
  program could only bring back alarm settings you had before.

## 2.2.0

### New
- **A new settings window**, rewritten from Qt to Rust ([iced](https://iced.rs)). It does what the
  old one did and looks much the same, and the download is only about 8 MB. It saves only the
  settings you changed, so it no longer overwrites changes made on the plugin page or a restored
  backup.
- **The Farbwerk's modes are chosen from a list with previews** in the window too, as for the other
  devices.
- **Copy settings from** on the D5 Next copies the effect's own settings too, not only the mode and
  its colors (settings window).
- **One AppImage instead of two:** `akvarell-settings-<version>-x86_64.AppImage` runs on Wayland and
  X11. During 2.x it's also published under the old `-x11-` and `-wayland-` names, so an
  installed AppImage updates to the new window.

### Changed
- The "System" theme is light or dark like the desktop, without Plasma's own colors.
- Building the settings window from source needs Rust 1.88 or newer instead of Qt. If you built the
  old one yourself, remove `~/.local/bin/akvarell-settings-qt` and its menu entry.

### Fixed
- The plugin page said "Unsaved changes" for a moment after some changes on the device tabs, which
  save on their own.

## 2.1.0

### New
- **The plugin page talks to the plugin directly** through CoolerControl's plugin data proxy
  (CoolerControl 4.2 or newer), so it works fully in a browser, on another computer and on a
  machine without a desktop: live readings, settings applied as soon as they're saved, and
  answers at once for the log, backups and USB resets. The plugin accepts only root (as
  CoolerControl runs) on the port this uses, 127.0.0.1:11995. If the direct line isn't
  available, the page works as before.
- **The plugin page has a tab per device** that looks and works like the settings window: mode list
  with previews, color wheel, LED row, data source, every effect setting, Strips and brightness,
  and for the Farbwerk each output's temperature range, strip type, refresh speed and fading
  effect with its curve. Changes apply on their own, and it all fits a phone's screen.
- **LEAKSHIELD alarms on the plugin page:** the leak, fill level and system alarms' limits, actions
  and buzzer, written when you press Apply. An active alarm shows at the top of every tab, and the
  LEAKSHIELD's readings include the fill level.
- **Alarm Status**, a sensor on the LEAKSHIELD in CoolerControl, for an alert on its alarms: 0 no data,
  1 no alarm, 5 warning, 10 alarm. The [wiki](https://github.com/Leiesoldat/akvarell/wiki/LEAKSHIELD-Alarms#an-alert-in-coolercontrol) says how to set the alert up.
- The plugin log on the page fills the page's height and goes back up to 1000 lines (200 before).

### Fixed
- The page offers the settings window only when the machine with the devices has a desktop it
  can open on. It went by the address before, which was wrong through an SSH tunnel.

## 2.0.1

A security update: **update from 1.2.0 or 2.0.0.**

### Security
- **The backup location could be used by a local user to become root.** Any program running as the
  desktop user could make the plugin, which runs as root, write and read backups in a folder of its
  choosing. Found and reported by codifryed (CoolerControl).
  - The location is now set only with `sudo` (`sudo ~/.local/bin/akvarell backup set path=…`), like
    the scripts; the settings window and the plugin page show it. Presets can't set either.
  - It must be a folder that only root can change, along with every folder above it, e.g.
    `/var/backups/akvarell`. Links in the backup folder aren't followed.

### Changed
- **If your backups are in a folder of your own** (set in the window or on the page), new ones go to
  the plugin's folder from now on, and the plugin log says so. The old ones stay where they are; to
  restore one, copy it to `/var/lib/coolercontrol/plugins/akvarell/backups/` with `sudo`.

### Fixed
- A plugin built from source showed version 0.1.0 in CoolerControl; it now shows the version it
  belongs to. The released downloads were right already.

## 2.0.0

### Changed
- **aquapx is now Akvarell** (Norwegian for "watercolor"): the plugin, the CLI (`akvarell`), the
  settings window (Akvarell Settings) and the release files. Installing it over 1.x moves the
  settings and backups along; see [Upgrading from aquapx](https://github.com/Leiesoldat/akvarell/wiki/Installation#upgrading-from-aquapx-1x). The 1.x settings window
  can't talk to the new plugin and doesn't update itself to the new name: download the new one.
- **Akvarell is a project of its own from 2.0 on** and no longer follows the original aquapx, which
  it began as a fork of.
- **Stable device IDs in CoolerControl.** The plugin sends each device's USB serial, so a missing
  device no longer changes the IDs of the others. The devices get new IDs once; the installer
  moves the settings saved in CoolerControl for them.
- The settings window grows to at most 75 % of the display's height on its own (the Backups tab
  could fill the whole height); longer tabs scroll, and a size you set yourself is kept.

### New
- **LEAKSHIELD alarms** in the CLI: `akvarell ls alarms` shows the leak, fill level and system
  alarm settings and which alarms are active, and changes them (triggers, actions, buzzer). The
  plugin log says when an alarm starts and ends.
- Backups restore the LEAKSHIELD's alarm settings too; `akvarell ls alarms restore <backup>`
  puts back only those.
- `akvarell migrate --check` shows what the upgrade would change, without changing anything.

### Known issues
- After a Farbwerk USB reset that gives it new device numbers, CoolerControl's liquidctl part
  can log "some temp sensors cannot be read" every second until coolercontrold restarts.
- The LEAKSHIELD's leak alarms are decoded from aquasuite's settings but weren't triggered for
  real; the fill level warning was, and worked. The alarms aren't in the settings window yet.

## 1.2.0

### New
- **Profile backup and restore.** Back up aquapx's settings and the configs of the devices it
  touches into one JSON file, and restore them, from the settings window's Backups tab, the
  plugin page or the CLI (`aquapx backup`, `aquapx restore`). A restore puts everything back
  at once but only the parts aquapx owns on the devices (the D5 Next's pump and fan settings
  stay as they are), and takes a backup first so it can be undone.
- **Scheduled backups like Sanoid's:** frequently, hourly, daily, weekly, monthly and yearly
  levels with their own counts and times, pruning, skip unchanged, presets, scripts (root-owned,
  set only with sudo), monitoring, and a choice of location. Default: 4 weekly and 6 monthly.
- The backup and restore actions share the device lock, so they never write over the plugin
  or the CLI.
- **Adjustable System Load and Gaming Load:** the busy threshold and how many seconds the load
  is averaged over, per mode, in the settings window and on the plugin page (defaults: CPU 50%,
  GPU 20%, 8 s). The Farbwerk now averages over the same 8 s as the other devices (it was
  about 3 s), so its outputs switch together with them.

### Changed
- The four devices share one piece of code for opening the device and reading, checking and
  writing its config, and every sensor is read from one table, for Blend modes and on-device
  data sources alike. Nothing changes in use; error messages now read the same on every device.

### Fixed
- The settings window's D5 Next data source picker listed Soft. Sensor 1–8 twice (a grayed-out
  set left over from before 1.1); each is now listed once.

### Known issues
- After a Farbwerk USB reset that gives it new device numbers, CoolerControl's liquidctl part
  can log "some temp sensors cannot be read" every second until coolercontrold restarts.
- CoolerControl gives plugin devices new IDs when one of them is missing (for example the D5
  Next unplugged), so their CoolerControl settings don't apply until it's back. Stable IDs come
  with 2.0.

## 1.1.0

### New
- **Software sensors.** The plugin feeds the D5 Next's eight software sensors and the
  Farbwerk's four once a second, each from a source you choose in the settings window or on the
  plugin page: the CPU or GPU temperature or any hwmon temperature (none by default). Effects on
  the D5 Next can follow them as Soft. Sensor 1–8; the Farbwerk's Software Sensor 1–4 modes
  follow its four. The CLI can feed the D5 Next's too (`aquapx d5 softsensor`).
- **System Load and Gaming Load.** Two modes on every output: System Load follows the CPU (busy
  at 50 %, white / orange #FF6600), Gaming Load follows the GPU (busy at 20 %, white / purple
  #6600FF). Both colors can be changed per output. Outputs set to 1.0's System Load (which
  followed the GPU) now show Gaming Load. On the Farbwerk they use software sensors 3 and 4.
- **Settings window, as aquasuite shows it:**
  - The LED row shows Color Switch, Bar Graph and Color Gradient live: the color at the reading,
    the bar filled up to it (with ranges, fade and peak), the gradient along the strip, turning
    with Rotation.
  - The ranges are drawn as a bar in their colors, with a handle per limit to drag and the
    selected range underlined.
  - Color lists add red at the end, remove the selected color, and keep aquasuite's minimum
    and maximum (Color Change and Color Sequence take at least 2 colors).
  - The color picker edits the effect's own colors in place (no color dialog).
  - The Farbwerk's color wheel and temperature range show its colors blended up the hues, as
    it blends them, with "Color 1 at" / "Color 2 at" fields.
  - A warning above Rotation 20: fast rotation flashes and can trigger seizures in people with
    photosensitive epilepsy.
  - The window sizes itself to the tab shown, without scroll bars.
- **Devices that leave the USB bus** (a reset, a replugged cable) are opened again on their own;
  no plugin restart needed.
- **Reset USB** waits until the device is back before answering.
- **A lock shared between programs:** each change to a device takes an exclusive lock on its
  hidraw node, so the plugin and the CLI can't undo each other's change.
- Window saves are applied at once; the plugin log says where each setting came from (the
  settings window, the plugin page or the settings file).

### Fixed
- #10: the plugin is no longer dropped by CoolerControl at start when the D5 Next is missing.
- #11: the Farbwerk is never written a config that wasn't read from it (no built-in template).
- #12: a D5 Next config write the pump refuses is redone on a fresh read, so a pump or fan duty
  set meanwhile isn't undone.
- #13: the plugin page's Reset USB buttons work inside CoolerControl.
- #14: a dark color or black no longer removes the High Flow Next's flow spinner (not tested on
  hardware).

### Known issues
- After a Farbwerk USB reset that gives it new device numbers, CoolerControl's liquidctl part
  can log "some temp sensors cannot be read" every second until coolercontrold restarts.
- CoolerControl gives plugin devices new IDs when one of them is missing (for example the D5
  Next unplugged), so their CoolerControl settings don't apply until it's back. Stable IDs come
  with 2.0.

## 1.0.0

First release: the D5 Next, LEAKSHIELD and Farbwerk in CoolerControl and the settings window,
tested on hardware; the settings window as two AppImages (X11 and Wayland).
