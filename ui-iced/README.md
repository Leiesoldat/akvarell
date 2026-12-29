# Akvarell Settings in iced

The settings window for Release 2.2, rewritten from Qt6 to Rust with
[iced](https://github.com/iced-rs/iced) 0.14. The Qt window in `ui-qt/` stays the real one until
this one can do everything it does.

**In it so far:** the window (tabs, theme, status line, Reload, Reset USB, height that follows the
tab), the D5 Next and the LEAKSHIELD with all effects, the Farbwerk's four outputs and the
Software sensors tabs. The other tabs say that they
aren't there yet.

It talks to the plugin over the same settings socket as the Qt window and **really changes
settings**. Only what was changed here is saved, into the plugin's current settings, so it can run
next to the Qt window or the plugin page.

| File | |
|---|---|
| `src/main.rs` | The window: tabs, bottom bar, dialogs, saving, fitting the height |
| `src/plugin.rs` | The settings socket |
| `src/parts.rs` | What the lighting panels share: header, color section, boxes to type in, mode tiles |
| `src/rgbpx.rs` | The D5 Next's outputs and the LEAKSHIELD: aquasuite's effects, built from the plugin's descriptions |
| `src/preview.rs` | LED previews of the effects |
| `src/farbwerk.rs` | The Farbwerk's outputs: mode, colors, temperature range, options |
| `src/canvases.rs` | The drawn controls: color wheel, brightness, LED row, temperature and range bars, fading curve |
| `src/color.rs` | Colors and how the Farbwerk blends them |
| `src/softsensors.rs` | The Software sensors tabs |
| `src/themes.rs` | Color themes; the choice is shared with the Qt window |

## Build (Fedora distrobox)

```
sudo dnf install cargo gcc
cd ui-iced
cargo build --release
```

iced 0.14 needs Rust 1.88 or newer.

## Run (on the host)

```
~/opt/aquafarbwerk/ui-iced/target/release/akvarell-settings-iced
```

It opens on Wayland, or on X11 where there's no Wayland. To force X11 (XWayland):
`env -u WAYLAND_DISPLAY -u WAYLAND_SOCKET` in front. To force software rendering:
`ICED_BACKEND=tiny-skia` in front.

For the taskbar and title bar icon, install the menu entry and the icon. A distrobox export as a
bin doesn't include them:

```
install -Dm644 ui-iced/akvarell-settings-iced.desktop ~/.local/share/applications/akvarell-settings-iced.desktop
install -Dm644 ui-qt/akvarell-settings.svg ~/.local/share/icons/hicolor/scalable/apps/akvarell-settings.svg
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
