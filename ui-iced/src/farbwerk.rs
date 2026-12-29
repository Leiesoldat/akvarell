//! The Farbwerk's four RGB outputs: mode and colors (or CoolerControl's), the temperature range of
//! the modes that follow one, and the output's own options.
use crate::canvases::{self, CURVE_MAX, WheelMsg, percent, temp_color};
use crate::color::{self, DARK, Hsv, Rgb};
use crate::plugin::{Edits, Lighting, Mode, State};
use iced::widget::{
    Column, Row, button, column, container, pick_list, row, slider, space, svg, text, text_input,
    toggler, tooltip,
};
use iced::{Center, Element, Fill, Font, Theme, border, font};
use serde_json::{Value, json};
use std::fmt;

const MAX_TEMP: f64 = 300.0;
const LEDS: usize = 30;

/// A box to type in. The text typed is kept while the box has the focus, so it isn't rewritten
/// under the cursor; a valid value counts at once.
#[derive(Debug, Clone, Copy, PartialEq)]
pub enum Field {
    /// Red, green, blue in %
    Channel(usize),
    Hex,
    Brightness,
    Temp(usize),
    Filter,
    Curve(usize),
    Threshold,
    Smoothing,
}

impl Field {
    pub fn id(self) -> iced::widget::Id {
        iced::widget::Id::from(format!("fw-{self:?}"))
    }
}

#[derive(Debug, Clone)]
pub enum Msg {
    Own(bool),
    /// Opens the mode list (the window shows it).
    PickMode,
    Mode(String),
    CopyFrom(Name),
    Copy,
    Select(usize),
    Wheel(WheelMsg),
    Bright(f32),
    Color(Rgb),
    Typed(Field, String),
    Step(Field, f64),
    /// The box being typed in lost the focus, or Enter was pressed.
    Done,
    Temp(usize, f64),
    Strip(Strip),
    Refresh(i32),
    FadeSpeed(i32),
    Optimized(bool),
    Fading(bool),
    Curve(usize, i64),
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub enum Strip {
    Grb,
    Brg,
}
impl fmt::Display for Strip {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str(match self {
            Strip::Grb => "12V, Green, Red, Blue",
            Strip::Brg => "12V, Blue, Red, Green",
        })
    }
}

/// An output by number (0-3), as the copy list shows it.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Name(pub usize);
impl fmt::Display for Name {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        write!(f, "RGB Output {}", self.0 + 1)
    }
}

/// What this window holds of an output beside the settings: things the settings don't keep (the
/// colors of a mode that uses fewer, a range that isn't valid yet).
#[derive(Clone)]
struct Output {
    n: usize,
    /// Mode and colors are set here; otherwise they show CoolerControl's.
    own: bool,
    mode: String,
    colors: [Rgb; 4],
    selected: usize,
    /// The selected color; keeps its hue while it's black or gray.
    hsv: Hsv,
    temps: [f64; 2],
    copy: Name,
}

pub struct Outputs {
    all: [Output; 4],
    draft: Option<(Field, String)>,
}

impl Output {
    fn new(st: &State, n: usize) -> Self {
        let mut o = Output {
            n,
            own: false,
            mode: "static".into(),
            colors: [[0, 0, 255], [255, 0, 0], [0, 255, 0], [255, 255, 255]].map(Rgb),
            selected: 0,
            hsv: Rgb([0, 0, 255]).hsv(),
            temps: [0.0; 2],
            copy: Name(if n == 0 { 1 } else { 0 }),
        };
        let set = st.setting(&["lighting", &o.key()]).cloned();
        o.own = set.is_some();
        match set.and_then(|v| serde_json::from_value(v).ok()) {
            Some(l) => o.show(st, &l),
            None => o.show_coolercontrol(st),
        }
        let range = st.setting(&["farbwerk", &o.number()]);
        o.temps = [0, 1].map(|i| {
            range
                .and_then(|r| r.get(i))
                .and_then(Value::as_f64)
                .unwrap_or(0.0)
        });
        o
    }

    fn key(&self) -> String {
        format!("fw{}", self.n + 1)
    }
    fn number(&self) -> String {
        (self.n + 1).to_string()
    }

    /// show takes over a mode and its colors, from the settings or CoolerControl.
    fn show(&mut self, st: &State, l: &Lighting) {
        if self.find(st, &l.mode).is_some() {
            self.mode.clone_from(&l.mode);
        }
        for (mine, c) in self.colors.iter_mut().zip(&l.colors) {
            if let Some(c) = Rgb::parse(c) {
                *mine = c;
            }
        }
        // A load mode without its two colors (CoolerControl's, or set in 1.0) has its defaults.
        if let Some(m) = self.mode(st)
            && l.colors.len() != m.color_labels.len()
        {
            let defaults = m.defaults.clone();
            self.take_defaults(&defaults);
        }
        self.select(st, self.selected);
    }
    fn show_coolercontrol(&mut self, st: &State) {
        if let Some(l) = st.coolercontrol.get(&self.key()) {
            self.show(st, l);
        }
    }
    fn take_defaults(&mut self, defaults: &[String]) {
        for (mine, c) in self.colors.iter_mut().zip(defaults) {
            *mine = Rgb::parse(c).unwrap_or(*mine);
        }
    }

    fn find<'a>(&self, st: &'a State, name: &str) -> Option<&'a Mode> {
        st.output(&self.key())?
            .modes
            .iter()
            .find(|m| m.name == name)
    }
    fn mode<'a>(&self, st: &'a State) -> Option<&'a Mode> {
        self.find(st, &self.mode)
    }
    /// How many colors the mode has.
    fn count(&self, st: &State) -> usize {
        self.mode(st)
            .map_or(0, |m| m.color_labels.len().max(m.min).min(4))
    }

    fn select(&mut self, st: &State, i: usize) {
        self.selected = i.min(self.count(st).saturating_sub(1));
        self.hsv = self.colors[self.selected].hsv();
    }
    /// set_hsv changes the selected color.
    fn set_hsv(&mut self, c: Hsv) {
        self.hsv = c;
        self.colors[self.selected] = c.rgb();
    }
    fn set_color(&mut self, c: Rgb) {
        let mut new = c.hsv();
        if new.s == 0.0 {
            new.h = self.hsv.h; // black, gray and white have no hue of their own
        }
        self.hsv = new;
        self.colors[self.selected] = c;
    }

    fn lighting(&self, st: &State) -> Value {
        if !self.own {
            return Value::Null;
        }
        let colors: Vec<String> = self.colors[..self.count(st)]
            .iter()
            .map(|c| c.hex())
            .collect();
        json!({"mode": self.mode, "colors": colors})
    }

    fn valid_range(&self) -> bool {
        self.temps[1] > self.temps[0]
    }

    /// option is one of the output's own options, if the plugin knows it.
    fn option<'a>(&self, st: &'a State, name: &str) -> Option<&'a Value> {
        st.setting(&["farbwerk_options", &self.number(), name])
    }
    fn int(&self, st: &State, name: &str) -> Option<i64> {
        self.option(st, name)?.as_i64()
    }
    fn on(&self, st: &State, name: &str) -> bool {
        self.option(st, name).and_then(Value::as_bool) == Some(true)
    }
    fn curve(&self, st: &State) -> Option<[i64; 6]> {
        let v = self.option(st, "fade_curve")?.as_array()?;
        let v: Option<Vec<i64>> = v.iter().map(Value::as_i64).collect();
        v?.try_into().ok()
    }

    /// leds is the output's strip at t seconds. Its LEDs are all driven alike.
    fn leds(&self, st: &State, t: f32) -> Rgb {
        let Some(m) = self.mode(st) else { return DARK };
        let c = self.colors;
        if m.kind == "temp" {
            let v = reading(st, m).unwrap_or(0.0);
            return temp_color([c[0], c[1]], self.temps, v);
        }
        preview(m, c, t)
    }
}

/// preview is the color of a mode that doesn't follow a temperature, at t seconds.
fn preview(m: &Mode, c: [Rgb; 4], t: f32) -> Rgb {
    use std::f32::consts::TAU;
    match m.name.as_str() {
        "off" => DARK,
        "rotating" => color::hue((t / 12.0).rem_euclid(1.0)),
        // From one color to the other and back.
        "sector" => color::blend(c[0], c[1], 1.0 - ((t / 6.0) % 2.0 - 1.0).abs(), true),
        // Idle and busy in turn.
        _ if !m.color_labels.is_empty() => {
            color::mix(c[0], c[1], 0.5 - 0.5 * (t * TAU / 6.0).cos())
        }
        _ => c[0],
    }
}

fn moves(m: &Mode) -> bool {
    m.name == "rotating" || m.name == "sector" || !m.color_labels.is_empty()
}

fn reading(st: &State, m: &Mode) -> Option<f64> {
    st.readings.get(&m.source)?.value
}

/// sensor_text is a temperature mode's sensor and what it reads.
fn sensor_text(st: &State, m: &Mode) -> String {
    match st.readings.get(&m.source) {
        None => String::new(),
        Some(r) => match r.value {
            None => format!("{}: no reading", r.label),
            Some(v) => format!("{}: {v:.1} {}", r.label, r.unit),
        },
    }
}

/// tuning is a load mode's threshold or smoothing as set, or its default.
fn tuning(st: &State, mode: &str, name: &str) -> f64 {
    let default = match (name, mode) {
        ("smoothing", _) => 8.0,
        (_, "sysload") => 50.0,
        _ => 20.0,
    };
    st.setting(&["load", mode, name])
        .and_then(Value::as_f64)
        .unwrap_or(default)
}

/// one_decimal writes 30 as "30" and 30.25 as "30.3".
fn one_decimal(v: f64) -> String {
    ((v * 10.0).round() / 10.0).to_string()
}

impl Outputs {
    pub fn new(st: &State) -> Self {
        Outputs {
            all: std::array::from_fn(|n| Output::new(st, n)),
            draft: None,
        }
    }

    /// refresh shows CoolerControl's lighting as it is now, where it isn't set here.
    pub fn refresh(&mut self, st: &State) {
        for o in self.all.iter_mut().filter(|o| !o.own) {
            o.show_coolercontrol(st);
        }
    }

    /// typing is the box being typed in.
    pub fn typing(&self) -> Option<Field> {
        self.draft.as_ref().map(|d| d.0)
    }

    /// moves: output n's LED row is animated.
    pub fn moves(&self, st: &State, n: usize) -> bool {
        self.all[n].mode(st).is_some_and(moves)
    }

    /// update changes output n and returns the settings to save.
    pub fn update(&mut self, st: &State, n: usize, msg: Msg) -> Edits {
        let mut edits = Edits::new();
        match msg {
            Msg::Typed(field, text) => {
                self.set_text(st, n, field, &text, &mut edits);
                self.draft = Some((field, text));
                return edits;
            }
            Msg::Copy => {
                let from = self.all[n].copy.0;
                self.copy(st, from, n, &mut edits);
            }
            Msg::Step(field, by) => {
                if let Some(v) = self.all[n].value(st, field) {
                    self.all[n].set_value(st, field, v + by, &mut edits);
                }
            }
            msg => self.all[n].update(st, msg, &mut edits),
        }
        self.draft = None;
        edits
    }

    fn set_text(&mut self, st: &State, n: usize, field: Field, text: &str, edits: &mut Edits) {
        let o = &mut self.all[n];
        if field == Field::Hex {
            if let Some(c) = Rgb::parse(text) {
                o.set_color(c);
                o.save_lighting(st, edits);
            }
            return;
        }
        // Either decimal sign.
        if let Ok(v) = text.trim().replace(',', ".").parse::<f64>()
            && v.is_finite()
        {
            o.set_value(st, field, v, edits);
        }
    }

    /// copy takes over another output's mode, colors, range and options.
    fn copy(&mut self, st: &State, from: usize, to: usize, edits: &mut Edits) {
        let src = self.all[from].clone();
        let o = &mut self.all[to];
        o.own = src.own;
        o.mode.clone_from(&src.mode);
        o.colors = src.colors;
        o.select(st, 0);
        o.save_lighting(st, edits);
        if src.valid_range() {
            o.temps = src.temps;
            o.save_range(edits);
        }
        // Only where the plugin knows this output's options already.
        let theirs = st.setting(&["farbwerk_options", &src.number()]);
        if st.setting(&["farbwerk_options", &o.number()]).is_some()
            && let Some(theirs) = theirs.and_then(Value::as_object)
        {
            for (name, v) in theirs {
                o.save_option(name, v.clone(), edits);
            }
        }
    }
}

fn put(edits: &mut Edits, path: &[&str], v: Value) {
    edits.insert(path.iter().map(|s| s.to_string()).collect(), v);
}

impl Output {
    fn save_lighting(&self, st: &State, edits: &mut Edits) {
        put(edits, &["lighting", &self.key()], self.lighting(st));
    }
    /// save_range saves the temperatures, unless color 2's isn't above color 1's (yet).
    fn save_range(&self, edits: &mut Edits) {
        if self.valid_range() {
            put(edits, &["farbwerk", &self.number()], json!(self.temps));
        }
    }
    fn save_option(&self, name: &str, v: Value, edits: &mut Edits) {
        put(edits, &["farbwerk_options", &self.number(), name], v);
    }

    fn update(&mut self, st: &State, msg: Msg, edits: &mut Edits) {
        match msg {
            Msg::Own(on) => {
                self.own = on;
                if !on {
                    self.show_coolercontrol(st); // the output goes back to that
                }
            }
            Msg::Mode(name) => {
                let Some(m) = self.find(st, &name) else {
                    return;
                };
                if self.own && self.mode == name {
                    return;
                }
                self.own = true; // choosing a mode here sets it here
                self.mode = name;
                self.take_defaults(&m.defaults);
                self.select(st, 0);
            }
            Msg::Select(i) => return self.select(st, i),
            // Picked while black: at full brightness, or nothing would change.
            Msg::Wheel(WheelMsg::Pick(h, s)) => {
                let v = if self.hsv.v > 0.0 { self.hsv.v } else { 1.0 };
                self.set_hsv(Hsv { h, s, v });
            }
            Msg::Wheel(WheelMsg::Select(i)) => return self.select(st, i),
            Msg::Wheel(WheelMsg::Hue(i, h)) => {
                if i != self.selected {
                    self.select(st, i);
                }
                let full = |x: f32| if x > 0.0 { x } else { 1.0 };
                let (s, v) = (full(self.hsv.s), full(self.hsv.v));
                self.set_hsv(Hsv { h, s, v });
            }
            Msg::Bright(v) => self.set_hsv(Hsv { v, ..self.hsv }),
            Msg::Color(c) => self.set_color(c),
            Msg::Temp(i, v) => return self.set_value(st, Field::Temp(i), v, edits),
            Msg::Strip(s) => {
                let s = if s == Strip::Brg { "brg" } else { "grb" };
                return self.save_option("strip", json!(s), edits);
            }
            Msg::Refresh(v) => return self.save_option("refresh", json!(v), edits),
            Msg::FadeSpeed(v) => return self.save_option("fade_speed", json!(v), edits),
            Msg::Optimized(on) => return self.save_option("optimized", json!(on), edits),
            Msg::Fading(on) => return self.save_option("fading", json!(on), edits),
            Msg::Curve(i, v) => {
                if let Some(mut c) = self.curve(st) {
                    c[i] = v.clamp(0, CURVE_MAX);
                    self.save_option("fade_curve", json!(c), edits);
                }
                return;
            }
            Msg::CopyFrom(name) => {
                self.copy = name;
                return;
            }
            Msg::PickMode | Msg::Done | Msg::Copy | Msg::Typed(..) | Msg::Step(..) => return,
        }
        self.save_lighting(st, edits);
    }

    /// value is what a number box shows (None: not known).
    fn value(&self, st: &State, field: Field) -> Option<f64> {
        Some(match field {
            Field::Channel(i) => f64::from(self.colors[self.selected].0[i]) / 2.55,
            Field::Brightness => f64::from(self.hsv.v) * 100.0,
            Field::Temp(i) => self.temps[i],
            Field::Filter => self.int(st, "filter")? as f64,
            Field::Curve(i) => self.curve(st)?[i] as f64 * 100.0 / CURVE_MAX as f64,
            Field::Threshold => tuning(st, &self.mode, "threshold"),
            Field::Smoothing => tuning(st, &self.mode, "smoothing"),
            Field::Hex => return None,
        })
    }

    fn set_value(&mut self, st: &State, field: Field, v: f64, edits: &mut Edits) {
        let whole = |lo: f64, hi: f64| json!(v.clamp(lo, hi).round() as i64);
        match field {
            Field::Channel(i) => {
                let mut c = self.colors[self.selected];
                c.0[i] = (v.clamp(0.0, 100.0) / 100.0 * 255.0).round() as u8;
                self.set_color(c);
                self.save_lighting(st, edits);
            }
            Field::Brightness => {
                let v = (v.clamp(0.0, 100.0) / 100.0) as f32;
                self.set_hsv(Hsv { v, ..self.hsv });
                self.save_lighting(st, edits);
            }
            Field::Temp(i) => {
                self.temps[i] = (v.clamp(0.0, MAX_TEMP) * 10.0).round() / 10.0;
                self.save_range(edits);
            }
            Field::Filter => self.save_option("filter", whole(0.0, 255.0), edits),
            Field::Curve(i) => {
                let v = (v.clamp(0.0, 100.0) / 100.0 * CURVE_MAX as f64).round() as i64;
                self.update(st, Msg::Curve(i, v), edits);
            }
            Field::Threshold => put(edits, &["load", &self.mode, "threshold"], whole(1.0, 100.0)),
            Field::Smoothing => put(edits, &["load", &self.mode, "smoothing"], whole(0.0, 300.0)),
            Field::Hex => {}
        }
    }
}

// --- The tab

fn note<'a>(s: impl text::IntoFragment<'a>) -> iced::widget::Text<'a> {
    text(s).style(|t: &Theme| text::Style {
        color: Some(t.palette().text.scale_alpha(0.72)),
    })
}

fn boxed<'a>(content: impl Into<Element<'a, Msg>>) -> Element<'a, Msg> {
    container(content)
        .width(Fill)
        .padding(14)
        .style(|t: &Theme| container::Style {
            border: border::rounded(6)
                .width(1)
                .color(t.extended_palette().background.strong.color),
            ..container::Style::default()
        })
        .into()
}

/// A small square in a color.
fn chip<'a>(c: Rgb, size: f32) -> Element<'a, Msg> {
    container(space().width(size).height(size))
        .style(move |t: &Theme| container::Style {
            background: Some(c.color().into()),
            border: border::rounded(2)
                .width(1)
                .color(t.extended_palette().background.strong.color),
            ..container::Style::default()
        })
        .into()
}

/// A setting's name with its control, the controls in line below each other.
fn setting<'a>(name: &'a str, control: impl Into<Element<'a, Msg>>) -> Element<'a, Msg> {
    row![
        text(name).width(iced::FillPortion(4)),
        container(control).width(iced::FillPortion(5))
    ]
    .spacing(12)
    .align_y(Center)
    .into()
}

impl Outputs {
    /// A box to type a value in, with - and + where that helps.
    fn field<'a>(
        &self,
        field: Field,
        value: String,
        unit: &'a str,
        step: Option<f64>,
        enabled: bool,
    ) -> Element<'a, Msg> {
        let shown = match &self.draft {
            Some((f, typed)) if *f == field => typed.clone(),
            _ => value,
        };
        let input = text_input("Unknown", &shown)
            .id(field.id())
            .width(70)
            .padding([4, 8])
            .on_input_maybe(enabled.then_some(move |s| Msg::Typed(field, s)))
            .on_submit_maybe(enabled.then_some(Msg::Done));
        let mut r = row![input].spacing(6).align_y(Center);
        if !unit.is_empty() {
            r = r.push(text(unit));
        }
        if let Some(by) = step {
            for (label, by) in [("-", -by), ("+", by)] {
                r = r.push(
                    button(text(label).width(Fill).align_x(Center))
                        .width(28)
                        .padding([4, 0])
                        .style(button::secondary)
                        .on_press_maybe(enabled.then_some(Msg::Step(field, by))),
                );
            }
        }
        r.into()
    }

    fn number<'a>(
        &self,
        st: &State,
        o: &Output,
        field: Field,
        unit: &'a str,
        step: Option<f64>,
        enabled: bool,
    ) -> Element<'a, Msg> {
        let value = o.value(st, field).map_or(String::new(), one_decimal);
        self.field(field, value, unit, step, enabled)
    }

    /// view is output n's tab; t: seconds, for the LED row.
    pub fn view<'a>(&'a self, st: &'a State, n: usize, t: f32) -> Element<'a, Msg> {
        let o = &self.all[n];
        let mut page = column![
            boxed(self.header(st, o, t)),
            boxed(row![self.color_section(st, o), self.options(st, o)].spacing(28)),
        ]
        .spacing(12);
        if o.fades(st)
            && let Some(points) = o.curve(st)
        {
            let boxes = (0..6).map(|i| {
                let v = percent(points[i]);
                container(self.field(Field::Curve(i), v, "%", None, true))
                    .width(Fill)
                    .into()
            });
            page = page.push(boxed(
                column![
                    text("Fading effect: brightness over one pulse"),
                    note("Drag the points, or type their values."),
                    canvases::curve(points, Msg::Curve),
                    Row::with_children(boxes).spacing(8),
                ]
                .spacing(8),
            ));
        }
        page.into()
    }

    fn header<'a>(&'a self, st: &'a State, o: &'a Output, t: f32) -> Element<'a, Msg> {
        let label = o.mode(st).map_or(o.mode.as_str(), |m| m.label.as_str());
        let others: Vec<Name> = (0..4).filter(|i| *i != o.n).map(Name).collect();
        let mut c = column![
            row![
                text(label).size(17),
                tooltip(
                    button(icon(MODE_ICON, 20.0))
                        .padding(4)
                        .style(icon_style)
                        .on_press(Msg::PickMode),
                    container("Select LED mode")
                        .padding([4, 8])
                        .style(container::bordered_box),
                    tooltip::Position::Bottom,
                ),
                space().width(Fill),
                note("Copy settings from"),
                pick_list(others, Some(o.copy), Msg::CopyFrom),
                button("Copy").style(button::secondary).on_press(Msg::Copy),
            ]
            .spacing(8)
            .align_y(Center),
            canvases::leds(vec![o.leds(st, t); LEDS], 12.0, 3.0),
            toggler(o.own)
                .label("Set mode and colors here (CoolerControl's lighting setting is ignored)")
                .on_toggle(Msg::Own),
        ]
        .spacing(12);
        let cc = st.coolercontrol.get(&o.key());
        if !o.own {
            c = c.push(note(
                "Mode and colors follow CoolerControl. Choosing a mode here sets them here.",
            ));
        } else if let Some(cc) = cc.filter(|cc| !cc.mode.is_empty()) {
            let label = o
                .find(st, &cc.mode)
                .map_or(cc.mode.as_str(), |m| m.label.as_str());
            let mut line = row![note(format!("CoolerControl's setting (ignored): {label}"))]
                .spacing(6)
                .align_y(Center);
            for color in cc.colors.iter().filter_map(|c| Rgb::parse(c)) {
                line = line.push(chip(color, 12.0));
            }
            c = c.push(line);
        }
        c.into()
    }

    fn color_section<'a>(&'a self, st: &'a State, o: &'a Output) -> Element<'a, Msg> {
        let n = o.count(st);
        let on = o.own && n > 0;
        let color = o.colors[o.selected];
        let mut fields = Column::new().spacing(8).width(160);
        if n > 1 {
            for i in 0..n {
                let chosen = i == o.selected;
                fields = fields.push(
                    button(
                        row![chip(o.colors[i], 14.0), text(o.color_name(st, i))]
                            .spacing(8)
                            .align_y(Center),
                    )
                    .width(Fill)
                    .padding([5, 8])
                    .style(move |t: &Theme, status| choice_style(t, status, chosen))
                    .on_press_maybe(on.then_some(Msg::Select(i))),
                );
            }
        }
        for (i, name) in ["R", "G", "B"].into_iter().enumerate() {
            fields = fields.push(
                row![
                    text(name).width(14),
                    self.number(st, o, Field::Channel(i), "%", None, on)
                ]
                .spacing(8)
                .align_y(Center),
            );
        }
        let hex = color.hex()[1..].to_uppercase();
        fields = fields.push(
            row![
                text("#").width(14),
                self.field(Field::Hex, hex, "", None, on)
            ]
            .spacing(8)
            .align_y(Center),
        );
        let send: Option<fn(WheelMsg) -> Msg> = if on { Some(Msg::Wheel) } else { None };
        let shown = o.colors[..n].to_vec();
        let chips: Vec<Rgb> = color::palette().collect();
        let palette = Column::with_children(chips.chunks(2).map(|pair| {
            Row::with_children(pair.iter().map(|&c| {
                button(space())
                    .width(16)
                    .height(16)
                    .padding(0)
                    .style(move |t: &Theme, _| button::Style {
                        background: Some(c.color().scale_alpha(if on { 1.0 } else { 0.35 }).into()),
                        border: border::width(1)
                            .color(t.extended_palette().background.strong.color),
                        ..button::Style::default()
                    })
                    .on_press_maybe(on.then_some(Msg::Color(c)))
                    .into()
            }))
            .spacing(3)
            .into()
        }))
        .spacing(2);
        let bright: Option<fn(f32) -> Msg> = if on { Some(Msg::Bright) } else { None };
        column![
            row![
                fields,
                canvases::wheel(shown, o.selected, o.hsv, true, send),
                palette
            ]
            .spacing(12),
            row![
                text("Brightness"),
                self.number(st, o, Field::Brightness, "%", None, on),
                canvases::brightness(o.hsv, bright),
            ]
            .spacing(10)
            .align_y(Center),
        ]
        .spacing(10)
        .width(510)
        .into()
    }

    fn options<'a>(&'a self, st: &'a State, o: &'a Output) -> Element<'a, Msg> {
        let mut c = Column::new().spacing(12).width(Fill);
        let mode = o.mode(st);
        if let Some(m) = mode.filter(|m| m.kind == "temp") {
            c = c.push(text(sensor_text(st, m)));
            for (i, name) in ["Color 1 at", "Color 2 at"].into_iter().enumerate() {
                c = c.push(setting(
                    name,
                    self.number(st, o, Field::Temp(i), "°C", Some(1.0), true),
                ));
            }
            let colors = [o.colors[0], o.colors[1]];
            c = c.push(canvases::temp_bar(
                colors,
                o.temps,
                reading(st, m),
                Msg::Temp,
            ));
            let [a, b] = o.temps.map(one_decimal);
            c = c.push(if o.valid_range() {
                note(format!(
                    "Below {a} °C the output stays color 1, above {b} °C color 2. In between it \
                     blends up the hues, as the ring around the color wheel shows."
                ))
            } else {
                text("Color 2's temperature must be above color 1's. It's saved once it is.")
                    .style(text::danger)
            });
        }
        let load = mode.filter(|m| !m.color_labels.is_empty());
        if let Some(m) = load {
            let what = if m.name == "sysload" {
                "Busy when the CPU load is at least"
            } else {
                "Busy when the GPU load is at least"
            };
            c = c
                .push(setting(
                    what,
                    self.number(st, o, Field::Threshold, "%", Some(5.0), true),
                ))
                .push(setting(
                    "averaged over",
                    self.number(st, o, Field::Smoothing, "s", Some(1.0), true),
                ))
                .push(note(
                    "Shared by every output in this mode. A longer average keeps a short spike \
                     from switching the colors.",
                ));
        }
        if st.setting(&["farbwerk_options", &o.number()]).is_none() {
            return c
                .push(note(
                    "The plugin hasn't read this output's options yet (it does within a minute \
                     of starting, with the Farbwerk connected). Press Reload in a moment.",
                ))
                .into();
        }
        let strip = match o.option(st, "strip").and_then(Value::as_str) {
            Some("brg") => Strip::Brg,
            _ => Strip::Grb,
        };
        c = c.push(setting(
            "Strip type",
            pick_list([Strip::Grb, Strip::Brg], Some(strip), Msg::Strip).width(Fill),
        ));
        // As aquasuite shows them for the mode set here: the filter only where a sensor sets the
        // color, no fading in the rotating modes. All of them while CoolerControl sets the mode.
        if !o.own || mode.is_some_and(|m| m.kind == "temp") {
            c = c.push(setting(
                "Low-pass filter for the source",
                self.number(st, o, Field::Filter, "", Some(1.0), true),
            ));
        }
        if let Some(m) = load {
            return c
                .push(note(format!(
                    "{} doesn't use the refresh speed, optimized colors or fading effect; \
                     they're kept for the other modes.",
                    m.label
                )))
                .into();
        }
        c = c.push(setting(
            "Refresh speed",
            steps(o.int(st, "refresh"), Msg::Refresh),
        ));
        c = c.push(
            toggler(o.on(st, "optimized"))
                .label("Optimized colors for Aqua Computer LED strip")
                .on_toggle(Msg::Optimized),
        );
        if o.option(st, "optimized").is_none() {
            c = c.push(note(
                "The Farbwerk's setting isn't known; it's kept unless you switch this.",
            ));
        }
        if o.can_fade() {
            c = c.push(
                toggler(o.on(st, "fading"))
                    .label("Fading effect")
                    .on_toggle(Msg::Fading),
            );
        }
        if o.fades(st) {
            c = c.push(setting(
                "Effect speed",
                steps(o.int(st, "fade_speed"), Msg::FadeSpeed),
            ));
        }
        c.into()
    }

    /// picker is the mode list for output n.
    pub fn picker<'a>(&'a self, st: &'a State, n: usize, t: f32) -> Element<'a, Msg> {
        let o = &self.all[n];
        let Some(out) = st.output(&o.key()) else {
            return space().into();
        };
        let mut c = Column::new().spacing(6);
        let mut section = "";
        for m in &out.modes {
            let title = section_of(m);
            if title != section {
                c = c.push(text(title).font(BOLD));
                section = title;
            }
            c = c.push(o.card(st, m, t));
        }
        c.into()
    }

    /// chosen is about how far down the mode list output n's mode is (0-1).
    pub fn chosen(&self, st: &State, n: usize) -> f32 {
        let o = &self.all[n];
        let modes = st.output(&o.key()).map_or(&[][..], |out| &out.modes);
        let i = modes.iter().position(|m| m.name == o.mode).unwrap_or(0);
        i as f32 / modes.len().saturating_sub(1).max(1) as f32
    }
}

/// The modes come from the plugin with the ones that follow a temperature last.
fn section_of(m: &Mode) -> &'static str {
    if m.kind == "temp" {
        "Follow a temperature"
    } else {
        "Effects"
    }
}

const BOLD: Font = Font {
    weight: font::Weight::Bold,
    ..Font::DEFAULT
};

/// A slider for one of aquasuite's 1-20 settings.
fn steps<'a>(v: Option<i64>, send: fn(i32) -> Msg) -> Element<'a, Msg> {
    let label = v.map_or("Unknown".to_string(), |v| v.to_string());
    row![
        slider(1..=20, v.unwrap_or(1) as i32, send),
        text(label).width(if v.is_some() { 24 } else { 64 })
    ]
    .spacing(10)
    .align_y(Center)
    .into()
}

/// The button that opens the mode list.
const MODE_ICON: &[u8] = include_bytes!("../icons/led-ring.svg");

fn icon<'a>(file: &'static [u8], size: f32) -> Element<'a, Msg> {
    svg(svg::Handle::from_memory(file))
        .width(size)
        .height(size)
        .style(|t: &Theme, _| svg::Style {
            color: Some(t.palette().text),
        })
        .into()
}

/// An icon without a frame, until the mouse is on it.
fn icon_style(t: &Theme, status: button::Status) -> button::Style {
    let hover = matches!(status, button::Status::Hovered | button::Status::Pressed);
    button::Style {
        background: hover.then(|| t.extended_palette().background.strong.color.into()),
        border: border::rounded(4),
        ..button::Style::default()
    }
}

fn choice_style(t: &Theme, status: button::Status, chosen: bool) -> button::Style {
    let pal = t.extended_palette();
    let hover = matches!(status, button::Status::Hovered | button::Status::Pressed);
    let (color, width) = if chosen {
        (pal.primary.base.color, 2.0)
    } else {
        (pal.background.strong.color, 1.0)
    };
    button::Style {
        background: hover.then(|| pal.background.weak.color.into()),
        text_color: t.palette().text,
        border: border::rounded(4).width(width).color(color),
        ..button::Style::default()
    }
}

impl Output {
    fn color_name(&self, st: &State, i: usize) -> String {
        let Some(m) = self.mode(st) else {
            return String::new();
        };
        match m.color_labels.get(i) {
            Some(role) => role.clone(),
            None if m.kind == "temp" => {
                format!("Color {} ({})", i + 1, if i == 0 { "low" } else { "high" })
            }
            None => format!("Color {}", i + 1),
        }
    }

    /// The rotating modes have no fading effect. (CoolerControl's mode may change any time, so
    /// everything is offered while it sets the mode.)
    fn can_fade(&self) -> bool {
        !(self.own && matches!(self.mode.as_str(), "rotating" | "sector"))
    }
    fn fades(&self, st: &State) -> bool {
        let load = self.mode(st).is_some_and(|m| !m.color_labels.is_empty());
        self.can_fade() && !load && self.on(st, "fading")
    }

    /// A mode in the mode list, with what its LEDs do.
    fn card<'a>(&self, st: &'a State, m: &'a Mode, t: f32) -> Element<'a, Msg> {
        let mut c = self.colors;
        for (mine, d) in c.iter_mut().zip(&m.defaults) {
            *mine = Rgb::parse(d).unwrap_or(*mine);
        }
        const N: usize = 24;
        let (leds, desc) = if m.kind == "temp" {
            let along = |i| color::blend(c[0], c[1], i as f32 / (N - 1) as f32, true);
            ((0..N).map(along).collect(), sensor_text(st, m))
        } else {
            (vec![preview(m, c, t); N], m.desc.clone())
        };
        let body = column![
            row![
                text(&m.label).font(BOLD).width(Fill),
                canvases::leds(leds, 8.0, 4.0)
            ]
            .spacing(12)
            .align_y(Center),
            // An empty line where there's nothing to say, so the tiles are alike.
            note(desc),
        ]
        .spacing(4);
        let chosen = m.name == self.mode;
        button(body)
            .width(Fill)
            .padding([8, 10])
            .style(move |t: &Theme, status| choice_style(t, status, chosen))
            .on_press(Msg::Mode(m.name.clone()))
            .into()
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::plugin;

    fn state(settings: Value) -> State {
        serde_json::from_value(json!({
            "settings": settings,
            "coolercontrol": {"fw2": {"mode": "sensor1", "colors": ["#00ff00", "#ff0000"]}},
            "outputs": (1..=4).map(|n| json!({"key": format!("fw{n}"), "modes": [
                {"name": "off", "label": "Off"},
                {"name": "static", "label": "Single Color", "min": 1},
                {"name": "sector", "label": "Within Sector", "min": 2},
                {"name": "sysload", "label": "System Load", "min": 0,
                 "defaults": ["#FFFFFF", "#FF6600"], "color_labels": ["Idle", "Busy"]},
                {"name": "sensor1", "label": "Sensor 1", "min": 2, "kind": "temp", "source": "x"},
            ]})).collect::<Vec<_>>(),
        }))
        .unwrap()
    }

    /// The outputs and the settings, changed together as the window does.
    struct Bench(State, Outputs);
    impl Bench {
        fn new(settings: Value) -> Self {
            let st = state(settings);
            let o = Outputs::new(&st);
            Bench(st, o)
        }
        fn send(&mut self, n: usize, m: Msg) -> usize {
            let edits = self.1.update(&self.0, n, m);
            plugin::apply(&mut self.0.settings, &edits);
            edits.len()
        }
        fn at(&self, path: &[&str]) -> Value {
            self.0.setting(path).cloned().unwrap_or(Value::Null)
        }
        fn typed(&mut self, f: Field, s: &str) {
            self.send(0, Msg::Typed(f, s.into()));
        }
    }

    #[test]
    fn opening_changes_nothing_and_keeps_what_it_does_not_know() {
        let set = json!({"lighting": {"fw1": {"mode": "static", "colors": ["#112233"]}},
            "farbwerk_options": {"1": {"strip": "brg", "fading": false, "later": 5}}});
        let mut b = Bench::new(set.clone());
        for m in [
            Msg::Done,
            Msg::Select(0),
            Msg::PickMode,
            Msg::CopyFrom(Name(2)),
        ] {
            assert_eq!(b.send(0, m), 0);
        }
        assert_eq!(Value::Object(b.0.settings.clone()), set);
        b.send(0, Msg::Fading(true));
        assert_eq!(
            b.at(&["farbwerk_options", "1"]),
            json!({"strip": "brg", "fading": true, "later": 5})
        );
        assert_eq!(b.at(&["lighting"]), set["lighting"]);
    }

    #[test]
    fn set_here_and_back() {
        let mut b = Bench::new(json!({}));
        // Output 2 follows CoolerControl, and is taken over with what it shows.
        b.send(1, Msg::Own(true));
        assert_eq!(
            b.at(&["lighting", "fw2"]),
            json!({"mode": "sensor1", "colors": ["#00ff00", "#ff0000"]})
        );
        b.send(1, Msg::Mode("off".into()));
        assert_eq!(
            b.at(&["lighting", "fw2"]),
            json!({"mode": "off", "colors": []})
        );
        b.send(1, Msg::Own(false));
        assert_eq!(b.at(&["lighting", "fw2"]), Value::Null);
        assert_eq!(b.1.all[1].mode, "sensor1");
    }

    #[test]
    fn load_modes_start_with_their_colors() {
        let mut b = Bench::new(json!({}));
        b.send(0, Msg::Mode("sysload".into()));
        assert_eq!(
            b.at(&["lighting", "fw1"]),
            json!({"mode": "sysload", "colors": ["#ffffff", "#ff6600"]})
        );
        b.typed(Field::Threshold, "35");
        b.send(0, Msg::Step(Field::Threshold, 5.0));
        b.send(0, Msg::Step(Field::Smoothing, -20.0));
        assert_eq!(
            b.at(&["load", "sysload"]),
            json!({"threshold": 40, "smoothing": 0})
        );
    }

    #[test]
    fn a_range_is_saved_only_while_it_is_one() {
        let mut b = Bench::new(json!({"farbwerk": {"1": [30, 80]}}));
        b.typed(Field::Temp(0), "9"); // on the way to 90
        assert_eq!(b.at(&["farbwerk", "1"]), json!([9.0, 80.0]));
        b.typed(Field::Temp(0), "90");
        assert_eq!(b.at(&["farbwerk", "1"]), json!([9.0, 80.0]));
        b.typed(Field::Temp(1), "95,5");
        assert_eq!(b.at(&["farbwerk", "1"]), json!([90.0, 95.5]));
        b.typed(Field::Temp(1), "4000");
        assert_eq!(b.at(&["farbwerk", "1"]), json!([90.0, 300.0]));
    }

    #[test]
    fn colors() {
        let mut b =
            Bench::new(json!({"lighting": {"fw1": {"mode": "static", "colors": ["#ff0000"]}}}));
        let color = |b: &Bench| b.at(&["lighting", "fw1", "colors"]).as_array().unwrap()[0].clone();
        b.typed(Field::Hex, "#00ff0");
        assert_eq!(color(&b), json!("#ff0000"));
        b.typed(Field::Hex, "0000FF");
        assert_eq!(color(&b), json!("#0000ff"));
        // Down to black and up again: still blue.
        b.typed(Field::Brightness, "0");
        assert_eq!(color(&b), json!("#000000"));
        b.typed(Field::Brightness, "100");
        assert_eq!(color(&b), json!("#0000ff"));
        b.typed(Field::Channel(0), "50");
        assert_eq!(color(&b), json!("#8000ff"));
        // Every channel value comes back from the percentage it's shown as.
        for v in 0..=255u8 {
            b.1.all[0].set_color(Rgb([v, 1, 2]));
            let shown = one_decimal(b.1.all[0].value(&b.0, Field::Channel(0)).unwrap());
            b.typed(Field::Channel(0), &shown);
            assert_eq!(b.1.all[0].colors[0].0[0], v);
        }
    }

    #[test]
    fn copying() {
        let mut b = Bench::new(json!({
            "lighting": {"fw1": {"mode": "sector", "colors": ["#010203", "#040506"]}},
            "farbwerk": {"1": [20, 50], "3": [0, 0]},
            "farbwerk_options": {"1": {"strip": "brg", "filter": 7}, "2": {"strip": "grb", "filter": 1, "refresh": 3}}
        }));
        b.send(1, Msg::Copy); // from output 1, the default
        assert_eq!(b.at(&["lighting", "fw2"]), b.at(&["lighting", "fw1"]));
        assert_eq!(b.at(&["farbwerk", "2"]), json!([20.0, 50.0]));
        assert_eq!(
            b.at(&["farbwerk_options", "2"]),
            json!({"strip": "brg", "filter": 7, "refresh": 3})
        );
        // Output 3's options aren't known yet, so they aren't made up; its range isn't one.
        b.send(2, Msg::Copy);
        assert_eq!(b.at(&["farbwerk_options", "3"]), Value::Null);
        b.send(0, Msg::CopyFrom(Name(3)));
        b.send(0, Msg::Copy);
        assert_eq!(b.at(&["farbwerk", "1"]), json!([20, 50]));
        assert_eq!(b.at(&["lighting", "fw1"]), Value::Null);
    }

    #[test]
    fn curve_points() {
        let mut b = Bench::new(
            json!({"farbwerk_options": {"1": {"fade_curve": [600, 2000, 4095, 4095, 2000, 601]}}}),
        );
        b.typed(Field::Curve(0), "50");
        b.send(0, Msg::Curve(5, 9999));
        assert_eq!(
            b.at(&["farbwerk_options", "1", "fade_curve"]),
            json!([2048, 2000, 4095, 4095, 2000, 4095])
        );
    }
}
