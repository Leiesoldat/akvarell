//! LED previews of aquasuite's effects: what each looks like, not what the device computes. The
//! same approximations as the Qt window's and the plugin page's.
use crate::color::{DARK, Hsv, Rgb, hue, mix};
use std::f32::consts::{PI, TAU};

fn scale(c: Rgb, v: f32) -> Rgb {
    let v = v.clamp(0.0, 1.0);
    Rgb(c.0.map(|x| (f32::from(x) * v).round() as u8))
}

fn turn(h: f32) -> Rgb {
    hue(h.rem_euclid(1.0))
}

fn hsv(h: f32, s: f32, v: f32) -> Rgb {
    let h = h.rem_euclid(1.0);
    Hsv { h, s, v }.rgb()
}

/// The same "random" number (0-1) for the same a and b.
fn random(a: i64, b: i64) -> f32 {
    let mut x = (a as u32).wrapping_mul(73_856_093) ^ (b as u32).wrapping_mul(19_349_663);
    x ^= x >> 13;
    x = x.wrapping_mul(0x5bd1_e995);
    x ^= x >> 15;
    (x % 10007) as f32 / 10007.0
}

/// The color a mode is shown in where it has none of its own yet.
pub fn demo_color(name: &str) -> Rgb {
    let c = match name {
        "static" => 0xffaa00,
        "breathing" => 0xe6e600,
        "colorshift" => 0xff00c8,
        "colorchange" => 0x00dce6,
        "blinking" => 0x00dc3c,
        "sequence" => 0x00c8c8,
        "scanner" => 0xff1e1e,
        "laser" => 0x2828ff,
        "wave" => 0xff1414,
        "rain" => 0xe6e6e6,
        "snowfall" | "stardust" => 0xffffff,
        _ => 0x2878ff_u32,
    };
    Rgb([(c >> 16) as u8, (c >> 8) as u8, c as u8])
}

/// Idle and busy in turn.
pub fn load(idle: Rgb, busy: Rgb, t: f32) -> Rgb {
    mix(idle, busy, 0.5 - 0.5 * (t * TAU / 6.0).cos())
}

/// through is the effects that go through a list of colors, in those (None: another effect).
pub fn through(name: &str, t: f32, n: usize, colors: &[Rgb], fade: bool) -> Option<Vec<Rgb>> {
    let at = |i: f32| colors[(i as i64).rem_euclid(colors.len() as i64) as usize];
    let len = n as f32;
    match name {
        "colorsequence" => {
            let k = (t * 14.0 / len).floor();
            let front = (t * 14.0) % len;
            let led = |i| {
                let i = i as f32;
                if i < front {
                    mix(at(k), at(k + 1.0), front - i)
                } else {
                    at(k)
                }
            };
            Some((0..n).map(led).collect())
        }
        "colorchange" => {
            let k = (t / 2.0).floor();
            let c = if fade {
                mix(at(k), at(k + 1.0), t / 2.0 - k)
            } else {
                at(k)
            };
            Some(vec![c; n])
        }
        "blinking" => {
            let c = at(t.floor());
            Some(vec![if t % 1.0 < 0.5 { c } else { scale(c, 0.12) }; n])
        }
        _ => None,
    }
}

/// effect is mode `name` on n LEDs at t seconds, in color c.
pub fn effect(name: &str, t: f32, n: usize, c: Rgb) -> Vec<Rgb> {
    let h = c.hsv().h;
    let len = n as f32;
    let row = |led: &dyn Fn(f32) -> Rgb| (0..n).map(|i| led(i as f32)).collect::<Vec<_>>();
    // How high the reading is, for the effects that follow one.
    let reading = 0.5 + 0.45 * (t * 0.9).sin();
    match name {
        "off" => vec![DARK; n],
        "sysload" => vec![load(Rgb([235; 3]), Rgb([255, 102, 0]), t); n],
        "status" => vec![load(Rgb([235; 3]), Rgb([102, 0, 255]), t); n],
        "rainbow" => row(&|i| turn(i / len - t * 0.15)),
        "swipingrainbow" => {
            let step = (t / 1.6).floor();
            let front = (t % 1.6) / 1.6 * (len + 4.0);
            row(&|i| {
                if (i - front).abs() < 1.5 {
                    Rgb([250; 3])
                } else {
                    turn((step + if i < front { 1.0 } else { 0.0 }) * 0.17)
                }
            })
        }
        "breathing" => vec![scale(c, 0.1 + 0.9 * (0.5 - 0.5 * (t * TAU / 3.0).cos())); n],
        "colorshift" => {
            let swing = 0.5 + 0.5 * (t * TAU / 4.0).sin();
            row(&|i| turn(h - 0.17 * swing * i / len))
        }
        "colorchange" => vec![turn(h + t * 0.08); n],
        "blinking" => vec![if t % 1.0 < 0.5 { c } else { scale(c, 0.18) }; n],
        "colorsequence" => {
            let k = (t * 14.0 / len).floor();
            let front = (t * 14.0) % len;
            row(&|i| {
                let was = turn(-(k - 1.0) * 0.09);
                if i < front {
                    mix(was, turn(-k * 0.09), front - i)
                } else {
                    was
                }
            })
        }
        "sequence" => {
            let head = (t * 12.0) % (len + 8.0);
            row(&|i| {
                let d = head - i;
                if (0.0..8.0).contains(&d) {
                    scale(c, 1.0 - d / 8.0)
                } else {
                    DARK
                }
            })
        }
        "scanner" => {
            let p = (t / 2.4) % 2.0;
            let x = if p < 1.0 { p } else { 2.0 - p } * (len - 1.0);
            row(&|i| {
                let d = if p < 1.0 { x - i } else { i - x };
                if (0.0..7.0).contains(&d) {
                    scale(mix(c, turn(h + 0.12), d / 7.0), 1.0 - d / 9.0)
                } else {
                    DARK
                }
            })
        }
        "laser" => {
            let head = (t * 20.0) % (len + 6.0);
            row(&|i| {
                let d = head - i;
                if (0.0..6.0).contains(&d) {
                    mix(turn(h - 0.15), c, d / 6.0)
                } else {
                    DARK
                }
            })
        }
        "wave" => row(&|i| {
            let v = 0.5 + 0.5 * ((i / 6.0 - t * 1.5) * PI).sin();
            scale(c, v * v)
        }),
        "flame" => {
            let frame = (t * 10.0).floor();
            row(&|i| {
                let at = |f: f32| random(i as i64, f as i64);
                let v = at(frame) + (at(frame + 1.0) - at(frame)) * (t * 10.0 - frame);
                hsv(0.03 + 0.07 * v, 1.0, 0.25 + 0.55 * v)
            })
        }
        "rain" | "snowfall" | "stardust" => {
            let rain = name == "rain";
            let back = if rain { scale(c, 0.12) } else { Rgb([20; 3]) };
            let mut out = vec![back; n];
            let rate = if rain { 6.0 } else { 3.0 };
            let now = (t * rate).floor() as i64;
            for k in now - 8..=now {
                let age = t * rate - k as f32;
                if !(0.0..=8.0).contains(&age) {
                    continue;
                }
                let at = (random(k, 7) * len) as usize;
                let lasts = if name == "stardust" { 3.0 } else { 8.0 };
                let at = if rain { at + (age * 2.0) as usize } else { at };
                out[at % n] = mix(back, c, (1.0 - age / lasts).max(0.0));
            }
            out
        }
        "colorgradient" => row(&|i| turn(h + 0.3 * i / len)),
        "colorswitch" => vec![turn(0.33 * (1.0 - reading)); n],
        "bargraph" => row(&|i| match i / len {
            _ if i >= (reading * len).round() => DARK,
            x if x < 0.25 => Rgb([31, 110, 255]),
            x if x < 0.75 => Rgb([240, 230, 41]),
            _ => Rgb([245; 3]),
        }),
        "soundbars" => {
            let lit = (len * (0.3 + 0.6 * random((t * 6.0) as i64, 3))).floor();
            row(&|i| {
                if i < lit {
                    turn(0.33 - 0.5 * i / len)
                } else {
                    DARK
                }
            })
        }
        "soundflash" => vec![scale(Rgb([31, 61, 255]), 1.0 - (t % 0.6) / 0.6 * 0.8); n],
        "soundslider" => row(&|i| {
            let v = 0.3 + 0.7 * random(i as i64, (t * 8.0) as i64);
            scale(turn(0.33 - 0.2 * i / len), v)
        }),
        "soundshift" => row(&|i| {
            if random(i as i64 + (t * 6.0) as i64, 5) > 0.55 {
                turn(0.4 + 0.4 * random(i as i64, 9))
            } else {
                DARK
            }
        }),
        "ambientpx" => row(&|i| hsv(0.25 + 0.7 * i / len + t * 0.02, 0.35, 0.95)),
        _ => vec![c; n],
    }
}
