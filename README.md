## Development Disclaimer

Code development utilizes Anthropic's Claude LLM. I'm not a developer so I can only verify
code generation through actual personal system usage. Please review the code commits before
utilizing this plugin on your system. I'm not responsible if something breaks in your
environment.

# Akvarell

Linux RGB control for **Aquacomputer** devices, as a **CoolerControl device-service plugin**
(lighting from the CoolerControl UI) and a **CLI**. It drives the Aquacomputer RGB that
`liquidctl` and OpenRGB don't.

| Device | USB ID | Lighting |
|---|---|---|
| **D5 Next** pump | `0c70:f00e` | Pump ring + RGBpx LED output: aquasuite's effects with their settings and data sources, Strips switch, brightness |
| **LEAKSHIELD** | `0c70:f014` | aquasuite's effects (incl. Color Gradient) with their settings and data sources, Strips switch, brightness |
| **Farbwerk** (original, 4 outputs) | `0c70:f00a` | Per-output modes incl. CPU/GPU temperature, fading and output options, All on/off |
| **High Flow Next** | `0c70:f012` | Flow indicator color (untested: no High Flow Next to test with yet) |

Akvarell brings aquasuite's lighting to Linux: set an output from CoolerControl (its curves and
profiles can drive it), or in the **settings window**, which lays each device out like
aquasuite. What changed in each release is in [CHANGELOG.md](CHANGELOG.md).

Sensors (temperatures, pump speed, pressure) keep coming from the kernel
`aquacomputer_d5next` driver; Akvarell only adds the lighting and the LEAKSHIELD's alarm settings.

> **High Flow Next: not tested on hardware.** The developer doesn't have a High Flow Next at
> the moment, so its support is written from captures and code review only. That includes
> the fix for [#14](https://github.com/Leiesoldat/akvarell/issues/14) (a dark color or
> black removed the flow spinner for good): it passes its unit tests, but it can't be
> confirmed until it's demonstrated on a real High Flow Next. If you have one, please report
> how it behaves.

## Install

### From a release (no compiling)

Download from the [releases](https://github.com/Leiesoldat/akvarell/releases):

- **`akvarell-<version>-linux-x86_64.tar.gz`**: the CoolerControl plugin and the `akvarell` CLI.
  Unpack it and, from the unpacked folder, run `sudo bash install.sh` as your normal user
  (not from a root shell: the script installs the CLI and the settings socket for you).
- **The settings window**, as one of two AppImages (pick one):
  - **`akvarell-settings-wayland-<version>-x86_64.AppImage`**: for Wayland desktops (KDE
    Plasma, GNOME, ...). A newer Qt (6.8) running natively on Wayland: sharp at fractional
    scaling (125 %, 150 %) and comes to the front when the plugin page opens it. Falls back
    to X11 where there's no Wayland.
  - **`akvarell-settings-x11-<version>-x86_64.AppImage`**: for X11 desktops and older systems
    (Qt 6.2; on a Wayland desktop it runs through XWayland).

  Put it in `~/AppImages` (or let [Gear Lever](https://flathub.org/apps/it.mijorus.gearlever)
  manage it there; it keeps each one updated from the releases on its own track) or
  `~/Applications`, and make it executable. Keep just one: the plugin page's **Open Settings
  Window** button finds it there. `QT_QPA_PLATFORM=xcb` makes the Wayland one use X11.

Built on Ubuntu 22.04, so they run on current Debian, Fedora (including Atomic desktops such
as Bazzite) and Arch; every release's AppImages are started on Debian 12, Fedora and Arch
before they're published (the Wayland one on a Wayland compositor too). They don't need
libfuse2. Like all AppImages they use the system's OpenGL (libglvnd), Wayland and text
libraries (harfbuzz, fontconfig), which every desktop has.

### Upgrading from aquapx (1.x)

Akvarell is the new name of aquapx, from 2.0 on. Install it the same way, with your devices
connected and the CoolerControl window closed: `install.sh` finds the 1.x install and

- backs up first: the plugin's settings and the devices (a `premigration` backup), CoolerControl's
  own backup, and a copy of every CoolerControl file it changes
  (`coolercontrol-originals-...` in the plugin's folder);
- moves the plugin's folder with its settings and backups to the new name, and removes the old
  service and the old `aquapx` command;
- moves the lighting, modes and names you set in CoolerControl for these devices along.
  CoolerControl sees them as new devices, because they now have IDs that stay the same when
  another device is missing.

If something doesn't match, it changes nothing and says what. If a device you no longer have is
in the way, use `sudo bash install.sh --without-missing`. To see beforehand what would change:
`sudo bin/akvarell migrate --check`.

Then get the new settings window, since the old one can't talk to the new plugin, and remove the
old one (**Aquapx Settings**). The old AppImage doesn't update itself to the new name. Your
theme is kept. Backup scripts still get the `AQUAPX_...` variables besides the new
`AKVARELL_...` ones, but a script with the old plugin folder's path in it has to be changed.

### From source

Build both programs as your normal user, then install as root:

```
go build -o bin/akvarell-plugin ./cmd/akvarell-plugin
go build -o bin/akvarell ./cmd/akvarell
sudo bash install.sh
```

`install.sh`:
- copies the plugin and its manifest to `/var/lib/coolercontrol/plugins/akvarell/`;
- installs the `akvarell` CLI to your `~/.local/bin` (the user who ran `sudo`; a plain root
  install uses `/usr/local/bin`), so the CLI is always updated with the plugin;
- on SELinux systems (Bazzite, Fedora Atomic, …) labels the plugin `bin_t` — without that,
  systemd is denied executing a file in `/var/lib` and the plugin never starts;
- restarts `coolercontrold`, which also restarts the plugin's service (`cc-plugin-akvarell`);
- over an aquapx 1.x install, moves it to Akvarell first (above).

Use `sudo` only for `install.sh`, not for `git` or `go build`, or the checkout ends up owned
by root (git then refuses to work in it: "detected dubious ownership").

To check which build is running:

```
journalctl -u cc-plugin-akvarell.service -b | grep "starting, build" | tail -1
```

### Settings window from a test build or from source

For builds newer than the latest release, get the settings window one of two ways. Either way,
install the plugin first (above) with `sudo bash install.sh` from your own account, so the
window can use the plugin's settings socket.

**The AppImage from a test build** (no compiling). Every push to a `test/*` branch builds it
as a workflow artifact; downloading artifacts needs the GitHub CLI, signed in (`gh auth
login`; on Bazzite, `brew install gh`). Artifacts are kept for a limited time.

```
mkdir -p ~/AppImages && cd ~/AppImages
run=$(gh run list -R Leiesoldat/akvarell -b test/release-2.0 -w Release -s success -L 1 \
      --json databaseId -q '.[0].databaseId')
gh run download "$run" -R Leiesoldat/akvarell -n appimage-wayland   # or appimage-x11
chmod +x akvarell-settings-*.AppImage
./akvarell-settings-*.AppImage
```

The plugin page's **Open Settings Window** button finds it in `~/AppImages`.

**Build it in a Fedora distrobox** (on Bazzite and other Atomic desktops, where the host has no
compiler):

```
distrobox create -n akvarell -i registry.fedoraproject.org/fedora-toolbox
distrobox enter akvarell
# inside the distrobox, in your akvarell checkout (your home folder is shared):
sudo dnf install -y cmake gcc-c++ qt6-qtbase-devel
cd ui-qt
cmake -B build -S . -DCMAKE_BUILD_TYPE=Release
cmake --build build
distrobox-export --bin "$(pwd)/build/akvarell-settings-qt" --export-path ~/.local/bin
cmake --install build --component desktop --prefix ~/.local   # menu entry and icon
exit
```

Then run `akvarell-settings-qt` from the host (it starts inside the distrobox with its Qt), or use
the plugin page's button. Rebuild after `git pull` with the two `cmake` lines; the exported
command picks up the new build. A local build and the AppImage can be installed side by side:
each has its own menu entry and icon. More in [ui-qt/README.md](ui-qt/README.md).

### Device access

The plugin runs privileged. For the CLI, either use `sudo` (with the full path, since `sudo`
doesn't search `~/.local/bin`: `sudo ~/.local/bin/akvarell …`) or add a udev rule:

```
# /etc/udev/rules.d/99-aquacomputer.rules
SUBSYSTEM=="hidraw", ATTRS{idVendor}=="0c70", GROUP="input", MODE="0660", TAG+="uaccess"
```

Commands that only read sensors (`akvarell fw sensors`, `akvarell blend sources`) need neither.
Commands that change files in the plugin directory need `sudo` even with the udev rule:
`akvarell blend range`, the `range` commands (to record the range for the ranges page), and the
Farbwerk commands that change the device (`fw set`, `strip`, `options`,
`range`, `all`), which update its saved config copy and All-off snapshot there.

The plugin and the CLI don't coordinate their device access, so don't script rapid CLI writes
to a device while CoolerControl is changing it.

## Using it in CoolerControl

Each output is a lighting channel in CoolerControl: pick a mode and its color there, or use
CoolerControl's profiles and functions to drive it. For an effect's own settings (speed,
direction, extra colors, data source and range, ...) use the [settings window](#settings-window).

### D5 Next

Two lighting channels, **Pump** (the pump's LED ring) and **RGBpx LED** (the RGBpx output
header), plus a **D5 Next Brightness** channel.

- **Modes**: aquasuite's effects in its order: Rotating Rainbow, Swiping Rainbow, Single Color,
  Breathing, Color Shift, Color Change, Blinking, Color Sequence, Sequence, Scanner, Laser,
  Wave, Flame, Rain, Snowfall, Stardust, Color Switch and Bar Graph, plus Off,
  [System Load and Gaming Load](#system-load-and-gaming-load).
- **D5 Next Brightness**: CoolerControl's lighting settings have no brightness, so it's a
  0–100% channel that appears like a fan; set a fixed value. It dims both the pump ring and the
  RGBpx LEDs. The settings window has the same slider, and the **Strips** switch that turns
  both off.
- Effects that follow a sensor (Color Switch, Bar Graph, and the data-source switches of the
  others) use the D5 Next's readings: Water Temp, Flow, Soft. Sensor 1–8, Pump Speed / Power,
  Fan Speed / Power, with aquasuite's default ranges. Choose the source and range in the
  settings window. The software sensors carry what the plugin feeds them (see
  [software sensors](#software-sensors)).
- CLI only: Sound Bars, Sound Flash, Sound Slider, Sound Shift and AMBIENTpx (aquasuite drives
  these with audio or screen data from the PC, which Akvarell doesn't send), and the older
  [sensor and Blend modes](#sensor-and-blend-modes-cli).

### LEAKSHIELD

One lighting channel.

- **Modes**: the D5 Next's list without Rain, Snowfall and Stardust, plus **Color Gradient**
  (up to 4 colors spread over a range of the data source, with rotation), Off, System Load and Gaming Load.
- Effects follow the LEAKSHIELD's Pressure or the pump speed; pressure ranges can go below
  zero. Choose them in the settings window, which also has the LEAKSHIELD's Strips switch and
  brightness.
- **Photosensitivity:** Bar Graph's and Color Gradient's **Rotation** turns the colors round
  the strip, and it's already quick at 15 (of 100). Above 20 the colors move very fast and
  flash, which can trigger seizures in people with photosensitive epilepsy; the settings window
  and the plugin page warn when it's set higher.

### Farbwerk

Channels **RGB Output 1**–**RGB Output 4** and **All**.

- **Modes**: Off, Single Color, Color Preset, Rotating Color Change, Rotating Color Change
  Within Sector, System Load, Gaming Load, Temperature Sensor 1–4, Software Sensor 1–4.
  Temperature modes take two colors: the cold and the hot end; the Farbwerk blends between them
  up the hues (red → yellow → green → cyan → blue → purple → red), so green → red passes
  through blue, as the arc on the settings window's color wheel shows. Color Preset is aquasuite's own
  single-color mode (the fading effect pulses it); Within Sector rotates through the hues from
  color 1 to color 2.
- **Software Sensor 1–4** follow the Farbwerk's software sensors, which aquasuite feeds on
  Windows. The plugin feeds them instead, once a second, from the sources chosen in the
  [software sensors](#software-sensors) settings (none by default). Software Sensor 1 and 2
  were called CPU / GPU Temperature in 1.0, which always fed them the CPU and GPU
  temperature: after updating, choose those as the sources for sensors 1 and 2 to keep that.
- **Temperature range**: set in the settings window or on the [ranges page](#ranges-page), in
  °C. An empty range (Rotating Color Change leaves 0–0) gets 30–80 °C for software sensors or
  20–50 °C for hardware sensors.
- **Strip type, refresh speed, low-pass filter, optimized colors, fading speed and curve**: in
  the settings window, on the plugin page, or with `akvarell fw strip` / `akvarell fw options`
  (see [CLI](#cli)).
- **All**: Off sets every output's brightness to 0, keeping modes and colors; On restores
  them (saved in `farbwerk-levels.json` in the plugin directory, so it survives a restart).

### Software sensors

aquasuite fills the D5 Next's eight and the Farbwerk's four software sensors from the PC. The
plugin does instead, once a second, from a source you choose per sensor: the CPU or GPU
temperature, or any temperature sensor the system lists (hwmon: NVMe drives, the motherboard,
the D5 Next's coolant temperature, ...). Choose them in the settings window (D5 Next →
Software sensors, Farbwerk → Software sensors) or on the plugin page (the D5 Next's and Farbwerk's tabs).

- The D5 Next keeps a value about 15 seconds, so a sensor goes back to unset when its source
  has no reading or the plugin stops. The kernel driver shows them read-only as "Virtual sensor
  1–8" of the `d5next` hwmon device, so CoolerControl shows them too.
- An effect that follows an unset software sensor shows its top color (Color Switch: the last
  range): the D5 Next reads "unset" as above every range. So if a sensor's feed stops, its
  effects go to their top color.
- The Farbwerk's sensor 3 carries [System Load](#system-load-and-gaming-load) while an output
  is in it, and sensor 4 carries Gaming Load.
- `sudo akvarell d5 softsensor <n> <°C>` sends values by hand, for testing.

### Settings window

**Akvarell Settings** has a tab per output, laid out like aquasuite's: D5 Next (Pump ring,
RGBpx LED), LEAKSHIELD and Farbwerk. Start it from the menu, or with the **Open Settings
Window** button on Akvarell's plugin page in CoolerControl.

- **Select LED mode**: aquasuite's list with each mode's description and an animated preview;
  the gear next to the mode name opens it.
- **Effect settings** as in aquasuite: speed, direction and other switches, colors and color
  lists, data source and range, Attenuation, limits and bar ends.
- **Set here**: while on, the window sets the output and CoolerControl's lighting setting for
  it is ignored (the tab shows what CoolerControl has). Turn it off to hand the output back.
- **Copy settings from** another output, **Reset USB** for a device that stops answering, and
  color themes (Nord, Catppuccin, Atom One, Material, Monokai, Solarized).
- Changes apply on their own, about 2 seconds after the last edit.

### Sensor and Blend modes (CLI)

The D5 Next's and LEAKSHIELD's effects follow a sensor through their own settings, as in
aquasuite, so CoolerControl and the settings window don't offer these separately any more. The
CLI keeps them (`akvarell d5 effects`, `akvarell ls effects`):

- **Sensor modes** (Brightness, Saturation, ... following a device reading), with ranges set by
  `akvarell d5 range` / `akvarell ls range`.
- **Blend modes** ("Blend: CPU Temp / GPU Temp / Water Temp / Pump Speed / Pressure") take 2–4
  colors spread across a range and show the mix for the current reading, written live once a
  second by the plugin (not saved to the device). `akvarell blend sources` shows each reading
  and its default range; `akvarell blend range` sets one.

### Plugin page

Akvarell's page in CoolerControl (the plugins list → Akvarell) has:

- **D5 Next**: its readings, and the pump ring, the RGBpx LED and the software sensors laid out as in the
  settings window: mode list with previews, color wheel, data source, effect settings, Strips and
  brightness. Changes apply on their own, about 2 seconds after the last edit.
- **LEAKSHIELD** and **Farbwerk**: tick **Set here** for an output, pick the mode and its colors, and
  press **Save** (these tabs get the same layout next). Save writes only what you changed on the
  page, so changes made in the window meanwhile are kept.
- **Backups** and the **Plugin log**.
- **More**: the load modes, the ranges (below) and the High Flow Next.

The buttons at the top open the settings window and reset a device's USB connection. With
CoolerControl 4.2 or newer the page shows live readings and applies changes at once.

### Remote and headless systems

The plugin page needs no desktop on the machine with the devices: open CoolerControl's web UI in
a browser on any computer and go to Akvarell's page. The **Settings window** button only shows
where that machine has a desktop to open it on. How to reach the web UI from another computer is in
[CoolerControl's documentation](https://docs.coolercontrol.org/daemon/).

The page reaches the plugin through CoolerControl, for signed-in users, over port 11995 on
127.0.0.1; the plugin turns down connections there from any program that doesn't run as root. If
another program uses the port, change it under `[proxy]` in the plugin's `manifest.toml` and restart
coolercontrold.

### Ranges page

CoolerControl's lighting settings send a mode and colors but no range, so ranges are set in the
settings window, or on the plugin page (**More**; the Farbwerk's on its own tab):

- **Farbwerk temperature modes**: each output's range in °C.
- **Blend and sensor modes** (CLI): per output, in the sensor's unit; empty = the default.

Saving writes `config.json` in the plugin directory; the plugin applies it within a few
seconds, writing a device only when its range changed. The CLI's `range` commands update the
same file (they need `sudo` for that; otherwise the plugin restores the saved range at its
next start).

### Backups

Akvarell backs up its own settings and the configs of the devices it touches (D5 Next, LEAKSHIELD,
Farbwerk, High Flow Next), each backup one JSON file. CoolerControl's own settings aren't
included: CoolerControl has its own backup.

- **Back up and restore** from the settings window's **Backups** tab, the plugin page's
  **Backups** section, or the CLI (`sudo ~/.local/bin/akvarell backup`, `akvarell backup list`,
  `sudo ~/.local/bin/akvarell restore <name>`).
- **A restore puts everything back at once**, but on the devices only what Akvarell owns: the
  lighting, effects, ranges, brightness and Strips, and the LEAKSHIELD's alarm settings. The D5 Next's pump and fan settings belong
  to CoolerControl and stay as they are. A backup is taken just before each restore, so a
  restore can be undone. A device in the backup that isn't connected is skipped and reported.
- **Scheduled backups** work like [Sanoid](https://github.com/jimsalterjrs/sanoid)'s
  snapshots: six levels (frequently, hourly, daily, weekly, monthly, yearly), each taken once
  per period at its set time and keeping its own number of backups; older ones are removed.
  The default keeps **4 weekly** (Monday 23:30) and **6 monthly** (the 1st, 00:00), the other
  levels off. A scheduled backup is skipped when nothing changed since that level's last one
  (skip unchanged, on by default). Manual and pre-restore backups are never removed.
- **Every Sanoid option that applies** can be set in the window, on the page, or with
  `sudo ~/.local/bin/akvarell backup set name=value`: the counts and times of each level,
  `frequent_period`, `autosnap`, `autoprune`, `prune_defer`, monitoring (`<level>_warn` /
  `<level>_crit` ages such as `28h`, `capacity_warn` / `capacity_crit`, `monitor_dont_warn` /
  `monitor_dont_crit`), presets (`use_template`: `default`, `production`, `backup`,
  `frequent`, `none`, or your own under `templates`), the scripts below, and `path`.
  `akvarell backup options` lists them all with their values.
- **Location:** `backups/` in the plugin's folder (`/var/lib/coolercontrol/plugins/akvarell`)
  by default. The plugin writes there as root, so another location is set only with `sudo`, and
  only to a folder that root alone can change: it and every folder above it must be owned by
  root and not writable by group or others (your home folder isn't). Changing it moves the
  backups there; `path=` alone goes back to the default. If the plugin can't write there (an
  SELinux label, a drive that isn't mounted), it says so and keeps the backups where they were.

  ```sh
  sudo ~/.local/bin/akvarell backup set path=/var/backups/akvarell
  ```

  To have copies in a folder of your own or on a NAS, use a script (below).
- **Scripts** (`pre_snapshot_script`, `post_snapshot_script`, `pre_pruning_script`,
  `pruning_script`, with `script_timeout`, `no_inconsistent_snapshot` and
  `force_post_snapshot_script`) run as root, so they're set only with `sudo`, never from the
  window or the page, and only from files root put in the plugin folder's `backup-scripts/`:
  give the file's name, not a path. The folder and the file must be owned by root and not
  writable by group or others, or the script isn't run (logged). A script gets
  `AKVARELL_SCRIPT` (which script), `AKVARELL_BACKUP_TYPE` (the level) and, where there's one,
  `AKVARELL_BACKUP_FILE`. For example, to copy each new backup elsewhere:

  ```sh
  sudo install -d -m 755 /var/lib/coolercontrol/plugins/akvarell/backup-scripts
  printf '#!/bin/sh\ncp "$AKVARELL_BACKUP_FILE" /mnt/nas/akvarell/\n' |
    sudo tee /var/lib/coolercontrol/plugins/akvarell/backup-scripts/copy.sh >/dev/null
  sudo chmod 755 /var/lib/coolercontrol/plugins/akvarell/backup-scripts/copy.sh
  sudo ~/.local/bin/akvarell backup set post_snapshot_script=copy.sh
  ```
- **Status:** the Backups tab and section show each level's backups, the next one due, and
  ok / warning / critical by the age of the newest one and the disk use; changes are also in
  the plugin log.

### System Load and Gaming Load

Two modes on every output (D5 Next pump ring and RGBpx LED, LEAKSHIELD, Farbwerk, High Flow
Next) that show one color while the PC is idle and another while it's busy. They aren't
aquasuite modes, but show at a glance what the PC is doing and that the plugin is running.

| Mode | Follows | Busy at | Idle | Busy |
|---|---|---|---|---|
| **System Load** | CPU load (`/proc/stat`, all cores) | 50% or more | white | orange `#FF6600` |
| **Gaming Load** | GPU load | 20% or more | white | purple `#6600FF` |

- Both colors can be changed per output: color 1 is idle, color 2 busy (in CoolerControl, on
  the plugin page or in the settings window). Without colors the defaults above are used.
  Purple, because the other colors of a loop's lighting are mostly temperatures (where purple
  would be very cold), and red is kept for errors.
- The load is averaged over the last 8 seconds by default, so a short spike doesn't flip the
  color.
- **Adjustable:** the busy threshold (1–100%) and how many seconds the load is averaged over
  (0–300; 0 follows each sample) can be set per mode, in the settings window (shown while an
  output is in System Load or Gaming Load) or on the plugin page (the same way on the D5 Next's tab, for the others under More → Load modes).
  They're shared by every output in that mode and saved as `"load"` in the plugin's settings:
  `"load": {"sysload": {"threshold": 70, "smoothing": 15}, "status": {"threshold": 30}}`.
- The GPU load comes from an AMD GPU (`gpu_busy_percent` of the amdgpu card with the most VRAM,
  so a discrete card wins over an integrated one), else NVIDIA GPU 0 (`nvidia-smi`). Without
  either, Gaming Load stays idle.
- On the Farbwerk they use its software sensors: System Load sensor 3 and Gaming Load sensor 4,
  each only while an output is in that mode (see [software sensors](#software-sensors)).
- The plugin log shows each busy / idle change.
- Gaming Load is 1.0's System Load (it followed the GPU), so outputs set to it keep working.

### Channel names

CoolerControl title-cases lighting channel IDs, so "RGBpx LED" shows as "Rgbpx Led" and
"RGB Output 1" as "Rgb Output 1". Rename them on their page in CoolerControl (v5 keeps custom
names in `overrides.toml`); the IDs don't change, so names and settings survive updates.

## CLI

`<color>` is a hex value (`RRGGBB`) or a color name. Commands that change a device need
`sudo` or the udev rule (see [Device access](#device-access)).

| Device | Command | What it does |
|---|---|---|
| D5 Next | `akvarell d5 color <color>` | Pump ring: solid color |
| | `akvarell d5 effect <name> [color]` | Pump ring: effect or sensor mode |
| | `akvarell d5 effects` | List the effect and sensor mode names |
| | `akvarell d5 off` | Pump ring off |
| | `akvarell d5 dump` | Show the pump ring's current settings |
| | `akvarell d5 brightness [0-100]` | Show or set brightness (pump ring and RGBpx LEDs) |
| | `akvarell d5 softsensor <1-8> <°C> [...] [--repeat <s>]` | Feed software sensors 1–8 (the others unset; `clear` unsets all), then show what the kernel driver reads back. Needs `sudo` |
| | `akvarell d5 rgbpx color <color>` | RGBpx LED: solid color (`strip` also works for `rgbpx`) |
| | `akvarell d5 rgbpx effect <name> [color]` | RGBpx LED: effect or sensor mode |
| | `akvarell d5 rgbpx off` | RGBpx LED off |
| | `akvarell d5 rgbpx dump` | Show the RGBpx LED's current settings |
| | `akvarell d5 sensor` | Sensor and range of the pump ring and RGBpx LED |
| | `akvarell d5 range pump <from> <to>` | Pump ring sensor range (water temp, °C) |
| | `akvarell d5 range rgbpx <from> <to>` | RGBpx LED sensor range (water temp, °C) |
| High Flow Next | `akvarell hfn color <color>` | Flow indicator color |
| | `akvarell hfn dump` | Show the current settings |
| LEAKSHIELD | `akvarell ls color <color>` | Solid color |
| | `akvarell ls effect <name> [color]` | Effect or sensor mode |
| | `akvarell ls effects` | List the effect and sensor mode names |
| | `akvarell ls off` | Lighting off |
| | `akvarell ls dump` | Show the current settings |
| | `akvarell ls sensor` | Sensor and range |
| | `akvarell ls range <from> <to>` | Sensor range (rpm, or mbar for pressure) |
| | `akvarell ls alarms` | Show the alarm settings and which alarms are active (`akvarell ls alarms <backup>`: a backup's settings) |
| | `akvarell ls alarms set <name>=<value> ...` | Change alarm settings (names and values: see [LEAKSHIELD alarms](#leakshield-alarms)) |
| | `akvarell ls alarms restore <backup>` | Put back only the alarm settings of a backup |
| | `akvarell ls probe [rid] [file]` | Read-only dump of a feature report |
| Farbwerk | `akvarell fw dump` | Show all four outputs |
| | `akvarell fw set <1-4> <mode> [c1] [c2]` | Output mode and colors (cold and hot for temperature modes) |
| | `akvarell fw strip <1-4> [grb\|brg]` | Show or set the strip type (color order) |
| | `akvarell fw options <1-4> [k=v ...]` | Show or set refresh speed, low-pass filter, optimized colors, fading speed and curve |
| | `akvarell fw range <1-4> <from> <to>` | Temperature range, °C |
| | `akvarell fw all on` / `off` | All outputs on or off |
| | `akvarell fw sensors` | Show what the plugin feeds the Farbwerk's software sensors (from their sources in the settings) |
| | `akvarell fw feed` | Feed the software sensors in the foreground |
| Blend modes | `akvarell blend sources` | Each sensor reading and its default range |
| | `akvarell blend range <output> <from> <to>` | Set an output's range: `leakshield`, `d5pump` or `d5rgbpx` (needs `sudo`) |
| Backups | `akvarell backup [now]` | Back up Akvarell's settings and the connected devices (needs `sudo`) |
| | `akvarell backup list` | List the backups, newest first |
| | `akvarell restore <name>` | Restore a backup (takes a backup first; needs `sudo`) |
| | `akvarell backup options` | Show every backup option and its value |
| | `akvarell backup set <name>=<value> ...` | Set backup options (needs `sudo`; an empty value goes back to the preset or default) |

`sudo` doesn't search `~/.local/bin`, so give the full path: `sudo ~/.local/bin/akvarell backup`.

## How it works

Aquacomputer devices run an **onboard effect engine**. RGB settings live in the device's big
config feature report (`0x03`), next to pump/fan settings. Akvarell reads the config, changes
only the lighting bytes, recomputes the **CRC-16/USB**, writes it back and sends the save
report. Each device's layout was decoded from aquasuite USB captures (D5 Next originally from
the captures in [OpenRGB issue #2111](https://gitlab.com/CalcProgrammer1/OpenRGB/-/issues/2111));
see [`re/PROTOCOL.md`](re/PROTOCOL.md). Tests replay the captured writes byte for byte
(`internal/aqua/testdata/`).

- **D5 Next**: report 809 bytes. Pump ring effect block at 663–729, RGBpx LED at 243–309
  (same 67-byte layout), master brightness at 237. Akvarell writes aquasuite's whole captured
  block for an effect and puts your color in its color slot.
- **LEAKSHIELD**: report 750 bytes on HID interface 1, effect block at 577–643 (same layout
  as the D5 Next's); save is an output report.
- **High Flow Next**: report 682 bytes, eight LED-group blocks of six color records
  (hue, saturation, value). The effect itself isn't decoded, so the device keeps running its
  flow-indicator effect in the chosen color; the records keep their relative brightness, which
  is what draws the spinner. Akvarell reads that brightness pattern once, while the records
  still have contrast, keeps it in `highflownext-pattern.json` in the plugin directory and
  colors every record from it, so a dark color or black can't wear it away (#14; not yet
  tested on hardware). A High Flow Next whose records were already flattened (by aquapx 1.0
  after black) needs its spinner restored in aquasuite once.
- **Farbwerk**: report 237 bytes, four 48-byte output blocks; software sensors in output
  report `0x04`. Unlike the others it doesn't always answer config reads and refuses writes
  that come too fast, so Akvarell keeps the last config it read from or wrote to the Farbwerk
  since it opened it, merges changes arriving together into one write, and waits at least
  a second after each save.

## Troubleshooting

- **Plugin log**: open the **Plugin log** tab of Akvarell's plugin page in CoolerControl
  (its last 1000 lines; **Refresh** fetches them again), or `journalctl -u cc-plugin-akvarell.service -b`
  for the whole boot. It logs every lighting request with its channel.
- **A device answers "broken pipe" to everything**: its USB control interface has hung (seen
  on the Farbwerk, which also stops taking software sensor values). Reset its USB connection
  with the red **Reset USB** button in the settings window, or the **Reset USB** button
  on the plugin page. Or from a terminal with its USB ID from the
  [device table](#akvarell), e.g. for the Farbwerk:

  ```
  sudo usbreset 0c70:f00a
  ```

  Or shut down fully and switch the PSU off. After a reset the plugin carries on with the
  device: if the device dropped off the bus and came back (the Farbwerk does), the plugin
  opens it again on its next request and logs "was off the USB bus; opened it again". The
  same goes for a device that was unplugged or lost power for a moment. If a device still
  fails afterwards, restart CoolerControl (`sudo systemctl restart coolercontrold`), which
  reopens every device; that's also needed for a device that wasn't connected when
  CoolerControl started, since CoolerControl only lists devices at its start. The buttons stay disabled until the device is back on the bus (the
  Farbwerk drops off for a few seconds after a reset).
- **"some temp sensors cannot be read from aquacomputer_d5next kernel driver" every second**
  in CoolerControl's log, after a D5 Next or Farbwerk reset (or unplug): CoolerControl also
  reads those through liquidctl, which keeps reading the device as it was before it left the
  bus. Restart CoolerControl (`sudo systemctl restart coolercontrold`) to stop it.
- **"permission denied"** from `akvarell blend range` or a Farbwerk command: run it with
  `sudo ~/.local/bin/akvarell …`.
- **After an update the old behavior is still there**: check the build line above, and that
  your checkout is on the branch you expect (`git status -sb`).

## LEAKSHIELD alarms

The LEAKSHIELD watches for leaks and a low fill level by itself and can act on it, also with
no program running: sound its buzzer, press the computer's power switch (short or long) or send
a keyboard shortcut.

The plugin page has these settings under **LEAKSHIELD → Alarms**, as on aquasuite's Alarms page.
Nothing is written before you press Apply, which lists the changes first. An active alarm shows at
the top of the page, on every tab. The alarms can be changed only on the page (signed in to
CoolerControl) or with `sudo`, not from the settings window, whose connection any program of
yours could use.

`akvarell ls alarms` shows the same settings, and `akvarell ls alarms set` changes them:

```
sudo ~/.local/bin/akvarell ls alarms
sudo ~/.local/bin/akvarell ls alarms set alarm1-action=power-short leak-rate=149
sudo ~/.local/bin/akvarell ls alarms set fill-warning=on fill-warning-level=20
```

The name to use is at the end of each line; an action is `none`, `power-short`, `power-long`
or `shortcut:<keys>` (for example `shortcut:win+l`). `akvarell ls alarms help` lists
the names and values. With no action on both leak alarms, a leak doesn't switch the computer off; the
command points that out.

The plugin log says when an alarm starts and ends.

**An alert in CoolerControl** can notify you of an alarm while the plugin page is closed. A plugin
can't raise one itself, so you make it once, on the LEAKSHIELD's **Alarm Status** sensor. The sensor
shows the alarms as a number:

| Alarm Status | Meaning |
|---|---|
| 0 | No data: the plugin or the LEAKSHIELD stopped reporting |
| 1 | All is well |
| 5 | A warning is active (leak or fill level) |
| 10 | An alarm is active (fill level, or one Akvarell doesn't know) |

So the alert has to go off at 5 and 10, and at 0. In CoolerControl's Alerts,
make a new alert, pick the LEAKSHIELD's Alarm Status as its source and set:

| Setting | Value | Why |
|---|---|---|
| Greater Than | 4 | Goes off for a warning (5) or an alarm (10). For alarms only, use 9 |
| Less Than | 1 | Goes off when there's no data (0) |
| Condition Triggered Longer Than | 5 seconds | Skips the short gap while the plugin starts |
| Shutdown on Activation | off | It would also shut the computer down when there's no data |

Type the two limits in: the sliders move in steps of 100. The notification shows in the
CoolerControl app or in a browser signed in to it. With neither open, nobody is told.

**Check the settings after changing them, and don't rely on this alone to protect your
computer.** The settings are decoded from aquasuite's own writes, but a real leak can't be
tested.

## Roadmap

**1.0**: the D5 Next, LEAKSHIELD and Farbwerk as above, tested on hardware; the settings window
as two AppImages (X11 and Wayland).

**1.1**: software sensors fed by the plugin (D5 Next and Farbwerk), System Load
(CPU) and Gaming Load (GPU) with their own colors, the LED row and range bar as aquasuite shows
them, devices reopened after they leave the USB bus, a lock shared with the CLI, and the fixes
for issues #10–#14. See [CHANGELOG.md](CHANGELOG.md).

**1.2**: profile backup and restore (the plugin's settings and the devices' own)
with Sanoid-style schedules and pruning, adjustable System Load / Gaming Load thresholds and
averaging, and the refactors deferred from the 1.0 review. See [CHANGELOG.md](CHANGELOG.md).

**2.0**: aquapx renamed to Akvarell, device IDs in CoolerControl that stay the same,
and the LEAKSHIELD's alarms (CLI and plugin log). See [CHANGELOG.md](CHANGELOG.md).

**2.1**: the plugin page as a full settings screen, for remote and headless systems too: live
readings, a tab per device as in the settings window, and the LEAKSHIELD's alarms, with a sensor
for CoolerControl's alerts. See [CHANGELOG.md](CHANGELOG.md).

**2.2** (planned): the settings window rewritten from Qt6 to iced (Rust).

**Waiting for CoolerControl**: the plugin making the alert on the LEAKSHIELD's alarms by itself. It
depends on CoolerControl's planned way of granting plugins an access token. Also installing
Akvarell from CoolerControl's UI, once its new plugin format is out.

**Once there's one to test with**: High Flow Next: choosing the effect (only the color can be set
today) and a tab of its own.

**Not planned**: Sound effects and AMBIENTpx need audio or screen data from aquasuite on
Windows (through a display device), so they stay CLI-only.

## Safety

Writes change only decoded lighting bytes of the config, so pump and fan settings are left
as they were. The D5 Next's config also holds its pump and fan settings, which CoolerControl
writes through the kernel driver or liquidctl. When the pump refuses a write because one of
those was writing at the same moment, Akvarell reads the config again and redoes only its own
change, so a duty CoolerControl just set isn't undone. A write that lands in the few
milliseconds between another program's read and write can still be lost without an error;
Akvarell takes an exclusive lock (`flock`) on the device's hidraw node around each
read-modify-write, so the plugin and the `akvarell` CLI never write over each other; CoolerControl
is looking at the same kind of lock, and until it takes it too, keep D5 Next lighting changes infrequent while CoolerControl controls the pump (for
example, avoid System Load and Gaming Load on its outputs and keep D5 Next Brightness at a fixed value), and
check the pump duty after changing its lighting. On the D5 Next, High Flow Next and LEAKSHIELD every write starts from a config
read whose CRC checks out. The Farbwerk may refuse that read; Akvarell then starts from the last
config it read from or wrote to that Farbwerk since the plugin opened it. If it has none yet,
the change is refused (the plugin log and CoolerControl's log say so) and the next one tries
the read again, so Akvarell never writes over settings it hasn't read.

## Origin

Akvarell began as a fork of [aquapx](https://github.com/hirparak/aquapx) by Kieran Hirpara,
which brought the D5 Next and High Flow Next to CoolerControl. Since 2.0 it's a project of its
own, with its own name and direction, and it no longer follows aquapx. Please report problems
with Akvarell here, not there.

## License

GPL-3.0, as aquapx (derives from the OpenRGB-captured protocol and shares scaffolding with
[coolerlink](https://github.com/hirparak/coolerlink)).
