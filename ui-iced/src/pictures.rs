//! The LEAKSHIELD's icons and logo on its Display tab: draws them, or takes them from an image
//! file. The plugin reads the file and fits it to the size; what's lit is decided here.
use crate::canvases::{self, Picture};
use crate::parts::{self, note};
use iced::widget::{button, column, container, row, rule, slider, space, text};
use iced::{Center, Element, Fill};

pub const LOGO: &str = "logo";

#[derive(Debug, Clone)]
pub enum Msg {
    /// Opens a picture to change it, or closes it again.
    Open(Option<String>),
    /// Asks for an image file; its brightness, pixel by pixel (None: no file chosen).
    Choose,
    Chosen(Result<Option<Picture>, String>),
    From(i32),
    Invert,
    Clear,
    Original,
    /// Lights these pixels, or turns them off.
    Paint(Vec<(usize, usize)>, bool),
    Save,
}

#[derive(Debug, PartialEq)]
pub enum Then {
    Nothing,
    Choose(String),
    /// The picture's name and pixels.
    Save(String, String),
    Fail(String),
}

pub struct Editor {
    pub name: String,
    w: usize,
    h: usize,
    lit: Vec<bool>,
    was: Vec<bool>,
    original: Option<Vec<bool>>,
    /// An image's brightness, from which on a pixel is lit (in %), and whether it's inverted.
    image: Option<Vec<u8>>,
    from: i32,
    invert: bool,
    choosing: bool,
    pub saving: bool,
}

impl Editor {
    pub fn new(now: &Picture, name: &str, original: Option<&Picture>) -> Self {
        Editor {
            name: name.to_string(),
            w: now.w,
            h: now.h,
            lit: now.lit(),
            was: now.lit(),
            original: original.map(Picture::lit),
            image: None,
            from: 50,
            invert: false,
            choosing: false,
            saving: false,
        }
    }

    fn use_image(&mut self) {
        if let Some(im) = &self.image {
            let lit = |v: &u8| (i32::from(*v) * 100 >= self.from * 255) != self.invert;
            self.lit = im.iter().map(lit).collect();
        }
    }

    pub fn update(&mut self, m: Msg) -> Then {
        match m {
            Msg::Open(_) => {}
            Msg::Choose => {
                if !self.choosing {
                    self.choosing = true;
                    return Then::Choose(self.name.clone());
                }
            }
            Msg::Chosen(r) => {
                self.choosing = false;
                match r {
                    Ok(Some(p)) if p.name == self.name => {
                        let Some(im) = p.bytes().filter(|b| b.len() == self.w * self.h) else {
                            return Then::Fail("Bad answer from the Akvarell plugin".into());
                        };
                        self.image = Some(im);
                        self.invert = false;
                        self.use_image();
                    }
                    Ok(_) => {} // none chosen, or another picture was opened meanwhile
                    Err(e) => return Then::Fail(format!("The image can't be used: {e}")),
                }
            }
            Msg::From(v) => {
                self.from = v;
                self.use_image();
            }
            Msg::Invert => {
                self.invert = !self.invert;
                self.lit.iter_mut().for_each(|l| *l = !*l);
            }
            Msg::Clear => self.draw(vec![false; self.w * self.h]),
            Msg::Original => {
                if let Some(o) = self.original.clone() {
                    self.draw(o);
                }
            }
            Msg::Paint(pixels, on) => {
                for (x, y) in pixels.into_iter().filter(|p| p.0 < self.w && p.1 < self.h) {
                    self.lit[y * self.w + x] = on;
                }
            }
            Msg::Save => {
                if self.changed() && !self.saving {
                    self.saving = true;
                    let p = Picture::from_lit(self.w, self.h, &self.lit);
                    return Then::Save(self.name.clone(), p.pixels);
                }
            }
        }
        Then::Nothing
    }

    /// draw shows other pixels, which don't come from an image.
    fn draw(&mut self, lit: Vec<bool>) {
        self.lit = lit;
        self.image = None;
        self.invert = false;
    }

    fn changed(&self) -> bool {
        self.lit != self.was
    }

    fn view(&self, label: String) -> Element<'_, Msg> {
        let scale = if self.name == LOGO { 4.0 } else { 11.0 };
        let plain = |label, m: Option<Msg>| {
            button(text(label))
                .style(button::secondary)
                .on_press_maybe(m)
        };
        let original = self.original.as_ref().filter(|o| **o != self.lit);
        let mut tools = column![
            text(label).size(14),
            row![
                plain("Choose image…", (!self.choosing).then_some(Msg::Choose)),
                plain("Invert", Some(Msg::Invert)),
                plain("Clear", Some(Msg::Clear)),
            ]
            .spacing(8),
        ]
        .spacing(12)
        .width(Fill);
        if self.image.is_some() {
            tools = tools.push(
                row![
                    text("Lit from"),
                    slider(1..=100, self.from, Msg::From),
                    text(format!("{} %", self.from)).width(44),
                ]
                .spacing(10)
                .align_y(Center),
            );
            tools = tools.push(note(
                "How bright a pixel of the image has to be. Moving this starts again from the image.",
            ));
        }
        tools = tools.push(note(format!(
            "Draw with the mouse, or choose a PNG, JPEG or GIF. An image of exactly {} × {} pixels is \
             taken over pixel for pixel; any other is fitted in.",
            self.w, self.h
        )));
        if self.original.is_some() {
            tools = tools.push(plain("Original picture", original.map(|_| Msg::Original)));
        }
        let save = (self.changed() && !self.saving).then_some(Msg::Save);
        tools = tools.push(
            row![
                button(if self.saving { "Saving…" } else { "Save" }).on_press_maybe(save),
                plain("Close", Some(Msg::Open(None))),
            ]
            .spacing(8),
        );
        row![
            canvases::painter(self.w, self.h, self.lit.clone(), scale, Msg::Paint),
            tools
        ]
        .spacing(24)
        .into()
    }
}

/// view is the box with every picture, and below it the one that's being changed.
pub fn view<'a>(
    logo: &'a Picture,
    icons: Vec<(&'a str, &'a Picture)>,
    editor: Option<&'a Editor>,
    spoken: impl Fn(&str) -> String,
) -> Element<'a, Msg> {
    let open = editor.map_or("", |e| e.name.as_str());
    let tile = |name: &'a str, p: &'a Picture, scale: f32| {
        let chosen = name == open;
        button(canvases::picture(p, scale, true))
            .padding(5)
            .style(move |t, s| parts::choice_style(t, s, chosen))
            .on_press(Msg::Open((!chosen).then(|| name.to_string())))
    };
    let icons = icons.into_iter().map(|(n, p)| tile(n, p, 1.0).into());
    let head = row![
        text("Icons and logo").size(14),
        note("Click one to change it, on every page that shows it."),
    ]
    .spacing(16)
    .align_y(Center);
    let all = row![
        container(row(icons).spacing(6).wrap().vertical_spacing(6)).width(Fill),
        space().width(8),
        tile(LOGO, logo, 0.625),
    ]
    .align_y(Center);
    let mut c = column![head, all].spacing(12);
    if let Some(e) = editor {
        let label = if e.name == LOGO {
            "Logo".to_string()
        } else {
            format!("Icon: {}", spoken(&e.name).to_lowercase())
        };
        c = c.push(rule::horizontal(1)).push(e.view(label));
    }
    parts::boxed(c)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn pic(name: &str, lit: &[bool]) -> Picture {
        Picture {
            name: name.into(),
            ..Picture::from_lit(3, 2, lit)
        }
    }

    #[test]
    fn draws_and_takes_an_image() {
        let now = pic("fan", &[false; 6]);
        let old = pic("fan", &[true, false, false, false, false, false]);
        let mut e = Editor::new(&now, "fan", Some(&old));
        assert_eq!(e.update(Msg::Save), Then::Nothing, "nothing changed");

        e.update(Msg::Paint(vec![(2, 1), (9, 9)], true));
        assert_eq!(e.update(Msg::Save), Then::Save("fan".into(), "0020".into()));
        assert_eq!(e.update(Msg::Save), Then::Nothing, "saved twice");
        e.saving = false;

        assert_eq!(e.update(Msg::Choose), Then::Choose("fan".into()));
        let image = Picture {
            name: "fan".into(),
            w: 3,
            h: 2,
            pixels: "00407f80c0ff".into(),
        };
        e.update(Msg::Chosen(Ok(Some(image.clone()))));
        assert_eq!(e.lit, [false, false, false, true, true, true]);
        e.update(Msg::Invert);
        assert_eq!(e.lit, [true, true, true, false, false, false]);
        e.update(Msg::From(80));
        assert_eq!(e.lit, [true, true, true, true, true, false]);
        e.update(Msg::Original);
        assert_eq!(e.lit, old.lit());
        e.update(Msg::From(10));
        assert_eq!(e.lit, old.lit(), "the image is gone");

        // No file, an answer for another picture, and a wrong one change nothing.
        e.update(Msg::Chosen(Ok(None)));
        let mut other = image.clone();
        other.name = "flow".into();
        e.update(Msg::Chosen(Ok(Some(other))));
        let mut short = image;
        short.pixels = "00".into();
        assert!(matches!(
            e.update(Msg::Chosen(Ok(Some(short)))),
            Then::Fail(_)
        ));
        assert_eq!(e.lit, old.lit());
    }
}
