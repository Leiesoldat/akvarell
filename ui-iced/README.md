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
~/opt/aquafarbwerk/ui-iced/target/release/aquapx-settings-iced
```

It opens on Wayland, or on X11 where there's no Wayland. To force X11 (XWayland):
`env -u WAYLAND_DISPLAY -u WAYLAND_SOCKET` in front. To force software rendering:
`ICED_BACKEND=tiny-skia` in front.

For the taskbar and title bar icon, install the menu entry (it uses the Qt window's icon, so that
one's desktop files must be installed):

```
install -Dm644 ui-iced/aquapx-settings-iced.desktop ~/.local/share/applications/aquapx-settings-iced.desktop
```

## Checks

- [ ] Opens on Wayland and draws correctly on the AMD GPU; text is sharp with fractional scaling
- [ ] The wheel follows the mouse smoothly, also when dragging past its edge
- [x] "Grow the window" / "Shrink the window": the contents and the LED row fit the new size at
      once and the button works right away. Failed on KDE Wayland 2026-12-22 (stretched and blurry,
      clicks in the old places: [iced #3156](https://github.com/iced-rs/iced/issues/3156)); fixed
      with a patched iced crate, see `vendor/README.md`. Passed on
      KDE Wayland 2026-12-22
- [ ] Minimize for more than 20 minutes and restore: the window still updates
      ([iced #3496](https://github.com/iced-rs/iced/issues/3496), reported on GNOME with NVIDIA)
- [ ] CPU use in System Monitor, idle and with "Animate LEDs" on
- [ ] With the menu entry installed, the icon shows in the taskbar and title bar
- [ ] The same program works on X11
