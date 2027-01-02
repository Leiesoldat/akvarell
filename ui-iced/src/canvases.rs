//! The drawn controls the lighting panels share: the color wheel, the brightness bar, the LED row,
//! the temperature bar and the fading curve.
use crate::color::{self, Hsv, Rgb};
use iced::alignment::Vertical;
use iced::mouse::{self, Button, Cursor};
use iced::widget::canvas::{
    self, Action, Cache, Canvas, Event, Frame, Geometry, Path, Program, Stroke, Style, Text,
    gradient,
};
use iced::widget::text::Alignment;
use iced::{Color, Element, Fill, Pixels, Point, Rectangle, Renderer, Size, Theme, border};
use std::f32::consts::TAU;

/// at is the cursor in the control's own coordinates, also while dragging outside of it (where a
/// scroll area hides the cursor from its contents).
fn at(b: Rectangle, cur: Cursor) -> Option<Point> {
    let p = cur.land().position()?;
    Some(Point::new(p.x - b.x, p.y - b.y))
}

enum Mouse {
    Down(Point),
    Move(Point),
    Up,
}

fn mouse_event(ev: &Event, b: Rectangle, cur: Cursor) -> Option<Mouse> {
    match ev {
        Event::Mouse(mouse::Event::ButtonPressed(Button::Left)) if cur.is_over(b) => {
            at(b, cur).map(Mouse::Down)
        }
        Event::Mouse(mouse::Event::CursorMoved { .. }) => at(b, cur).map(Mouse::Move),
        Event::Mouse(mouse::Event::ButtonReleased(Button::Left)) => Some(Mouse::Up),
        _ => None,
    }
}

fn line(from: Point, to: Point, color: Color, width: f32) -> (Path, Stroke<'static>) {
    (
        Path::line(from, to),
        Stroke::default().with_color(color).with_width(width),
    )
}

// --- Color wheel

pub const WHEEL: f32 = 290.0;
const RING: f32 = 10.0;
const GAP: f32 = 8.0;
const HANDLE: f32 = 9.0;
const RADIUS: f32 = WHEEL / 2.0 - RING - GAP - HANDLE;
const RING_RADIUS: f32 = RADIUS + GAP + RING / 2.0;

#[derive(Debug, Clone, Copy)]
pub enum WheelMsg {
    /// The selected color's hue and saturation, picked inside the wheel.
    Pick(f32, f32),
    /// A color's handle on the ring pressed, and dragged to a hue.
    Select(usize),
    Hue(usize, f32),
}

/// The colors on a hue wheel, and around it the ring with the blend from each to the next.
struct Wheel<M> {
    colors: Vec<Rgb>,
    selected: usize,
    /// The selected color with the hue and saturation a black or gray one was given here.
    current: Hsv,
    hue_up: bool,
    send: Option<fn(WheelMsg) -> M>,
}

#[derive(Default)]
struct WheelState {
    disc: Cache,
    drag: Option<WheelDrag>,
}
enum WheelDrag {
    Color,
    Handle(usize),
}

const CENTER: Point = Point::new(WHEEL / 2.0, WHEEL / 2.0);

fn polar(radius: f32, hue: f32) -> Point {
    let a = hue * TAU;
    Point::new(CENTER.x + radius * a.cos(), CENTER.y - radius * a.sin())
}

fn angle(p: Point) -> f32 {
    ((CENTER.y - p.y).atan2(p.x - CENTER.x) / TAU).rem_euclid(1.0)
}

impl<M> Wheel<M> {
    fn hsv(&self, i: usize) -> Hsv {
        if i == self.selected {
            self.current
        } else {
            self.colors[i].hsv()
        }
    }

    fn handle_at(&self, p: Point) -> Option<usize> {
        if self.colors.len() < 2 {
            return None;
        }
        let hit = |i: &usize| p.distance(polar(RING_RADIUS, self.hsv(*i).h)) <= HANDLE + 3.0;
        // The selected handle is drawn on top, so it wins where two overlap.
        Some(self.selected)
            .filter(|i| *i < self.colors.len())
            .into_iter()
            .chain(0..self.colors.len())
            .find(hit)
    }

    fn ring(&self, f: &mut Frame, a: Rgb, b: Rgb) {
        let (from, span) = (a.hsv().h, color::span(a, b, self.hue_up));
        let steps = ((span.abs() * 90.0) as usize).max(8);
        for i in 0..steps {
            let part = |k: f32| from + span * k / steps as f32;
            let c = color::blend(a, b, (i as f32 + 0.5) / steps as f32, self.hue_up);
            let (path, stroke) = line(
                polar(RING_RADIUS, part(i as f32 - 0.1)),
                polar(RING_RADIUS, part(i as f32 + 1.1)),
                c.color(),
                RING,
            );
            f.stroke(&path, stroke);
        }
        if span.abs() > 0.07 {
            // An arrowhead a little before b's handle.
            let sign = span.signum();
            let h = from + span - sign * 0.04;
            let tip = Path::new(|p| {
                p.move_to(polar(RING_RADIUS, h + sign * 0.007));
                p.line_to(polar(RING_RADIUS + 4.0, h - sign * 0.004));
                p.line_to(polar(RING_RADIUS - 4.0, h - sign * 0.004));
                p.close();
            });
            f.fill(&tip, Color::WHITE.scale_alpha(0.86));
        }
    }
}

impl<M> Program<M> for Wheel<M> {
    type State = WheelState;

    fn update(
        &self,
        st: &mut WheelState,
        ev: &Event,
        b: Rectangle,
        cur: Cursor,
    ) -> Option<Action<M>> {
        let send = self.send?;
        let say = |m| Some(Action::publish(send(m)).and_capture());
        let pick = |p: Point| WheelMsg::Pick(angle(p), (p.distance(CENTER) / RADIUS).min(1.0));
        match mouse_event(ev, b, cur)? {
            Mouse::Down(p) => {
                if let Some(i) = self.handle_at(p) {
                    st.drag = Some(WheelDrag::Handle(i));
                    return say(WheelMsg::Select(i));
                }
                if p.distance(CENTER) > RADIUS + GAP {
                    return None;
                }
                st.drag = Some(WheelDrag::Color);
                say(pick(p))
            }
            Mouse::Move(p) => match st.drag.as_ref()? {
                WheelDrag::Color => say(pick(p)),
                WheelDrag::Handle(i) => say(WheelMsg::Hue(*i, angle(p))),
            },
            Mouse::Up => {
                st.drag = None;
                None
            }
        }
    }

    fn draw(
        &self,
        st: &WheelState,
        r: &Renderer,
        theme: &Theme,
        b: Rectangle,
        _: Cursor,
    ) -> Vec<Geometry> {
        // The disc never changes, so it's drawn once.
        let disc = st.disc.draw(r, b.size(), |f| {
            const PARTS: usize = 180;
            for i in 0..PARTS {
                let h = i as f32 / PARTS as f32;
                let (from, to) = (polar(RADIUS, h), polar(RADIUS, h + 1.45 / PARTS as f32));
                let part = Path::new(|p| {
                    p.move_to(CENTER);
                    p.line_to(from);
                    p.line_to(to);
                    p.close();
                });
                let g = gradient::Linear::new(CENTER, from)
                    .add_stop(0.0, Color::WHITE)
                    .add_stop(1.0, color::hue(h).color());
                f.fill(&part, g);
            }
        });
        let mut f = Frame::new(r, b.size());
        let pal = theme.extended_palette();
        f.stroke(
            &Path::circle(CENTER, RING_RADIUS),
            Stroke::default()
                .with_width(RING)
                .with_color(pal.background.weak.color),
        );
        let ring = self.colors.len() >= 2;
        for pair in self.colors.windows(2) {
            self.ring(&mut f, pair[0], pair[1]);
        }
        for i in 0..self.colors.len() {
            let Hsv { h, s, .. } = self.hsv(i);
            let dot = Path::circle(
                polar(RADIUS * s, h),
                if i == self.selected { 8.0 } else { 5.0 },
            );
            for (color, width) in [(Color::BLACK, 3.0), (Color::WHITE, 1.5)] {
                f.stroke(&dot, Stroke::default().with_color(color).with_width(width));
            }
        }
        // The selected handle last, on top.
        let mut order: Vec<usize> = (0..self.colors.len()).collect();
        order.sort_by_key(|i| *i == self.selected);
        for i in order.into_iter().filter(|_| ring) {
            let c = self.colors[i];
            let p = polar(RING_RADIUS, self.hsv(i).h);
            let circle = Path::circle(p, HANDLE);
            f.fill(&circle, c.color());
            let (color, width) = if i == self.selected {
                (pal.primary.base.color, 3.0)
            } else {
                (Color::BLACK.scale_alpha(0.7), 1.5)
            };
            f.stroke(
                &circle,
                Stroke::default().with_color(color).with_width(width),
            );
            f.fill_text(Text {
                content: (i + 1).to_string(),
                position: p,
                color: if c.light() {
                    Color::BLACK
                } else {
                    Color::WHITE
                },
                size: Pixels(11.0),
                align_x: Alignment::Center,
                align_y: Vertical::Center,
                ..Text::default()
            });
        }
        if self.send.is_none() {
            let veil = Path::circle(CENTER, RING_RADIUS + HANDLE + 1.0);
            f.fill(&veil, theme.palette().background.scale_alpha(0.6));
        }
        vec![disc, f.into_geometry()]
    }

    fn mouse_interaction(&self, _: &WheelState, b: Rectangle, cur: Cursor) -> mouse::Interaction {
        if self.send.is_some() && cur.is_over(b) {
            mouse::Interaction::Crosshair
        } else {
            mouse::Interaction::default()
        }
    }
}

/// wheel shows colors (selected: the one being edited); send None: only shown.
pub fn wheel<'a, M: 'a>(
    colors: Vec<Rgb>,
    selected: usize,
    current: Hsv,
    hue_up: bool,
    send: Option<fn(WheelMsg) -> M>,
) -> Element<'a, M> {
    Canvas::new(Wheel {
        colors,
        selected,
        current,
        hue_up,
        send,
    })
    .width(WHEEL)
    .height(WHEEL)
    .into()
}

// --- Brightness bar

struct Brightness<M> {
    color: Hsv,
    send: Option<fn(f32) -> M>,
}

impl<M> Program<M> for Brightness<M> {
    type State = bool;

    fn update(&self, drag: &mut bool, ev: &Event, b: Rectangle, cur: Cursor) -> Option<Action<M>> {
        let send = self.send?;
        let p = match mouse_event(ev, b, cur)? {
            Mouse::Down(p) => {
                *drag = true;
                p
            }
            Mouse::Move(p) if *drag => p,
            Mouse::Move(_) => return None,
            Mouse::Up => {
                *drag = false;
                return None;
            }
        };
        let v = ((p.x - 6.0) / (b.width - 12.0)).clamp(0.0, 1.0);
        Some(Action::publish(send(v)).and_capture())
    }

    fn draw(
        &self,
        _: &bool,
        r: &Renderer,
        theme: &Theme,
        b: Rectangle,
        _: Cursor,
    ) -> Vec<Geometry> {
        let mut f = Frame::new(r, b.size());
        let w = b.width - 12.0;
        let full = Hsv {
            v: 1.0,
            ..self.color
        };
        let g = gradient::Linear::new(Point::new(6.0, 0.0), Point::new(6.0 + w, 0.0))
            .add_stop(0.0, Color::BLACK)
            .add_stop(1.0, full.rgb().color());
        let bar = Path::rounded_rectangle(
            Point::new(6.0, 3.0),
            Size::new(w, 12.0),
            border::Radius::from(3.0),
        );
        f.fill(&bar, g);
        let x = 6.0 + w * self.color.v;
        let mark = Path::new(|p| {
            p.move_to(Point::new(x, 13.0));
            p.line_to(Point::new(x - 5.0, 22.0));
            p.line_to(Point::new(x + 5.0, 22.0));
            p.close();
        });
        f.fill(&mark, theme.palette().text);
        vec![f.into_geometry()]
    }
}

pub fn brightness<'a, M: 'a>(color: Hsv, send: Option<fn(f32) -> M>) -> Element<'a, M> {
    Canvas::new(Brightness { color, send })
        .width(Fill)
        .height(24)
        .into()
}

// --- LED row

/// The LEDs as squares side by side, as in the Qt window.
struct Leds {
    colors: Vec<Rgb>,
    size: f32,
    gap: f32,
}

impl<M> Program<M> for Leds {
    type State = ();

    fn draw(&self, _: &(), r: &Renderer, _: &Theme, b: Rectangle, _: Cursor) -> Vec<Geometry> {
        let mut f = Frame::new(r, b.size());
        for (i, c) in self.colors.iter().enumerate() {
            let led = Path::rounded_rectangle(
                Point::new(i as f32 * (self.size + self.gap), 0.0),
                Size::new(self.size, self.size),
                border::Radius::from(2.0),
            );
            f.fill(&led, c.color());
        }
        vec![f.into_geometry()]
    }
}

pub fn leds<'a, M: 'a>(colors: Vec<Rgb>, size: f32, gap: f32) -> Element<'a, M> {
    let width = colors.len() as f32 * (size + gap) - gap;
    Canvas::new(Leds { colors, size, gap })
        .width(width)
        .height(size)
        .into()
}

// --- Temperature bar

/// The colors an output has over a scale from 0, with a handle at each of the two temperatures
/// its colors belong to, and a mark at the reading.
struct TempBar<M> {
    colors: [Rgb; 2],
    temps: [f64; 2],
    reading: Option<f64>,
    send: fn(usize, f64) -> M,
}

const PAD: f32 = 9.0;

/// scale is the bar's upper end: a little past the highest thing on it.
fn scale(temps: [f64; 2], reading: Option<f64>) -> f64 {
    (temps[0].max(temps[1]).max(reading.unwrap_or(0.0)).max(1.0) * 1.2).ceil()
}

pub fn temp_color(colors: [Rgb; 2], temps: [f64; 2], v: f64) -> Rgb {
    let [a, b] = temps;
    let t = if b > a {
        (v - a) / (b - a)
    } else if v >= b {
        1.0
    } else {
        0.0
    };
    color::blend(colors[0], colors[1], t as f32, true)
}

impl<M> TempBar<M> {
    fn x(&self, v: f64, top: f64, w: f32) -> f32 {
        PAD + (w - 2.0 * PAD) * (v / top).clamp(0.0, 1.0) as f32
    }
}

impl<M> Program<M> for TempBar<M> {
    /// The handle being dragged, and the scale's upper end, which stays put meanwhile.
    type State = Option<(usize, f64)>;

    fn update(
        &self,
        drag: &mut Self::State,
        ev: &Event,
        b: Rectangle,
        cur: Cursor,
    ) -> Option<Action<M>> {
        match mouse_event(ev, b, cur)? {
            Mouse::Down(p) => {
                let top = scale(self.temps, self.reading);
                let near = |i: &usize| (p.x - self.x(self.temps[*i], top, b.width)).abs() <= 11.0;
                *drag = Some(([1, 0].into_iter().find(near)?, top));
                Some(Action::request_redraw().and_capture())
            }
            Mouse::Move(p) => {
                let (i, top) = (*drag)?;
                let v = f64::from(((p.x - PAD) / (b.width - 2.0 * PAD)).clamp(0.0, 1.0)) * top;
                // Whole or half degrees, between its neighbors.
                let v = (v * 2.0).round() / 2.0;
                let v = if i == 0 {
                    v.min((self.temps[1] - 0.5).max(0.0))
                } else {
                    v.max(self.temps[0] + 0.5)
                };
                if v == self.temps[i] {
                    return Some(Action::capture());
                }
                Some(Action::publish((self.send)(i, v)).and_capture())
            }
            Mouse::Up => drag.take().map(|_| Action::request_redraw()),
        }
    }

    fn draw(
        &self,
        drag: &Self::State,
        r: &Renderer,
        theme: &Theme,
        b: Rectangle,
        _: Cursor,
    ) -> Vec<Geometry> {
        let mut f = Frame::new(r, b.size());
        let top = drag.map_or_else(|| scale(self.temps, self.reading), |d| d.1);
        let w = b.width - 2.0 * PAD;
        // The round ends, in the colors there.
        for (x, v) in [(PAD, 0.0), (PAD + w, top)] {
            let end = temp_color(self.colors, self.temps, v).color();
            f.fill(&Path::circle(Point::new(x, 15.0), 7.0), end);
        }
        // In thin slices: a gradient has at most eight colors.
        let n = (w / 2.0).max(1.0) as usize;
        let slice = w / n as f32;
        for i in 0..n {
            let v = (i as f64 + 0.5) / n as f64 * top;
            f.fill_rectangle(
                Point::new(PAD + i as f32 * slice, 8.0),
                Size::new(if i + 1 < n { slice + 0.5 } else { slice }, 14.0),
                temp_color(self.colors, self.temps, v).color(),
            );
        }
        let text = theme.palette().text;
        if let Some(v) = self.reading {
            let x = self.x(v, top, b.width);
            let (path, stroke) = line(Point::new(x, 2.0), Point::new(x, 28.0), text, 2.0);
            f.stroke(&path, stroke);
        }
        for v in self.temps {
            let c = Path::circle(Point::new(self.x(v, top, b.width), 15.0), 7.0);
            f.fill(&c, Color::from_rgba8(40, 40, 40, 0.8));
            f.stroke(
                &c,
                Stroke::default().with_color(Color::WHITE).with_width(2.0),
            );
        }
        vec![f.into_geometry()]
    }

    fn mouse_interaction(
        &self,
        drag: &Self::State,
        b: Rectangle,
        cur: Cursor,
    ) -> mouse::Interaction {
        let top = scale(self.temps, self.reading);
        let over = cur.position_in(b).is_some_and(|p| {
            let near = |v: &f64| (p.x - self.x(*v, top, b.width)).abs() <= 11.0;
            self.temps.iter().any(near)
        });
        if drag.is_some() || over {
            mouse::Interaction::ResizingHorizontally
        } else {
            mouse::Interaction::default()
        }
    }
}

pub fn temp_bar<'a, M: 'a>(
    colors: [Rgb; 2],
    temps: [f64; 2],
    reading: Option<f64>,
    send: fn(usize, f64) -> M,
) -> Element<'a, M> {
    Canvas::new(TempBar {
        colors,
        temps,
        reading,
        send,
    })
    .width(Fill)
    .height(30)
    .into()
}

// --- Range bar

/// A bar from lo to hi in the colors of an effect's ranges, with a handle at each limit between
/// them and a mark at the reading. A click selects the range there.
pub struct Ranges {
    pub lo: i64,
    pub hi: i64,
    pub limits: Vec<i64>,
    /// The range being edited, underlined.
    pub selected: Option<usize>,
    pub reading: Option<f64>,
    /// The bar's colors from lo to hi.
    pub colors: Vec<Rgb>,
    pub on: bool,
}

struct RangeBar<M> {
    r: Ranges,
    select: fn(usize) -> M,
    limit: fn(usize, f64) -> M,
}

impl<M> RangeBar<M> {
    fn x(&self, v: f64, w: f32) -> f32 {
        let span = (self.r.hi - self.r.lo).max(1) as f64;
        PAD + (w - 2.0 * PAD) * ((v - self.r.lo as f64) / span).clamp(0.0, 1.0) as f32
    }
    fn near(&self, x: f32, w: f32) -> Option<usize> {
        // The last one first: where handles lie on each other, it can still go up.
        (0..self.r.limits.len())
            .rev()
            .find(|i| (x - self.x(self.r.limits[*i] as f64, w)).abs() <= 11.0)
    }
}

impl<M> Program<M> for RangeBar<M> {
    type State = Option<usize>;

    fn update(
        &self,
        drag: &mut Option<usize>,
        ev: &Event,
        b: Rectangle,
        cur: Cursor,
    ) -> Option<Action<M>> {
        if !self.r.on {
            return None;
        }
        let r = &self.r;
        let value = |x: f32| {
            let part = ((x - PAD) / (b.width - 2.0 * PAD)).clamp(0.0, 1.0);
            r.lo + (f64::from(part) * (r.hi - r.lo) as f64).round() as i64
        };
        match mouse_event(ev, b, cur)? {
            Mouse::Down(p) => {
                *drag = self.near(p.x, b.width);
                if drag.is_some() {
                    return Some(Action::request_redraw().and_capture());
                }
                let v = value(p.x);
                let range = r.limits.iter().filter(|l| v >= **l).count();
                Some(Action::publish((self.select)(range)).and_capture())
            }
            Mouse::Move(p) => {
                let i = (*drag)?;
                // It stays between its neighbors.
                let lo = if i > 0 { r.limits[i - 1] } else { r.lo };
                let hi = r.limits.get(i + 1).copied().unwrap_or(r.hi);
                let v = value(p.x).max(lo).min(hi);
                if Some(&v) == r.limits.get(i) {
                    return Some(Action::capture());
                }
                Some(Action::publish((self.limit)(i, v as f64)).and_capture())
            }
            Mouse::Up => drag.take().map(|_| Action::request_redraw()),
        }
    }

    fn draw(
        &self,
        drag: &Option<usize>,
        rend: &Renderer,
        theme: &Theme,
        b: Rectangle,
        _: Cursor,
    ) -> Vec<Geometry> {
        let mut f = Frame::new(rend, b.size());
        let r = &self.r;
        let w = b.width - 2.0 * PAD;
        let ends = [(PAD, r.colors.first()), (PAD + w, r.colors.last())];
        for (x, c) in ends {
            let c = c.copied().unwrap_or(color::DARK).color();
            f.fill(&Path::circle(Point::new(x, 15.0), 7.0), c);
        }
        let n = r.colors.len();
        let slice = w / n.max(1) as f32;
        for (i, c) in r.colors.iter().enumerate() {
            f.fill_rectangle(
                Point::new(PAD + i as f32 * slice, 8.0),
                Size::new(if i + 1 < n { slice + 0.5 } else { slice }, 14.0),
                c.color(),
            );
        }
        let pal = theme.extended_palette();
        let limit = |i: usize| r.limits.get(i).map_or(r.hi as f64, |l| *l as f64);
        if let Some(i) = r.selected {
            let from = if i > 0 { limit(i - 1) } else { r.lo as f64 };
            let (path, stroke) = line(
                Point::new(self.x(from, b.width), 27.0),
                Point::new(self.x(limit(i), b.width), 27.0),
                pal.primary.base.color,
                3.0,
            );
            f.stroke(&path, stroke);
        }
        let text = theme.palette().text;
        if let Some(v) = r.reading {
            let x = self.x(v, b.width);
            let (path, stroke) = line(Point::new(x, 1.0), Point::new(x, 24.0), text, 2.0);
            f.stroke(&path, stroke);
        }
        for l in &r.limits {
            let c = Path::circle(Point::new(self.x(*l as f64, b.width), 15.0), 7.0);
            f.fill(&c, Color::from_rgba8(40, 40, 40, 0.8));
            f.stroke(
                &c,
                Stroke::default().with_color(Color::WHITE).with_width(2.0),
            );
        }
        if let Some(l) = drag.and_then(|i| r.limits.get(i)) {
            f.fill_text(Text {
                content: l.to_string(),
                position: Point::new(self.x(*l as f64, b.width).clamp(14.0, b.width - 14.0), 38.0),
                color: text,
                size: Pixels(12.0),
                align_x: Alignment::Center,
                align_y: Vertical::Center,
                ..Text::default()
            });
        }
        vec![f.into_geometry()]
    }

    fn mouse_interaction(
        &self,
        drag: &Option<usize>,
        b: Rectangle,
        cur: Cursor,
    ) -> mouse::Interaction {
        let over = cur.position_in(b);
        if !self.r.on || (over.is_none() && drag.is_none()) {
            mouse::Interaction::default()
        } else if drag.is_some() || over.is_some_and(|p| self.near(p.x, b.width).is_some()) {
            mouse::Interaction::ResizingHorizontally
        } else {
            mouse::Interaction::Pointer
        }
    }
}

pub fn range_bar<'a, M: 'a>(
    r: Ranges,
    select: fn(usize) -> M,
    limit: fn(usize, f64) -> M,
) -> Element<'a, M> {
    Canvas::new(RangeBar { r, select, limit })
        .width(Fill)
        .height(46)
        .into()
}

// --- Reading bar

/// Where a reading is between the values for 0 % and 100 %.
struct ReadingBar {
    from: f64,
    to: f64,
    reading: Option<f64>,
}

impl<M> Program<M> for ReadingBar {
    type State = ();

    fn draw(&self, _: &(), r: &Renderer, theme: &Theme, b: Rectangle, _: Cursor) -> Vec<Geometry> {
        let mut f = Frame::new(r, b.size());
        let v = self.reading.unwrap_or(0.0);
        let lo = self.from.min(v).min(0.0);
        let hi = (self.to + (self.to - lo) * 0.25).max(v).max(lo + 1.0);
        let x = |v: f64| b.width * ((v - lo) / (hi - lo)).clamp(0.0, 1.0) as f32;
        let pal = theme.extended_palette();
        let mut part = |from: f32, to: f32, color: Color| {
            let size = Size::new((to - from).max(0.0), 6.0);
            let bar =
                Path::rounded_rectangle(Point::new(from, 5.0), size, border::Radius::from(3.0));
            f.fill(&bar, color);
        };
        part(0.0, b.width, pal.background.strong.color);
        part(x(self.from), x(self.to), pal.primary.base.color);
        if let Some(v) = self.reading {
            let x = x(v).clamp(1.0, b.width - 1.0);
            let (path, stroke) = line(
                Point::new(x, 0.0),
                Point::new(x, 16.0),
                theme.palette().text,
                2.0,
            );
            f.stroke(&path, stroke);
        }
        vec![f.into_geometry()]
    }
}

pub fn reading_bar<'a, M: 'a>(from: f64, to: f64, reading: Option<f64>) -> Element<'a, M> {
    Canvas::new(ReadingBar { from, to, reading })
        .width(Fill)
        .height(16)
        .into()
}

// --- Fading curve

/// The top of the curve: 100 %.
pub const CURVE_MAX: i64 = 4095;

/// The fading effect's brightness over one pulse as aquasuite draws it: six points between ends
/// that stay at 0 %.
struct Curve<M> {
    points: [i64; 6],
    send: fn(usize, i64) -> M,
}

fn curve_area(b: Size) -> Rectangle {
    Rectangle::new(
        Point::new(34.0, 20.0),
        Size::new(b.width - 48.0, b.height - 30.0),
    )
}

impl<M> Curve<M> {
    /// point 0-7, the fixed ends included
    fn point(&self, a: Rectangle, i: usize) -> Point {
        let v = if i == 0 || i == 7 {
            0
        } else {
            self.points[i - 1]
        };
        Point::new(
            a.x + a.width * i as f32 / 7.0,
            a.y + a.height * (1.0 - v as f32 / CURVE_MAX as f32),
        )
    }
    fn near(&self, a: Rectangle, p: Point) -> Option<usize> {
        (0..6).find(|i| (p.x - self.point(a, i + 1).x).abs() < a.width / 14.0)
    }
}

impl<M> Program<M> for Curve<M> {
    type State = Option<usize>;

    fn update(
        &self,
        drag: &mut Option<usize>,
        ev: &Event,
        b: Rectangle,
        cur: Cursor,
    ) -> Option<Action<M>> {
        let a = curve_area(b.size());
        let p = match mouse_event(ev, b, cur)? {
            Mouse::Down(p) => {
                *drag = self.near(a, p);
                p
            }
            Mouse::Move(p) => p,
            Mouse::Up => return drag.take().map(|_| Action::request_redraw()),
        };
        // Moving over it without dragging: the point under the mouse shows its value.
        let Some(i) = *drag else {
            return cur.is_over(b).then(Action::request_redraw);
        };
        let v = ((a.y + a.height - p.y) / a.height).clamp(0.0, 1.0);
        let v = (v * CURVE_MAX as f32).round() as i64;
        if v == self.points[i] {
            return Some(Action::request_redraw().and_capture());
        }
        Some(Action::publish((self.send)(i, v)).and_capture())
    }

    fn draw(
        &self,
        drag: &Option<usize>,
        r: &Renderer,
        theme: &Theme,
        b: Rectangle,
        cur: Cursor,
    ) -> Vec<Geometry> {
        let mut f = Frame::new(r, b.size());
        let a = curve_area(b.size());
        let pal = theme.extended_palette();
        let (text, accent) = (pal.background.base.text, pal.primary.base.color);
        for pct in [0, 25, 50, 75, 100] {
            let y = a.y + a.height * (1.0 - pct as f32 / 100.0);
            let (path, stroke) = line(
                Point::new(a.x, y),
                Point::new(a.x + a.width, y),
                pal.background.strong.color,
                if pct == 0 { 1.5 } else { 0.6 },
            );
            f.stroke(&path, stroke);
            f.fill_text(Text {
                content: pct.to_string(),
                position: Point::new(a.x - 7.0, y),
                color: text.scale_alpha(0.7),
                size: Pixels(11.0),
                align_x: Alignment::Right,
                align_y: Vertical::Center,
                ..Text::default()
            });
        }
        let points: Vec<Point> = (0..8).map(|i| self.point(a, i)).collect();
        let curve = Path::new(|p| {
            p.move_to(points[0]);
            points[1..].iter().for_each(|x| p.line_to(*x));
        });
        let area = Path::new(|p| {
            p.move_to(points[0]);
            points[1..].iter().for_each(|x| p.line_to(*x));
            p.close();
        });
        f.fill(&area, canvas::Fill::from(accent.scale_alpha(0.45)));
        f.stroke(
            &curve,
            Stroke {
                style: Style::Solid(accent),
                width: 2.0,
                ..Stroke::default()
            },
        );
        let shown = drag.or_else(|| cur.position_in(b).and_then(|p| self.near(a, p)));
        for (i, p) in points.iter().enumerate() {
            let (size, color) = match i {
                0 | 7 => (3.0, pal.background.strong.color),
                _ if Some(i - 1) == shown => (6.0, accent),
                _ => (6.0, text),
            };
            f.fill(&Path::circle(*p, size), color);
        }
        if let Some(i) = shown {
            let p = points[i + 1];
            f.fill_text(Text {
                content: format!("{} %", percent(self.points[i])),
                position: Point::new(p.x, (p.y - 16.0).max(7.0)),
                color: text,
                size: Pixels(12.0),
                align_x: Alignment::Center,
                align_y: Vertical::Center,
                ..Text::default()
            });
        }
        vec![f.into_geometry()]
    }
}

/// percent is a curve point as the window shows it: 2048 is "50", 600 is "14.7".
pub fn percent(v: i64) -> String {
    let p = (v as f64 * 1000.0 / CURVE_MAX as f64).round() / 10.0;
    p.to_string()
}

pub fn curve<'a, M: 'a>(points: [i64; 6], send: fn(usize, i64) -> M) -> Element<'a, M> {
    Canvas::new(Curve { points, send })
        .width(Fill)
        .height(170)
        .into()
}

// --- Pictures from the LEAKSHIELD's display

/// A black and white picture (uiPicture in the plugin): rows from the top, each starting on a new
/// byte, the leftmost pixel in the highest bit.
#[derive(Debug, Clone, Default, serde::Deserialize)]
pub struct Picture {
    #[serde(default)]
    pub name: String,
    pub w: usize,
    pub h: usize,
    /// Hex.
    pub pixels: String,
}

impl Picture {
    /// runs are the lit pixels, side by side ones together: x, y and how many.
    fn runs(&self) -> Vec<(usize, usize, usize)> {
        let nibble = |i: usize| {
            let c = self.pixels.as_bytes().get(i).copied().unwrap_or(b'0');
            (c as char).to_digit(16).unwrap_or(0)
        };
        let row = self.w.div_ceil(8) * 2;
        let mut out: Vec<(usize, usize, usize)> = vec![];
        for y in 0..self.h {
            for x in (0..self.w).filter(|x| nibble(y * row + x / 4) & (8 >> (x % 4)) != 0) {
                match out.last_mut() {
                    Some((from, at, n)) if *at == y && *from + *n == x => *n += 1,
                    _ => out.push((x, y, 1)),
                }
            }
        }
        out
    }
}

impl Picture {
    /// bytes are the pixels' bytes: of an image's brightness, one each.
    pub fn bytes(&self) -> Option<Vec<u8>> {
        let pairs = self.pixels.as_bytes().chunks(2);
        pairs
            .map(|c| u8::from_str_radix(std::str::from_utf8(c).ok()?, 16).ok())
            .collect()
    }

    /// lit says for every pixel, row by row, whether it is.
    pub fn lit(&self) -> Vec<bool> {
        let mut out = vec![false; self.w * self.h];
        for (x, y, n) in self.runs() {
            out[y * self.w + x..][..n].fill(true);
        }
        out
    }

    pub fn from_lit(w: usize, h: usize, lit: &[bool]) -> Self {
        let row = |l: &[bool]| -> String {
            let byte =
                |c: &[bool]| (0..8).fold(0, |b, i| b << 1 | u8::from(c.get(i) == Some(&true)));
            l.chunks(8).map(|c| format!("{:02x}", byte(c))).collect()
        };
        Picture {
            name: String::new(),
            w,
            h,
            pixels: lit.chunks(w).map(row).collect(),
        }
    }

    /// small is the picture scaled down: how much of each pixel's area is lit, row by row.
    fn small(&self, scale: f32) -> (usize, Vec<f32>) {
        let (w, h) = (
            (self.w as f32 * scale) as usize,
            (self.h as f32 * scale) as usize,
        );
        let mut out = vec![0.0; w * h];
        for (x, y, n) in self.runs() {
            let (top, bottom) = (y as f32 * scale, (y + 1) as f32 * scale);
            let (left, right) = (x as f32 * scale, (x + n) as f32 * scale);
            for py in top as usize..(bottom.ceil() as usize).min(h) {
                let high = bottom.min(py as f32 + 1.0) - top.max(py as f32);
                for px in left as usize..(right.ceil() as usize).min(w) {
                    let wide = right.min(px as f32 + 1.0) - left.max(px as f32);
                    out[py * w + px] += high * wide;
                }
            }
        }
        (w, out)
    }
}

struct Bitmap {
    /// Instead of the runs, for a picture that's scaled down.
    small: Option<(usize, Vec<f32>)>,
    runs: Vec<(usize, usize, usize)>,
    scale: f32,
    /// White on black, as on the display; otherwise in the text's color on nothing.
    screen: bool,
}

impl<M> Program<M> for Bitmap {
    type State = ();
    fn draw(&self, _: &(), r: &Renderer, t: &Theme, b: Rectangle, _: Cursor) -> Vec<Geometry> {
        let mut f = Frame::new(r, b.size());
        let color = if self.screen {
            f.fill_rectangle(Point::ORIGIN, b.size(), Color::BLACK);
            Color::WHITE
        } else {
            t.palette().text
        };
        if let Some((w, lit)) = &self.small {
            for (i, lit) in lit.iter().enumerate().filter(|(_, lit)| **lit > 0.02) {
                f.fill_rectangle(
                    Point::new((i % w) as f32, (i / w) as f32),
                    Size::new(1.0, 1.0),
                    Color {
                        a: lit.min(1.0),
                        ..color
                    },
                );
            }
        }
        let s = self.scale;
        for &(x, y, n) in &self.runs {
            f.fill_rectangle(
                Point::new(x as f32 * s, y as f32 * s),
                Size::new(n as f32 * s, s),
                color,
            );
        }
        vec![f.into_geometry()]
    }
}

pub fn picture<'a, M: 'a>(p: &Picture, scale: f32, screen: bool) -> Element<'a, M> {
    let size = (p.w as f32 * scale, p.h as f32 * scale);
    let small = (scale < 1.0).then(|| p.small(scale));
    let runs = if small.is_some() { vec![] } else { p.runs() };
    Canvas::new(Bitmap {
        small,
        runs,
        scale,
        screen,
    })
    .width(size.0)
    .height(size.1)
    .into()
}

// --- Drawing a picture

struct Painter<M> {
    w: usize,
    h: usize,
    lit: Vec<bool>,
    scale: f32,
    /// The pixels the mouse went over, and whether they're lit now.
    send: fn(Vec<(usize, usize)>, bool) -> M,
}

impl<M> Painter<M> {
    fn pixel(&self, p: Point) -> (i32, i32) {
        (
            (p.x / self.scale).floor() as i32,
            (p.y / self.scale).floor() as i32,
        )
    }
}

/// between are the pixels of a line: a quick move skips some.
fn between(a: (i32, i32), b: (i32, i32)) -> Vec<(usize, usize)> {
    let steps = (b.0 - a.0).abs().max((b.1 - a.1).abs());
    (0..=steps)
        .map(|i| {
            let on = |a: i32, b: i32| {
                a + ((b - a) as f32 * i as f32 / steps.max(1) as f32).round() as i32
            };
            (on(a.0, b.0), on(a.1, b.1))
        })
        .filter(|(x, y)| *x >= 0 && *y >= 0)
        .map(|(x, y)| (x as usize, y as usize))
        .collect()
}

impl<M> Program<M> for Painter<M> {
    /// The last pixel, and whether this stroke lights them: the first pixel the other way round.
    type State = Option<((i32, i32), bool)>;

    fn update(
        &self,
        stroke: &mut Self::State,
        ev: &Event,
        b: Rectangle,
        cur: Cursor,
    ) -> Option<Action<M>> {
        let (from, to, on) = match mouse_event(ev, b, cur)? {
            Mouse::Down(p) => {
                let (x, y) = self.pixel(p);
                let on = !*self.lit.get(y as usize * self.w + x as usize)?;
                ((x, y), (x, y), on)
            }
            Mouse::Move(p) => {
                let (last, on) = (*stroke)?;
                (last, self.pixel(p), on)
            }
            Mouse::Up => {
                *stroke = None;
                return None;
            }
        };
        *stroke = Some((to, on));
        Some(Action::publish((self.send)(between(from, to), on)).and_capture())
    }

    fn draw(
        &self,
        _: &Self::State,
        r: &Renderer,
        _: &Theme,
        b: Rectangle,
        _: Cursor,
    ) -> Vec<Geometry> {
        let mut f = Frame::new(r, b.size());
        f.fill_rectangle(Point::ORIGIN, b.size(), Color::BLACK);
        let s = self.scale;
        let lit = Picture::from_lit(self.w, self.h, &self.lit);
        for (x, y, n) in lit.runs() {
            let size = Size::new(n as f32 * s, s);
            f.fill_rectangle(Point::new(x as f32 * s, y as f32 * s), size, Color::WHITE);
        }
        let grid = Color::from_rgb8(0x60, 0x60, 0x60);
        for x in 1..self.w {
            f.fill_rectangle(
                Point::new(x as f32 * s, 0.0),
                Size::new(0.5, b.height),
                grid,
            );
        }
        for y in 1..self.h {
            f.fill_rectangle(Point::new(0.0, y as f32 * s), Size::new(b.width, 0.5), grid);
        }
        vec![f.into_geometry()]
    }

    fn mouse_interaction(&self, _: &Self::State, b: Rectangle, cur: Cursor) -> mouse::Interaction {
        if cur.is_over(b) {
            mouse::Interaction::Crosshair
        } else {
            mouse::Interaction::default()
        }
    }
}

/// painter shows a picture to draw on with the mouse.
pub fn painter<'a, M: 'a>(
    w: usize,
    h: usize,
    lit: Vec<bool>,
    scale: f32,
    send: fn(Vec<(usize, usize)>, bool) -> M,
) -> Element<'a, M> {
    Canvas::new(Painter {
        w,
        h,
        lit,
        scale,
        send,
    })
    .width(w as f32 * scale)
    .height(h as f32 * scale)
    .into()
}

/// What a drawing of one of the D5 Next's pages shows. The pump doesn't send its pictures.
#[derive(Debug, Clone, PartialEq)]
pub enum Sketch {
    /// A name and a smaller line below it.
    Name(String, String),
    /// Two values with what they're of: the first white on black, the second the other way round.
    Values([String; 2], [String; 2]),
    /// A chart of this.
    Chart(String),
    /// A table.
    Rows(Vec<(String, String)>),
}

struct Page {
    sketch: Sketch,
    /// Pages that aren't shown are dim.
    dim: bool,
}

impl<M> Program<M> for Page {
    type State = ();
    fn draw(&self, _: &(), r: &Renderer, _: &Theme, b: Rectangle, _: Cursor) -> Vec<Geometry> {
        let mut f = Frame::new(r, b.size());
        let (w, h) = (b.width, b.height);
        f.fill_rectangle(Point::ORIGIN, b.size(), Color::BLACK);
        let write = |f: &mut Frame, s: &str, x: f32, y: f32, size: f32, side, color| {
            f.fill_text(Text {
                content: s.to_string(),
                position: Point::new(x, y),
                color,
                size: Pixels(size),
                align_x: side,
                align_y: Vertical::Center,
                ..Text::default()
            });
        };
        let (left, mid, right) = (Alignment::Left, Alignment::Center, Alignment::Right);
        match &self.sketch {
            Sketch::Name(name, below) => {
                write(&mut f, name, w / 2.0, h * 0.4, h * 0.3, mid, Color::WHITE);
                write(
                    &mut f,
                    below,
                    w / 2.0,
                    h * 0.76,
                    h * 0.17,
                    mid,
                    Color::WHITE,
                );
            }
            Sketch::Values(of, values) => {
                let top = h * 0.5;
                f.fill_rectangle(Point::new(0.0, top), Size::new(w, h - top), Color::WHITE);
                for (i, color) in [Color::WHITE, Color::BLACK].into_iter().enumerate() {
                    let y = top * (i as f32 + 0.5);
                    write(&mut f, &of[i], 5.0, y, h * 0.16, left, color);
                    write(&mut f, &values[i], w - 5.0, y, h * 0.27, right, color);
                }
            }
            Sketch::Chart(of) => {
                // The same made-up line on every chart: its readings over time aren't known here.
                let line = [0.35, 0.4, 0.55, 0.5, 0.62, 0.8, 0.74, 0.68, 0.72];
                let (x0, y0, high) = (8.0, h - 8.0, h * 0.58);
                let step = (w - 14.0) / (line.len() - 1) as f32;
                let area = Path::new(|p| {
                    p.move_to(Point::new(x0, y0));
                    for (i, v) in line.iter().enumerate() {
                        p.line_to(Point::new(x0 + step * i as f32, y0 - v * high));
                    }
                    p.line_to(Point::new(x0 + step * (line.len() - 1) as f32, y0));
                    p.close();
                });
                f.fill(
                    &area,
                    Color {
                        a: 0.85,
                        ..Color::WHITE
                    },
                );
                f.fill_rectangle(
                    Point::new(x0 - 2.0, 18.0),
                    Size::new(1.0, y0 - 16.0),
                    Color::WHITE,
                );
                write(&mut f, of, w / 2.0, 9.0, h * 0.16, mid, Color::WHITE);
            }
            Sketch::Rows(rows) => {
                let each = (h - 6.0) / rows.len() as f32;
                for (i, (name, value)) in rows.iter().enumerate() {
                    let y = 3.0 + each * (i as f32 + 0.5);
                    write(&mut f, name, 5.0, y, h * 0.15, left, Color::WHITE);
                    write(&mut f, value, w - 5.0, y, h * 0.15, right, Color::WHITE);
                }
            }
        }
        // In a frame of its own, so it lies over the text too.
        let mut over = Frame::new(r, b.size());
        if self.dim {
            over.fill_rectangle(
                Point::ORIGIN,
                b.size(),
                Color {
                    a: 0.65,
                    ..Color::BLACK
                },
            );
        }
        vec![f.into_geometry(), over.into_geometry()]
    }
}

pub fn sketch<'a, M: 'a>(sketch: Sketch, dim: bool) -> Element<'a, M> {
    Canvas::new(Page { sketch, dim })
        .width(128)
        .height(64)
        .into()
}

#[cfg(test)]
mod picture_tests {
    use super::*;

    #[test]
    fn a_line_of_pixels() {
        assert_eq!(between((1, 1), (1, 1)), [(1, 1)]);
        assert_eq!(between((0, 0), (3, 1)), [(0, 0), (1, 0), (2, 1), (3, 1)]);
        assert_eq!(between((1, 0), (-1, 0)), [(1, 0), (0, 0)]);
    }

    #[test]
    fn pixels_there_and_back() {
        let mut lit = vec![false; 23 * 23];
        for i in [0, 7, 8, 22, 23, 300, 528] {
            lit[i] = true;
        }
        let p = Picture::from_lit(23, 23, &lit);
        assert_eq!(p.pixels.len(), 23 * 6);
        assert_eq!(p.lit(), lit);
    }

    #[test]
    fn runs_of_lit_pixels() {
        let p = Picture {
            name: String::new(),
            w: 10,
            h: 2,
            pixels: "01c08040".into(),
        };
        assert_eq!(p.runs(), [(7, 0, 3), (0, 1, 1), (9, 1, 1)]);
        let short = Picture {
            name: String::new(),
            w: 128,
            h: 64,
            pixels: "f".into(),
        };
        assert_eq!(short.runs(), [(0, 0, 4)]);
        let (w, lit) = short.small(0.5);
        assert_eq!(
            (w, lit.len(), &lit[..3]),
            (64, 64 * 32, &[0.5, 0.5, 0.0][..])
        );
    }
}
