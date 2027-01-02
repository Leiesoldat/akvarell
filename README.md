<p align="center">
  <img src="ui-iced/icons/akvarell-settings.svg" width="128" height="128" alt="Akvarell icon: a ring of colored LEDs around a water drop">
</p>

<h1 align="center">Akvarell</h1>

<p align="center">
  <strong>Aquasuite's lighting for your AquaComputer devices, on Linux with CoolerControl.</strong>
</p>

<p align="center">
  <a href="#install">Install</a>
  &middot; <a href="https://github.com/Leiesoldat/akvarell/wiki">Documentation</a>
  &middot; <a href="https://github.com/Leiesoldat/akvarell/releases/latest">Releases</a>
  &middot; <a href="CHANGELOG.md">Changelog</a>
</p>

<p align="center">
  <a href="https://github.com/Leiesoldat/akvarell/releases/latest"><img src="https://img.shields.io/github/v/release/Leiesoldat/akvarell?label=release" alt="Latest release"></a>
  <a href="https://github.com/Leiesoldat/akvarell/actions/workflows/release.yml?query=branch%3Amain"><img src="https://img.shields.io/github/actions/workflow/status/Leiesoldat/akvarell/release.yml?branch=main&label=build" alt="Build of the main branch"></a>
  <a href="https://github.com/Leiesoldat/akvarell/releases"><img src="https://img.shields.io/github/downloads/Leiesoldat/akvarell/total?label=downloads" alt="Downloads"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/Leiesoldat/akvarell?label=license" alt="License: GPL-3.0"></a>
</p>

<p align="center">
  <img src="docs/images/settings-window.png" width="850" alt="Akvarell Settings: the D5 Next's RGBpx LED tab, with a Color Switch effect that follows the water temperature">
</p>

Akvarell drives the Aqua Computer lighting that `liquidctl` and OpenRGB don't. Set each output from
CoolerControl with its curves and profiles, or give it one of aquasuite's effects in the settings
window or on the plugin's page in CoolerControl.

- **aquasuite's effects** with their own settings, following water temperature, flow, pump speed or pressure
- **CPU, GPU and other temperatures** sent to the devices, as aquasuite does on Windows
- **System Load and Gaming Load** modes that show when the PC is busy
- **Displays** of the LEAKSHIELD and the D5 Next: pages, charts, texts, and your own icons and logo
- **LEAKSHIELD alarms**: limits, actions and buzzer, and a sensor for alerts in CoolerControl
- **Backups** of the settings and the devices, by hand or on a schedule
- **Works remotely**: the plugin page runs in a browser, on a phone too

| Device | What you can control |
|---|---|
| **D5 Next** | Pump ring, RGBpx LED output, brightness, display |
| **LEAKSHIELD** | Lighting, brightness, display, leak and fill level alarms |
| **Farbwerk** (original, 4 outputs) | Each RGB output, with its temperature range and strip options |
| **High Flow Next** | Flow indicator color. Not tested on hardware: [reports are welcome](https://github.com/Leiesoldat/akvarell/issues) |

## Install

You need a 64-bit PC (x86_64) with [CoolerControl](https://docs.coolercontrol.org/), 4.2 or newer for the
full plugin page.

> [!NOTE]
> **Development disclaimer:** Code development utilizes Anthropic's Claude LLM. I'm not a developer
> so I can only verify code generation through actual personal system usage. Please review the code
> commits before utilizing this plugin on your system. I'm not responsible if something breaks in
> your environment.

1. Download the plugin (`akvarell-<version>-linux-x86_64.tar.gz`) and the settings window
   (`akvarell-settings-<version>-x86_64.AppImage`) from the
   [latest release](https://github.com/Leiesoldat/akvarell/releases/latest).
2. Install the plugin, as your normal user:

   ```sh
   tar xzf akvarell-*-linux-x86_64.tar.gz
   cd akvarell-*/
   sudo bash install.sh
   ```

3. Put the AppImage in `~/AppImages` and make it executable, or open it with
   [Gear Lever](https://flathub.org/apps/it.mijorus.gearlever), which also keeps it updated.

Akvarell now has a page in CoolerControl's plugin list, with a button that opens the settings window.
To update, install the new version the same way.

Coming from **aquapx 1.x**? See [Upgrading](https://github.com/Leiesoldat/akvarell/wiki/Installation#upgrading-from-aquapx-1x).

## Build from source

The plugin and the CLI need Go 1.26.5 or newer, a C compiler and the udev headers. The settings
window needs Rust 1.88 or newer and a C compiler.

**1. Install the packages**

```sh
# Fedora
sudo dnf install git golang gcc systemd-devel cargo

# Arch
sudo pacman -S --needed git go gcc systemd-libs rust

# Debian, Ubuntu
sudo apt install git golang-go gcc libc6-dev libudev-dev curl
```

Debian's and Ubuntu's Rust is too old, so get it from [rustup](https://rustup.rs/) there. If your
Go is older than 1.26.5 but at least 1.21, run `export GOTOOLCHAIN=auto` first: Go then downloads
the version it needs. On Bazzite and other Atomic desktops, build
[in a distrobox](https://github.com/Leiesoldat/akvarell/wiki/Installation#building-in-a-distrobox).

**2. Build and install the plugin and the CLI**

```sh
git clone https://github.com/Leiesoldat/akvarell
cd akvarell
go build -o bin/akvarell-plugin ./cmd/akvarell-plugin
go build -o bin/akvarell ./cmd/akvarell
sudo bash install.sh
```

**3. Build and install the settings window**

```sh
cd ui-iced
cargo build --release
install -Dm755 target/release/akvarell-settings ~/.local/bin/akvarell-settings
install -Dm644 akvarell-settings.desktop ~/.local/share/applications/akvarell-settings.desktop
install -Dm644 icons/akvarell-settings.svg ~/.local/share/icons/hicolor/scalable/apps/akvarell-settings.svg
```

## Documentation

The [wiki](https://github.com/Leiesoldat/akvarell/wiki) has the details:

- [Devices](https://github.com/Leiesoldat/akvarell/wiki/Devices): what each one can do
- [Settings window and plugin page](https://github.com/Leiesoldat/akvarell/wiki/Settings-Window-and-Plugin-Page), also for remote and headless systems
- [Software sensors](https://github.com/Leiesoldat/akvarell/wiki/Software-Sensors) and [System Load and Gaming Load](https://github.com/Leiesoldat/akvarell/wiki/System-Load-and-Gaming-Load)
- [LEAKSHIELD alarms](https://github.com/Leiesoldat/akvarell/wiki/LEAKSHIELD-Alarms) and [backups](https://github.com/Leiesoldat/akvarell/wiki/Backups)
- [Command line](https://github.com/Leiesoldat/akvarell/wiki/Command-Line)
- [Troubleshooting](https://github.com/Leiesoldat/akvarell/wiki/Troubleshooting)
- [Roadmap](https://github.com/Leiesoldat/akvarell/wiki/Roadmap)

## Safety

- **Pump and fans:** Akvarell changes only the lighting settings and the LEAKSHIELD's alarms, never the
  pump or fan settings. The D5 Next keeps both in one place, though, and CoolerControl writes there
  too, so check the pump duty after changing its lighting. See
  [How it works](https://github.com/Leiesoldat/akvarell/wiki/How-It-Works#safety).
- **Leaks:** don't rely on Akvarell's alarm settings alone to protect your computer. A real leak can't be
  tested.
- **Photosensitivity:** the Rotation setting of Bar Graph and Color Gradient flashes quickly above 20,
  which can trigger seizures in people with photosensitive epilepsy.

## Origin

Akvarell began as a fork of [aquapx](https://github.com/hirparak/aquapx) by Kieran Hirpara,
which brought the D5 Next and High Flow Next to CoolerControl. Since 2.0 it's a project of its
own, with its own name and direction, and it no longer follows aquapx. Please report problems
with Akvarell here, not there.

## License

GPL-3.0, as aquapx (derives from the OpenRGB-captured protocol and shares scaffolding with
[coolerlink](https://github.com/hirparak/coolerlink)).
