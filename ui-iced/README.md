# Akvarell Settings

The settings window since Release 2.2, in Rust with [iced](https://github.com/iced-rs/iced) 0.14: a
tab per output of the D5 Next, LEAKSHIELD and Farbwerk, their software sensors, and Backups. It
replaces the Qt window, whose code is in the Git history (`ui-qt/`, last in 5124ce0).

It talks to the plugin over the settings socket and **really changes settings**. Only what was
changed here is saved, into the plugin's current settings, so it can run next to the plugin page.

| File | |
|---|---|
| `src/main.rs` | The window: tabs, bottom bar, dialogs, saving, fitting the height |
| `src/desktop.rs` | App ID, icon, and the AppImage's own menu entry |
| `src/plugin.rs` | The settings socket |
| `src/parts.rs` | What the lighting panels share: header, color section, boxes to type in, mode tiles |
| `src/rgbpx.rs` | The D5 Next's outputs and the LEAKSHIELD: aquasuite's effects, built from the plugin's descriptions |
| `src/preview.rs` | LED previews of the effects |
| `src/farbwerk.rs` | The Farbwerk's outputs: mode, colors, temperature range, options |
| `src/canvases.rs` | The drawn controls: color wheel, brightness, LED row, temperature and range bars, fading curve |
| `src/color.rs` | Colors and how the Farbwerk blends them |
| `src/softsensors.rs` | The Software sensors tabs |
| `src/alarms.rs` | The LEAKSHIELD's Alarms tab; the plugin has the desktop ask for a password |
| `src/backups.rs` | The Backups tab |
| `src/themes.rs` | Color themes; the choice is kept where the Qt window had it |

## Build (Fedora distrobox)

```
sudo dnf install cargo gcc
cd ui-iced
cargo build --release
```

iced 0.14 needs Rust 1.88 or newer.

## Run (on the host)

```
~/opt/aquafarbwerk/ui-iced/target/release/akvarell-settings
```

It opens on Wayland, or on X11 where there's no Wayland. To force X11 (XWayland):
`env -u WAYLAND_DISPLAY -u WAYLAND_SOCKET` in front. To force software rendering:
`ICED_BACKEND=tiny-skia` in front.

To install it for the menu, the plugin page's button, and the taskbar and title bar icon:

```
cd ~/opt/aquafarbwerk/ui-iced
install -Dm755 target/release/akvarell-settings ~/.local/bin/akvarell-settings
install -Dm644 akvarell-settings.desktop ~/.local/share/applications/akvarell-settings.desktop
install -Dm644 icons/akvarell-settings.svg ~/.local/share/icons/hicolor/scalable/apps/akvarell-settings.svg
```

## Tests

`tests/effects.json` has settings for every effect with what the plugin page saves for them; the
window must save the same.

`cargo test`, also run by CI with `cargo fmt --check` and `cargo clippy`.

## Checks passed with the prototype

- [x] Opens on Wayland and draws correctly on the AMD GPU; text is sharp
- [x] The wheel follows the mouse smoothly, also when dragging past its edge
- [x] "Grow the window" / "Shrink the window": the contents and the LED row fit the new size at
      once and the button works right away. Failed on KDE Wayland 2026-12-22 (stretched and blurry,
      clicks in the old places: [iced #3156](https://github.com/iced-rs/iced/issues/3156)); fixed
      with a patched iced crate, see `vendor/README.md`. Passed on
      KDE Wayland 2026-12-22
- [x] Minimize for more than 20 minutes and restore: the window still updates
      ([iced #3496](https://github.com/iced-rs/iced/issues/3496), reported on GNOME with NVIDIA).
      Passed on KDE Wayland with an AMD GPU 2026-12-22, after about 20 minutes
- [x] CPU use in System Monitor, idle and with "Animate LEDs" on: very low, no noticeable
      difference (2026-12-22)
- [x] With the menu entry installed, the icon shows in the taskbar and title bar (2026-12-22)
- [x] The same program works on X11 (XWayland, 2026-12-22)
