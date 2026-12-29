//! What the desktop knows the window by: its app ID, its icon, and the menu entry KDE takes a
//! Wayland window's title bar icon from.
use iced::window::{Icon, icon};
use std::fs;
use std::io;
use std::path::{Path, PathBuf};

/// A local build and an AppImage have their own app IDs, so they never share (or overwrite) an
/// entry.
const LOCAL: &str = "akvarell-settings";
const APPIMAGE: &str = "akvarell-settings-appimage";

const PNG_256: &[u8] = include_bytes!("../icons/akvarell-settings-256.png");
const PNG_64: &[u8] = include_bytes!("../icons/akvarell-settings-64.png");

fn appimage() -> Option<String> {
    std::env::var("APPIMAGE").ok().filter(|p| !p.is_empty())
}

pub fn app_id() -> &'static str {
    if appimage().is_some() {
        APPIMAGE
    } else {
        LOCAL
    }
}

/// window_icon is the icon for X11; on Wayland it comes from the menu entry.
pub fn window_icon() -> Option<Icon> {
    let mut r = png::Decoder::new(PNG_64).read_info().ok()?;
    let mut rgba = vec![0; r.output_buffer_size()];
    let info = r.next_frame(&mut rgba).ok()?;
    if info.color_type != png::ColorType::Rgba {
        return None;
    }
    icon::from_rgba(rgba, info.width, info.height).ok()
}

/// register gives an AppImage the menu entry for its app ID. Gear Lever names its own entry
/// differently, so without this the title bar has no icon. The entry is hidden from menus (Gear
/// Lever's is the visible one). A window without it still works, so problems are ignored.
pub fn register() {
    let data = std::env::var_os("XDG_DATA_HOME")
        .filter(|d| !d.is_empty())
        .map(PathBuf::from)
        .or_else(|| Some(PathBuf::from(std::env::var_os("HOME")?).join(".local/share")));
    if let (Some(app), Some(data)) = (appimage(), data) {
        let _ = register_in(&data, &app);
    }
}

fn register_in(data: &Path, appimage: &str) -> io::Result<()> {
    let apps = data.join("applications");
    let icons = data.join("icons/hicolor/256x256/apps");
    // The hidden entries and icons the 1.x AppImages (named aquapx) wrote. A local build's own
    // entry is a visible one and stays.
    for id in ["aquapx-settings-qt", "aquapx-settings-appimage"] {
        let old = apps.join(format!("{id}.desktop"));
        if fs::read_to_string(&old).is_ok_and(|t| t.contains("NoDisplay=true")) {
            fs::remove_file(old)?;
        }
    }
    for old in [
        "aquapx-settings-qt-appimage.png",
        "aquapx-settings-appimage.png",
    ] {
        let _ = fs::remove_file(icons.join(old));
    }
    let icon = icons.join(format!("{APPIMAGE}.png"));
    write_if_changed(&icon, PNG_256)?;
    let entry = format!(
        "[Desktop Entry]\nType=Application\nName=Akvarell Settings\nExec=\"{appimage}\"\n\
         Icon={}\nStartupWMClass={APPIMAGE}\nNoDisplay=true\nTerminal=false\n",
        icon.display()
    );
    write_if_changed(&apps.join(format!("{APPIMAGE}.desktop")), entry.as_bytes())
}

fn write_if_changed(path: &Path, data: &[u8]) -> io::Result<()> {
    if fs::read(path).is_ok_and(|was| was == data) {
        return Ok(());
    }
    if let Some(dir) = path.parent() {
        fs::create_dir_all(dir)?;
    }
    fs::write(path, data)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn has_an_icon() {
        assert!(window_icon().is_some());
    }

    #[test]
    fn registers_an_appimage() {
        let data = std::env::temp_dir().join(format!("akvarell-desktop-{}", std::process::id()));
        let apps = data.join("applications");
        fs::create_dir_all(&apps).unwrap();
        fs::write(
            apps.join("aquapx-settings-appimage.desktop"),
            "NoDisplay=true",
        )
        .unwrap();
        fs::write(apps.join("aquapx-settings-qt.desktop"), "Name=mine").unwrap();
        register_in(&data, "/home/me/AppImages/akvarell_settings.appimage").unwrap();
        let entry = fs::read_to_string(apps.join("akvarell-settings-appimage.desktop")).unwrap();
        assert!(entry.contains("Exec=\"/home/me/AppImages/akvarell_settings.appimage\"\n"));
        assert!(entry.contains("NoDisplay=true"));
        assert!(!apps.join("aquapx-settings-appimage.desktop").exists());
        assert!(apps.join("aquapx-settings-qt.desktop").exists());
        fs::remove_dir_all(data).unwrap();
    }
}
