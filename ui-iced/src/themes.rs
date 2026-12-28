//! Color themes: the system's light or dark look (the default) or one of the Qt window's
//! palettes. The choice is kept in the same file as the Qt window's
//! (~/.config/akvarell/settings-window.conf, theme= under [General]), so both open alike.
use iced::theme::Palette;
use iced::{Color, Theme, color};
use std::fmt;
use std::path::PathBuf;

#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Choice {
    pub id: &'static str,
    name: &'static str,
    /// Window, text and highlight colors; None: the system's look.
    colors: Option<(Color, Color, Color)>,
}

impl fmt::Display for Choice {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str(self.name)
    }
}

const fn choice(
    id: &'static str,
    name: &'static str,
    window: Color,
    text: Color,
    hl: Color,
) -> Choice {
    Choice {
        id,
        name,
        colors: Some((window, text, hl)),
    }
}

pub const ALL: [Choice; 10] = [
    Choice {
        id: "system",
        name: "System",
        colors: None,
    },
    choice(
        "nord",
        "Nord",
        color!(0x2e3440),
        color!(0xeceff4),
        color!(0x88c0d0),
    ),
    choice(
        "catppuccin-mocha",
        "Catppuccin Mocha",
        color!(0x1e1e2e),
        color!(0xcdd6f4),
        color!(0x89b4fa),
    ),
    choice(
        "catppuccin-latte",
        "Catppuccin Latte",
        color!(0xeff1f5),
        color!(0x4c4f69),
        color!(0x1e66f5),
    ),
    choice(
        "one-dark",
        "Atom One Dark",
        color!(0x282c34),
        color!(0xabb2bf),
        color!(0x61afef),
    ),
    choice(
        "one-light",
        "Atom One Light",
        color!(0xfafafa),
        color!(0x383a42),
        color!(0x4078f2),
    ),
    choice(
        "material",
        "Material",
        color!(0x263238),
        color!(0xeeffff),
        color!(0x80cbc4),
    ),
    choice(
        "monokai",
        "Monokai",
        color!(0x272822),
        color!(0xf8f8f2),
        color!(0xa6e22e),
    ),
    choice(
        "solarized-dark",
        "Solarized Dark",
        color!(0x002b36),
        color!(0x93a1a1),
        color!(0x268bd2),
    ),
    choice(
        "solarized-light",
        "Solarized Light",
        color!(0xfdf6e3),
        color!(0x586e75),
        color!(0x268bd2),
    ),
];

impl Choice {
    /// The iced theme; None lets iced follow the system's light or dark setting.
    pub fn theme(&self) -> Option<Theme> {
        let (background, text, primary) = self.colors?;
        Some(Theme::custom(
            self.name,
            Palette {
                background,
                text,
                primary,
                success: color!(0x4f9a4f),
                warning: color!(0xd08a2e),
                danger: color!(0xb83a32),
            },
        ))
    }
}

fn by_id(id: &str) -> Choice {
    ALL.into_iter().find(|c| c.id == id).unwrap_or(ALL[0])
}

fn file() -> Option<PathBuf> {
    let config = std::env::var_os("XDG_CONFIG_HOME")
        .filter(|d| !d.is_empty())
        .map(PathBuf::from)
        .or_else(|| Some(PathBuf::from(std::env::var_os("HOME")?).join(".config")))?;
    Some(config.join("akvarell/settings-window.conf"))
}

pub fn saved() -> Choice {
    let text = file().and_then(|f| std::fs::read_to_string(f).ok());
    by_id(theme_in(text.as_deref().unwrap_or("")).unwrap_or("system"))
}

pub fn save(c: Choice) -> std::io::Result<()> {
    let Some(f) = file() else { return Ok(()) };
    let old = match std::fs::read_to_string(&f) {
        Ok(t) => t,
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => String::new(),
        Err(e) => return Err(e), // there, but unreadable: don't write over it
    };
    if let Some(dir) = f.parent() {
        std::fs::create_dir_all(dir)?;
    }
    std::fs::write(f, with_theme(&old, c.id))
}

fn is_theme(line: &str) -> bool {
    line.split_once('=')
        .is_some_and(|(k, _)| k.trim() == "theme")
}

fn theme_in(text: &str) -> Option<&str> {
    let line = text.lines().find(|l| is_theme(l))?;
    Some(line.split_once('=')?.1.trim())
}

/// with_theme is the file's text with theme= set and every other line kept.
fn with_theme(text: &str, id: &str) -> String {
    let entry = format!("theme={id}");
    let mut lines: Vec<&str> = text.lines().collect();
    if let Some(i) = lines.iter().position(|l| is_theme(l)) {
        lines[i] = &entry;
    } else if let Some(i) = lines.iter().position(|l| l.trim() == "[General]") {
        lines.insert(i + 1, &entry);
    } else {
        lines.splice(0..0, ["[General]", &entry]);
    }
    lines.join("\n") + "\n"
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn theme_file() {
        assert_eq!(with_theme("", "nord"), "[General]\ntheme=nord\n");
        let t = "[General]\nother=1\ntheme=nord\n\n[More]\nx=2\n";
        assert_eq!(theme_in(t), Some("nord"));
        assert_eq!(
            with_theme(t, "monokai"),
            "[General]\nother=1\ntheme=monokai\n\n[More]\nx=2\n"
        );
        assert_eq!(
            with_theme("[General]\nother=1\n", "nord"),
            "[General]\ntheme=nord\nother=1\n"
        );
        assert_eq!(by_id("gone").id, "system");
    }
}
