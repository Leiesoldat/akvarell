//! Prototype of the settings window in iced (Release 2.1 idea): a mode list, the color wheel, an
//! LED row, a slider and a switch. It doesn't talk to the plugin or any device. "Animate LEDs"
//! and the resize button are there for the checks in README.md.
use iced::mouse;
use iced::widget::{button, canvas, column, container, pick_list, row, slider, text, toggler};
use iced::{
    Color, Element, Length, Point, Rectangle, Renderer, Size, Subscription, Task, Theme, window,
};
use std::time::Instant;

const SMALL: Size = Size::new(420.0, 540.0);
const TALL: Size = Size::new(560.0, 760.0);

struct App {
    hue: f32,
    sat: f32,
    bright: f32,
    fade: bool,
    mode: Option<&'static str>,
    animate: bool,
    tall: bool,
    start: Instant,
    /// LEDs the row has moved along by.
    shift: f32,
}
#[derive(Debug, Clone)]
enum Msg {
    Wheel(f32, f32),
    Bright(f32),
    Fade(bool),
    Mode(&'static str),
    Animate(bool),
    Frame(Instant),
    Resize,
}

fn hsv(h: f32, s: f32, v: f32) -> Color {
    let f = |n: f32| {
        let k = (n + h / 60.0) % 6.0;
        v - v * s * k.min(4.0 - k).clamp(0.0, 1.0)
    };
    Color::from_rgb(f(5.0), f(3.0), f(1.0))
}

impl App {
    fn new() -> Self {
        App {
            hue: 200.0,
            sat: 0.8,
            bright: 100.0,
            fade: true,
            mode: Some("Color sequence"),
            animate: false,
            tall: false,
            start: Instant::now(),
            shift: 0.0,
        }
    }
    fn update(&mut self, m: Msg) -> Task<Msg> {
        match m {
            Msg::Wheel(h, s) => {
                self.hue = h;
                self.sat = s
            }
            Msg::Bright(b) => self.bright = b,
            Msg::Fade(f) => self.fade = f,
            Msg::Mode(m) => self.mode = Some(m),
            Msg::Animate(on) => {
                self.animate = on;
                self.start = Instant::now();
                self.shift = 0.0
            }
            // 15 LEDs a second
            Msg::Frame(now) => {
                self.shift = (now.duration_since(self.start).as_secs_f32() * 15.0) % 30.0
            }
            Msg::Resize => {
                self.tall = !self.tall;
                let size = if self.tall { TALL } else { SMALL };
                return window::latest().and_then(move |id| window::resize(id, size));
            }
        }
        Task::none()
    }
    fn subscription(&self) -> Subscription<Msg> {
        if self.animate {
            window::frames().map(Msg::Frame)
        } else {
            Subscription::none()
        }
    }
    fn view(&self) -> Element<'_, Msg> {
        container(
            column![
                pick_list(["Color sequence", "Wave", "Blinking"], self.mode, Msg::Mode),
                canvas(Wheel {
                    hue: self.hue,
                    sat: self.sat
                })
                .width(260)
                .height(260),
                canvas(Leds {
                    c: hsv(self.hue, self.sat, self.bright / 100.0),
                    shift: self.shift
                })
                .width(Length::Fill)
                .height(20),
                text(format!(
                    "Hue {:.0}  Sat {:.0} %  Brightness {:.0} %",
                    self.hue,
                    self.sat * 100.0,
                    self.bright
                )),
                slider(0.0..=100.0, self.bright, Msg::Bright),
                row![
                    toggler(self.fade).label("Fade").on_toggle(Msg::Fade),
                    toggler(self.animate)
                        .label("Animate LEDs")
                        .on_toggle(Msg::Animate),
                ]
                .spacing(24),
                button(if self.tall {
                    "Shrink the window"
                } else {
                    "Grow the window"
                })
                .on_press(Msg::Resize),
            ]
            .spacing(14),
        )
        .padding(20)
        .into()
    }
}

struct Wheel {
    hue: f32,
    sat: f32,
}
impl canvas::Program<Msg> for Wheel {
    type State = bool;
    fn update(
        &self,
        drag: &mut bool,
        ev: &canvas::Event,
        b: Rectangle,
        cur: mouse::Cursor,
    ) -> Option<canvas::Action<Msg>> {
        let hit = |p: Point| {
            let (dx, dy) = (p.x - b.center_x(), p.y - b.center_y());
            let h = dy.atan2(dx).to_degrees().rem_euclid(360.0);
            Msg::Wheel(h, (dx.hypot(dy) / (b.width / 2.0 - 2.0)).min(1.0))
        };
        match ev {
            canvas::Event::Mouse(mouse::Event::ButtonPressed(mouse::Button::Left))
                if cur.is_over(b) =>
            {
                *drag = true;
                cur.position()
                    .map(|p| canvas::Action::publish(hit(p)).and_capture())
            }
            canvas::Event::Mouse(mouse::Event::ButtonReleased(_)) => {
                *drag = false;
                None
            }
            canvas::Event::Mouse(mouse::Event::CursorMoved { .. }) if *drag => cur
                .position()
                .map(|p| canvas::Action::publish(hit(p)).and_capture()),
            _ => None,
        }
    }
    fn draw(
        &self,
        _: &bool,
        r: &Renderer,
        _: &Theme,
        b: Rectangle,
        _: mouse::Cursor,
    ) -> Vec<canvas::Geometry> {
        let mut f = canvas::Frame::new(r, b.size());
        let c = f.center();
        let rad = b.width / 2.0 - 2.0;
        for i in 0..180 {
            let (a, z) = (
                (i as f32 * 2.0).to_radians(),
                (i as f32 * 2.0 + 2.6).to_radians(),
            );
            let e = Point::new(c.x + rad * a.cos(), c.y + rad * a.sin());
            let p = canvas::Path::new(|p| {
                p.move_to(c);
                p.line_to(e);
                p.line_to(Point::new(c.x + rad * z.cos(), c.y + rad * z.sin()));
                p.close()
            });
            f.fill(
                &p,
                canvas::gradient::Linear::new(c, e)
                    .add_stop(0.0, Color::WHITE)
                    .add_stop(1.0, hsv(i as f32 * 2.0, 1.0, 1.0)),
            );
        }
        let h = self.hue.to_radians();
        let p = Point::new(
            c.x + rad * self.sat * h.cos(),
            c.y + rad * self.sat * h.sin(),
        );
        f.stroke(
            &canvas::Path::circle(p, 7.0),
            canvas::Stroke::default()
                .with_width(2.5)
                .with_color(Color::BLACK),
        );
        vec![f.into_geometry()]
    }
}
struct Leds {
    c: Color,
    shift: f32,
}
impl canvas::Program<Msg> for Leds {
    type State = ();
    fn draw(
        &self,
        _: &(),
        r: &Renderer,
        _: &Theme,
        b: Rectangle,
        _: mouse::Cursor,
    ) -> Vec<canvas::Geometry> {
        let mut f = canvas::Frame::new(r, b.size());
        let w = b.width / 30.0;
        for i in 0..30 {
            let k = 1.0 - (i as f32 - self.shift).rem_euclid(30.0) / 40.0;
            f.fill_rectangle(
                Point::new(i as f32 * w + 1.0, 2.0),
                Size::new(w - 2.0, 16.0),
                Color::from_rgb(self.c.r * k, self.c.g * k, self.c.b * k),
            );
        }
        vec![f.into_geometry()]
    }
}
fn main() -> iced::Result {
    iced::application(App::new, App::update, App::view)
        .title("Akvarell Settings (iced prototype)")
        .theme(Theme::CatppuccinMocha)
        .subscription(App::subscription)
        .window(window::Settings {
            size: SMALL,
            platform_specific: window::settings::PlatformSpecific {
                application_id: "akvarell-settings-iced".into(),
                ..Default::default()
            },
            ..Default::default()
        })
        .run()
}
