//! The Farbwerk's four RGB outputs: mode and colors (or CoolerControl's), the temperature range of
//! the modes that follow one, and the output's own options.
use crate::canvases::{self, CURVE_MAX, WheelMsg, percent, temp_color};
use crate::color::{self, DARK, Hsv, Rgb};
use crate::parts::{
    self, BOLD, Colors, Draft, Field, Header, LEDS, Msg, Name, Strip, boxed, field, note, number,
    one_decimal, put, setting, steps, tuning,
};
use crate::plugin::{Edits, Lighting, Mode, State};
use iced::widget::{Column, Row, column, container, pick_list, row, space, text, toggler};
use iced::{Element, Fill};
use serde_json::{Value, json};

const MAX_TEMP: f64 = 300.0;
const NAMES: [&str; 4] = [
    "RGB Output 1",
    "RGB Output 2",
    "RGB Output 3",
    "RGB Output 4",
];

fn name(n: usize) -> Name {
    Name(n, NAMES[n])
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
            copy: name(if n == 0 { 1 } else { 0 }),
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
                o.update(st, Msg::Color(c), edits);
            }
            return;
        }
        if let Some(v) = number(text) {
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
            Msg::Wheel(WheelMsg::Select(i)) => return self.select(st, i),
            Msg::Wheel(_) | Msg::Bright(_) | Msg::Color(_) => {
                if let Msg::Wheel(WheelMsg::Hue(i, _)) = msg
                    && i != self.selected
                {
                    self.select(st, i);
                }
                if let Some((hsv, c)) = parts::recolor(self.hsv, &msg) {
                    self.hsv = hsv;
                    self.colors[self.selected] = c;
                }
            }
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
            _ => return,
        }
        self.save_lighting(st, edits);
    }

    /// value is what a number box shows (None: not known).
    fn value(&self, st: &State, field: Field) -> Option<f64> {
        Some(match field {
            Field::Temp(i) => self.temps[i],
            Field::Filter => self.int(st, "filter")? as f64,
            Field::Curve(i) => self.curve(st)?[i] as f64 * 100.0 / CURVE_MAX as f64,
            Field::Threshold => tuning(st, &self.mode, "threshold"),
            Field::Smoothing => tuning(st, &self.mode, "smoothing"),
            _ => return None,
        })
    }

    fn set_value(&mut self, st: &State, field: Field, v: f64, edits: &mut Edits) {
        if let Some(msg) = parts::retyped(self.colors[self.selected], field, v) {
            return self.update(st, msg, edits);
        }
        if parts::save_tuning(&self.mode, field, v, edits) {
            return;
        }
        let whole = |lo: f64, hi: f64| json!(v.clamp(lo, hi).round() as i64);
        match field {
            Field::Temp(i) => {
                self.temps[i] = (v.clamp(0.0, MAX_TEMP) * 10.0).round() / 10.0;
                self.save_range(edits);
            }
            Field::Filter => self.save_option("filter", whole(0.0, 255.0), edits),
            Field::Curve(i) => {
                let v = (v.clamp(0.0, 100.0) / 100.0 * CURVE_MAX as f64).round() as i64;
                self.update(st, Msg::Curve(i, v), edits);
            }
            _ => {}
        }
    }
}

// --- The tab

impl Outputs {
    fn draft(&self) -> Draft<'_> {
        self.draft.as_ref().map(|(f, s)| (*f, s.as_str()))
    }

    fn number<'a>(
        &self,
        st: &State,
        o: &Output,
        f: Field,
        unit: &'a str,
        step: Option<f64>,
        enabled: bool,
    ) -> Element<'a, Msg> {
        let value = o.value(st, f).map_or(String::new(), one_decimal);
        field(self.draft(), f, value, unit, step, enabled)
    }

    /// view is output n's tab; t: seconds, for the LED row.
    pub fn view<'a>(&'a self, st: &'a State, n: usize, t: f32) -> Element<'a, Msg> {
        let o = &self.all[n];
        let mut page = column![
            boxed(parts::header(self.header(st, o, t))),
            boxed(row![self.color_section(st, o), self.options(st, o)].spacing(28)),
        ]
        .spacing(12);
        if o.fades(st)
            && let Some(points) = o.curve(st)
        {
            let boxes = (0..6).map(|i| {
                let v = percent(points[i]);
                container(field(self.draft(), Field::Curve(i), v, "%", None, true))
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

    fn header<'a>(&self, st: &'a State, o: &'a Output, t: f32) -> Header<'a> {
        Header {
            label: o.mode(st).map_or(&o.mode, |m| &m.label),
            leds: vec![o.leds(st, t); LEDS],
            own: o.own,
            copy: Some(o.copy),
            others: (0..4).filter(|i| *i != o.n).map(name).collect(),
            coolercontrol: parts::coolercontrol(st, &o.key()),
        }
    }

    fn color_section<'a>(&self, st: &State, o: &Output) -> Element<'a, Msg> {
        let n = o.count(st);
        let names = if n > 1 {
            (0..n).map(|i| o.color_name(st, i)).collect()
        } else {
            vec![]
        };
        let colors = Colors {
            shown: o.colors[..n].to_vec(),
            selected: o.selected,
            names,
            editing: None,
            color: o.colors[o.selected],
            hsv: o.hsv,
            hue_up: true,
            on: o.own && n > 0,
        };
        parts::color_section(self.draft(), colors)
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
                    .style(parts::error)
            });
        }
        let load = mode.filter(|m| !m.color_labels.is_empty());
        if let Some(m) = load {
            c = c.push(parts::load_tuning(self.draft(), st, &m.name));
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
        st.output(&o.key())
            .map_or(0.0, |out| parts::how_far(&out.modes, &o.mode))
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
        parts::mode_tile(m, leds, desc, m.name == self.mode, true)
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
            Msg::CopyFrom(name(2)),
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
            b.send(0, Msg::Color(Rgb([v, 1, 2])));
            let shown = one_decimal(f64::from(v) / 2.55);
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
        b.send(0, Msg::CopyFrom(name(3)));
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
