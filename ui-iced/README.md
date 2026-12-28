# iced prototype of the settings window

A small test window for the Release 2.1 idea of rewriting the settings window from Qt6 to Rust
with [iced](https://github.com/iced-rs/iced) 0.14: a mode list, a draggable color wheel, a row of
30 LEDs, a slider and a switch. It doesn't talk to the plugin and changes nothing on the devices.
The Qt window in `ui-qt/` stays the real one.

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

## Checks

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
