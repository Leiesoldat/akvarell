# Patched iced crate

`iced_winit` is version 0.14.1 from crates.io (MIT license, see its LICENSE) with one change, in
`src/lib.rs` under `window::Action::Resize` (look for "Akvarell patch").

**Why:** on Wayland, a window that resizes itself keeps drawing at its old size: the picture is
stretched and blurry, and buttons only react where they were before
([iced #3156](https://github.com/iced-rs/iced/issues/3156), still open 2026-12-22). winit applies
such a resize at once and returns the new size instead of sending a `Resized` event, and iced
ignores the returned size. The patch handles it like the event.

Its `Cargo.toml` also turns off deprecation warnings: iced calls `try_next`, which a newer
`futures-channel` renamed to `try_recv`. Cargo hides such warnings for crates from crates.io, but
not for this local copy. The code still works as it is.

**When to drop it:** once an iced release has a fix. Delete this folder and the
`[patch.crates-io]` lines in `Cargo.toml`.
