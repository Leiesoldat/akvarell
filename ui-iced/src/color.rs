//! Colors as the devices take them (8 bits a channel) and the color math the panels share.
use iced::Color;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Rgb(pub [u8; 3]);

/// Hue, saturation and brightness, each 0-1.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Hsv {
    pub h: f32,
    pub s: f32,
    pub v: f32,
}

/// What an LED that's off looks like in a preview.
pub const DARK: Rgb = Rgb([46, 46, 46]);

impl Rgb {
    pub fn parse(s: &str) -> Option<Rgb> {
        let s = s.trim();
        let s = s.strip_prefix('#').unwrap_or(s);
        if s.len() != 6 || !s.bytes().all(|b| b.is_ascii_hexdigit()) {
            return None;
        }
        let n = u32::from_str_radix(s, 16).ok()?;
        Some(Rgb([(n >> 16) as u8, (n >> 8) as u8, n as u8]))
    }
    /// "#rrggbb", as the settings have it.
    pub fn hex(self) -> String {
        let [r, g, b] = self.0;
        format!("#{r:02x}{g:02x}{b:02x}")
    }
    pub fn color(self) -> Color {
        let [r, g, b] = self.0;
        Color::from_rgb8(r, g, b)
    }
    pub fn hsv(self) -> Hsv {
        let [r, g, b] = self.0.map(|x| x as f32 / 255.0);
        let (max, min) = (r.max(g).max(b), r.min(g).min(b));
        let d = max - min;
        let h = if d == 0.0 {
            0.0
        } else if max == r {
            ((g - b) / d).rem_euclid(6.0)
        } else if max == g {
            (b - r) / d + 2.0
        } else {
            (r - g) / d + 4.0
        };
        Hsv {
            h: h / 6.0,
            s: if max == 0.0 { 0.0 } else { d / max },
            v: max,
        }
    }
    /// Whether text on this color should be dark.
    pub fn light(self) -> bool {
        let [r, g, b] = self.0.map(f32::from);
        0.299 * r + 0.587 * g + 0.114 * b > 140.0
    }
}

impl Hsv {
    pub fn rgb(self) -> Rgb {
        let f = |n: f32| {
            let k = (n + self.h * 6.0).rem_euclid(6.0);
            let x = self.v - self.v * self.s * k.min(4.0 - k).clamp(0.0, 1.0);
            (x.clamp(0.0, 1.0) * 255.0).round() as u8
        };
        Rgb([f(5.0), f(3.0), f(1.0)])
    }
}

pub fn hue(h: f32) -> Rgb {
    Hsv { h, s: 1.0, v: 1.0 }.rgb()
}

/// mix goes straight from a to b (in RGB).
pub fn mix(a: Rgb, b: Rgb, t: f32) -> Rgb {
    let t = t.clamp(0.0, 1.0);
    let x = |i: usize| {
        let (a, b) = (f32::from(a.0[i]), f32::from(b.0[i]));
        (a + (b - a) * t).round() as u8
    };
    Rgb([x(0), x(1), x(2)])
}

/// span is the way from hue a to hue b: up the hues (red, yellow, green, cyan, blue, purple), as
/// the Farbwerk blends (checked on hardware 2026-12-08), or else the short way round.
pub fn span(a: Rgb, b: Rgb, up: bool) -> f32 {
    let d = b.hsv().h - a.hsv().h;
    if up {
        d.rem_euclid(1.0)
    } else if d > 0.5 {
        d - 1.0
    } else if d <= -0.5 {
        d + 1.0
    } else {
        d
    }
}

/// blend is the color at t (0-1) between a and b by hue, going the way span says.
pub fn blend(a: Rgb, b: Rgb, t: f32, up: bool) -> Rgb {
    let t = t.clamp(0.0, 1.0);
    if t == 0.0 || t == 1.0 {
        return if t == 0.0 { a } else { b };
    }
    let (x, y) = (a.hsv(), b.hsv());
    Hsv {
        h: (x.h + span(a, b, up) * t).rem_euclid(1.0),
        s: x.s + (y.s - x.s) * t,
        v: x.v + (y.v - x.v) * t,
    }
    .rgb()
}

/// The palette: black and white, then the hues, each in full and a little lighter.
pub fn palette() -> impl Iterator<Item = Rgb> {
    let hues = (0..15).flat_map(|i| {
        let h = i as f32 / 15.0;
        let light = Hsv {
            h: h + 1.0 / 30.0,
            s: 0.85,
            v: 1.0,
        };
        [hue(h), light.rgb()]
    });
    [Rgb([0; 3]), Rgb([255; 3])].into_iter().chain(hues)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn hex() {
        assert_eq!(Rgb::parse("#00Ff80"), Some(Rgb([0, 255, 128])));
        assert_eq!(Rgb::parse("00ff80").unwrap().hex(), "#00ff80");
        for bad in ["", "#fff", "#00ff8", "+00ff8", "00ff80a", "größe1"] {
            assert_eq!(Rgb::parse(bad), None, "{bad}");
        }
    }

    #[test]
    fn hsv_keeps_every_color() {
        for r in (0..=255).step_by(15) {
            for g in (0..=255).step_by(15) {
                for b in (0..=255).step_by(15) {
                    let c = Rgb([r as u8, g as u8, b as u8]);
                    assert_eq!(c.hsv().rgb(), c);
                }
            }
        }
    }

    #[test]
    fn farbwerk_blends_up_the_hues() {
        let (green, red) = (Rgb([0, 255, 0]), Rgb([255, 0, 0]));
        assert_eq!(blend(green, red, 0.5, true), Rgb([0, 0, 255])); // through blue
        assert_eq!(blend(green, red, 0.5, false), Rgb([255, 255, 0])); // through yellow
        assert_eq!(blend(green, red, -1.0, true), green);
        assert_eq!(blend(green, red, 2.0, true), red);
    }
}
