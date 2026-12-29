//! The outputs with aquasuite's effects and their settings: the D5 Next's pump ring and RGBpx LED,
//! and the LEAKSHIELD. The plugin describes each effect (plugin::Effect), and the tab is built
//! from that.
use crate::canvases::{self, Ranges, WheelMsg};
use crate::color::{DARK, Hsv, Rgb, mix};
use crate::parts::{
    self, BOLD, Colors, Draft, Field, Header, LEDS, Msg, Name, boxed, color_button, field, note,
    number, put, setting,
};
use crate::plugin::{DataSource, Edits, Effect, Lighting, Mode, State};
use crate::preview;
use iced::widget::{Column, Row, button, column, row, slider, space, text, toggler, tooltip};
use iced::{Center, Element, Fill, Theme};
use serde_json::{Map, Value, json};
use std::collections::BTreeMap;

const KEYS: [&str; 3] = ["d5pump", "d5rgbpx", "leakshield"];
/// The output number of the LEAKSHIELD; the ones before it are the D5 Next's.
pub const LEAKSHIELD: usize = 2;

/// sibling is the device's other output, to copy from.
fn sibling(n: usize) -> Option<Name> {
    match n {
        0 => Some(Name(1, "RGBpx LED")),
        1 => Some(Name(0, "Pump ring")),
        _ => None,
    }
}
const RED: Rgb = Rgb([255, 0, 0]);
/// Rotation above this gets a warning: aquasuite's is already quick at 15.
const FAST_ROTATION: i64 = 20;

/// A color that can be edited.
#[derive(Debug, Clone, PartialEq)]
enum Target {
    /// One of the mode's own colors.
    Mode(usize),
    /// One in the effect's list, or one it has by name.
    List(usize),
    Named(String),
}

/// "Control ... by data source": from 0 % to 100 %, in the source's unit.
#[derive(Debug, Clone, Copy)]
struct By {
    on: bool,
    from: i64,
    to: i64,
}

/// The effect settings as set here; what isn't there is aquasuite's default.
#[derive(Debug, Clone)]
struct Settings {
    /// Anything was set; otherwise the settings aquasuite left on the device are kept.
    touched: bool,
    values: BTreeMap<String, i64>,
    colors: BTreeMap<String, Rgb>,
    switches: BTreeMap<String, bool>,
    list: Option<Vec<Rgb>>,
    limits: Option<Vec<i64>>,
    bar: Option<[i64; 2]>,
    reverse: bool,
    rising: i64,
    falling: i64,
    source: String,
    by: [By; 2],
}

#[derive(Clone)]
struct Output {
    key: &'static str,
    own: bool,
    mode: String,
    colors: [Rgb; 4],
    /// How many colors it was given, for modes that take a varying number.
    given: usize,
    target: Target,
    hsv: Hsv,
    set: Settings,
}

pub struct Outputs {
    all: [Output; 3],
    /// The box being typed in: whose, which, and what's typed.
    draft: Option<(usize, Field, String)>,
    attenuation: bool,
}

fn as_map<'a>(v: &'a Value, key: &str) -> impl Iterator<Item = (&'a String, &'a Value)> {
    v.get(key).and_then(Value::as_object).into_iter().flatten()
}
fn as_list<'a>(v: &'a Value, key: &str) -> &'a [Value] {
    v.get(key).and_then(Value::as_array).map_or(&[], |a| a)
}
fn as_pair(v: &Value, key: &str) -> Option<[i64; 2]> {
    match as_list(v, key) {
        [a, b] => Some([a.as_i64()?, b.as_i64()?]),
        _ => None,
    }
}
fn as_color(v: &Value) -> Option<Rgb> {
    Rgb::parse(v.as_str()?)
}

impl Settings {
    /// read takes over an effect's settings (aqua.EffectParams).
    fn read(e: &Value, sources: &[DataSource]) -> Self {
        let source = e.get("source").and_then(Value::as_str).unwrap_or("water");
        let default = find_source(sources, source).map_or([20, 70], |s| [s.from, s.to]);
        let by = |key| match as_pair(e, key) {
            Some([from, to]) => By { on: true, from, to },
            None => By {
                on: false,
                from: default[0],
                to: default[1],
            },
        };
        let int = |key, default| e.get(key).and_then(Value::as_i64).unwrap_or(default);
        let list: Vec<Rgb> = as_list(e, "color_list")
            .iter()
            .filter_map(as_color)
            .collect();
        let limits: Vec<i64> = as_list(e, "limits")
            .iter()
            .filter_map(Value::as_i64)
            .collect();
        Settings {
            touched: e.as_object().is_some_and(|e| !e.is_empty()),
            values: as_map(e, "values")
                .filter_map(|(k, v)| Some((k.clone(), v.as_i64()?)))
                .collect(),
            colors: as_map(e, "colors")
                .filter_map(|(k, v)| Some((k.clone(), as_color(v)?)))
                .collect(),
            switches: as_map(e, "switches")
                .filter_map(|(k, v)| Some((k.clone(), v.as_bool()?)))
                .collect(),
            list: (!list.is_empty()).then_some(list),
            limits: (!limits.is_empty()).then_some(limits),
            bar: as_pair(e, "limit_range"),
            reverse: e.get("reverse").and_then(Value::as_bool) == Some(true),
            rising: int("rising", 10),
            falling: int("falling", 15),
            source: source.to_string(),
            by: [by("control1_by"), by("control2_by")],
        }
    }

    fn on(&self, e: &Effect, key: &str) -> bool {
        let default = || e.switches.iter().any(|s| s.key == key && s.default);
        self.switches.get(key).copied().unwrap_or_else(default)
    }

    fn value(&self, s: &crate::plugin::EffectSetting) -> i64 {
        // Two effects can have a setting of the same name with different ends.
        let v = self.values.get(&s.key).copied().unwrap_or(s.default);
        v.clamp(s.min, s.max)
    }

    fn list(&self, e: &Effect) -> Vec<Rgb> {
        let Some(c) = &e.color_list else {
            return vec![];
        };
        let default = || c.default.iter().filter_map(|c| Rgb::parse(c)).collect();
        let mut l: Vec<Rgb> = self.list.clone().unwrap_or_else(default);
        l.truncate(c.max);
        // A list saved before 1.1 may be shorter.
        l.resize(l.len().max(c.min.max(1)), RED);
        l
    }

    fn bar(&self, e: &Effect) -> [i64; 2] {
        let default = e.limits.as_ref().map_or([0, 100], |l| l.default_range);
        self.bar.unwrap_or(default)
    }

    /// limits are n limits on the bar, going up; new ones above the last.
    fn limits(&self, e: &Effect, n: usize) -> Vec<i64> {
        let [lo, hi] = self.bar(e);
        let default = || e.limits.as_ref().map_or(vec![], |l| l.default.clone());
        let mut l = self.limits.clone().unwrap_or_else(default);
        l.truncate(n);
        while l.len() < n {
            let last = l.last().copied().unwrap_or(lo + 15);
            l.push(hi.min(last + 10));
        }
        for v in &mut l {
            *v = (*v).max(lo).min(hi);
        }
        l.sort_unstable();
        l
    }
    fn all_limits(&self, e: &Effect) -> Vec<i64> {
        self.limits(e, self.list(e).len().saturating_sub(1))
    }

    fn named(&self, e: &Effect, key: &str) -> Rgb {
        let default = || {
            let c = e.colors.iter().find(|c| c.key == key)?;
            Rgb::parse(&c.default)
        };
        let set = self.colors.get(key).copied();
        set.or_else(default).unwrap_or(DARK)
    }

    /// range_color is the color at v on the bar.
    fn range_color(&self, e: &Effect, v: f64, fade: bool) -> Rgb {
        let list = self.list(e);
        let mut starts = vec![self.bar(e)[0]];
        starts.extend(self.all_limits(e));
        let k = starts[1..].iter().filter(|s| v >= **s as f64).count();
        let c = list[k.min(list.len() - 1)];
        match (starts.get(k + 1), list.get(k + 1)) {
            (Some(end), Some(next)) if fade && *end > starts[k] => {
                let part = (v - starts[k] as f64) / (end - starts[k]) as f64;
                mix(c, *next, part as f32)
            }
            _ => c,
        }
    }
}

fn find_source<'a>(all: &'a [DataSource], name: &str) -> Option<&'a DataSource> {
    all.iter().find(|s| s.name == name).or(all.first())
}

/// source_name is a data source as aquasuite calls it.
fn source_name(s: &DataSource) -> &str {
    match s.name.as_str() {
        "water" => "Water Temp.",
        "fanduty" => "Fan header power",
        "fanspeed" => "Fan header speed",
        "pumpduty" => "Pump power",
        "pumpspeed" => "Pump speed",
        _ => &s.label,
    }
}

fn reading(st: &State, s: &DataSource) -> Option<f64> {
    st.readings.get(&s.name)?.value
}

fn source_reading(st: &State, s: &DataSource) -> String {
    match reading(st, s) {
        None => "- - -".to_string(),
        Some(v) if s.unit == "rpm" => format!("{v:.0} {}", s.unit),
        Some(v) => format!("{v:.1} {}", s.unit),
    }
}

/// gradient: the effect's colors lie at points on the bar, the first at its start.
fn gradient(m: &Mode) -> bool {
    m.name == "colorgradient"
}

impl Output {
    fn new(st: &State, key: &'static str) -> Self {
        let set = st.setting(&["lighting", key]).cloned();
        let l: Option<Lighting> = set.and_then(|v| serde_json::from_value(v).ok());
        let effect = l.as_ref().map_or(&Value::Null, |l| &l.effect);
        let mut o = Output {
            key,
            own: l.is_some(),
            mode: "static".into(),
            colors: [[0, 0, 255], [255, 0, 0], [0, 255, 0], [255, 255, 255]].map(Rgb),
            given: 0,
            target: Target::Mode(0),
            hsv: Rgb([0, 0, 255]).hsv(),
            set: Settings::read(effect, sources(st, key)),
        };
        match &l {
            Some(l) => o.show(st, l),
            None => o.show_coolercontrol(st),
        }
        o
    }

    fn show(&mut self, st: &State, l: &Lighting) {
        if let Some(m) = find_mode(st, self.key, &l.mode) {
            self.mode.clone_from(&m.name);
        }
        for (mine, c) in self.colors.iter_mut().zip(&l.colors) {
            *mine = Rgb::parse(c).unwrap_or(*mine);
        }
        self.given = l.colors.len();
        // A load mode without its two colors (CoolerControl's, or set in 1.0) has its defaults.
        if let Some(m) = self.mode(st)
            && self.given != m.color_labels.len()
        {
            self.take_defaults(m);
        }
        self.keep_target(st);
    }
    fn show_coolercontrol(&mut self, st: &State) {
        if let Some(l) = st.coolercontrol.get(self.key) {
            self.show(st, l);
        }
    }
    fn take_defaults(&mut self, m: &Mode) {
        for (mine, c) in self.colors.iter_mut().zip(&m.defaults) {
            *mine = Rgb::parse(c).unwrap_or(*mine);
        }
    }

    fn mode<'a>(&self, st: &'a State) -> Option<&'a Mode> {
        find_mode(st, self.key, &self.mode)
    }
    fn effect<'a>(&self, st: &'a State) -> Option<&'a Effect> {
        self.mode(st)?.effect.as_ref()
    }
    fn source<'a>(&self, st: &'a State) -> Option<&'a DataSource> {
        find_source(sources(st, self.key), &self.set.source)
    }

    /// count is how many of its own colors the mode has.
    fn count(&self, st: &State) -> usize {
        match self.mode(st) {
            None => 0,
            Some(m) if !m.color_labels.is_empty() => m.color_labels.len().min(4),
            Some(m) if m.max == 0 => 0,
            Some(m) => {
                let least = m.min.clamp(1, 4);
                self.given.clamp(least, m.max.min(4).max(least))
            }
        }
    }

    /// targets are the colors to edit, in the order they're numbered in messages.
    fn targets(&self, st: &State) -> Vec<Target> {
        if let Some(e) = self.effect(st)
            && (e.color_list.is_some() || !e.colors.is_empty())
        {
            let list = (0..self.set.list(e).len()).map(Target::List);
            let named = e.colors.iter().map(|c| Target::Named(c.key.clone()));
            return list.chain(named).collect();
        }
        (0..self.count(st)).map(Target::Mode).collect()
    }
    fn color(&self, st: &State, t: &Target) -> Rgb {
        match (t, self.effect(st)) {
            (Target::Mode(i), _) => self.colors[*i],
            (Target::List(i), Some(e)) => self.set.list(e).get(*i).copied().unwrap_or(RED),
            (Target::Named(key), Some(e)) => self.set.named(e, key),
            _ => DARK,
        }
    }
    fn name(&self, st: &State, t: &Target) -> String {
        let Some(m) = self.mode(st) else {
            return String::new();
        };
        let e = m.effect.as_ref();
        match t {
            Target::List(i) => {
                let ranges = e.is_some_and(|e| e.limits.is_some()) && !gradient(m);
                format!("{} {}", if ranges { "Range" } else { "Color" }, i + 1)
            }
            Target::Named(key) => e
                .and_then(|e| e.colors.iter().find(|c| c.key == *key))
                .map_or(String::new(), |c| c.label.clone()),
            Target::Mode(i) => match m.color_labels.get(*i) {
                Some(role) => role.clone(),
                None if self.count(st) > 1 => format!("Color {}", i + 1),
                None => "Color".to_string(),
            },
        }
    }

    fn select(&mut self, st: &State, t: Target) {
        self.hsv = self.color(st, &t).hsv();
        self.target = t;
    }
    /// keep_target keeps the color being edited, or takes the first if that one is gone.
    fn keep_target(&mut self, st: &State) {
        let all = self.targets(st);
        let t = if all.contains(&self.target) {
            self.target.clone()
        } else {
            all.into_iter().next().unwrap_or(Target::Mode(0))
        };
        self.select(st, t);
    }

    /// recolor changes the color being edited.
    fn recolor(&mut self, st: &State, c: Rgb) {
        match (self.target.clone(), self.effect(st)) {
            (Target::Mode(i), _) => self.colors[i] = c,
            (Target::List(i), Some(e)) => {
                let mut l = self.set.list(e);
                if let Some(x) = l.get_mut(i) {
                    *x = c;
                }
                self.set.list = Some(l);
                self.set.touched = true;
            }
            (Target::Named(key), _) => {
                self.set.colors.insert(key, c);
                self.set.touched = true;
            }
            _ => {}
        }
    }

    /// problem is why the output can't be saved as it is.
    fn problem(&self, st: &State) -> Option<&'static str> {
        let e = self.effect(st).filter(|e| e.datasource)?;
        let bad = |i: usize| {
            let b = self.set.by[i];
            b.on && !e.controls[i].is_empty() && b.to <= b.from
        };
        (self.own && (bad(0) || bad(1)))
            .then_some("The value at 100 % must be above the one at 0 %. It's saved once it is.")
    }

    fn save(&self, st: &State, edits: &mut Edits) {
        if self.problem(st).is_none() {
            put(edits, &["lighting", self.key], self.lighting(st));
        }
    }

    fn lighting(&self, st: &State) -> Value {
        if !self.own {
            return Value::Null;
        }
        let colors = self.colors[..self.count(st)].iter().map(|c| c.hex());
        let mut l = json!({"mode": self.mode, "colors": colors.collect::<Vec<_>>()});
        if self.set.touched
            && let Some(m) = self.mode(st)
            && (m.effect.is_some() || m.attenuation)
        {
            l["effect"] = self.params(st, m.effect.as_ref());
        }
        l
    }

    /// params are the effect's settings as the plugin takes them (aqua.EffectParams).
    fn params(&self, st: &State, e: Option<&Effect>) -> Value {
        let s = &self.set;
        let mut v = Map::new();
        v.insert("rising".into(), json!(s.rising));
        v.insert("falling".into(), json!(s.falling));
        let Some(e) = e else {
            return Value::Object(v);
        };
        let mut all = |name: &str, m: Map<String, Value>| {
            if !m.is_empty() {
                v.insert(name.into(), Value::Object(m));
            }
        };
        let values = e
            .settings
            .iter()
            .map(|x| (x.key.clone(), json!(s.value(x))));
        all("values", values.collect());
        let colors = e.colors.iter().map(|c| {
            let hex = s.named(e, &c.key).hex();
            (c.key.clone(), json!(hex))
        });
        all("colors", colors.collect());
        let switches = e
            .switches
            .iter()
            .map(|x| (x.key.clone(), json!(s.on(e, &x.key))));
        all("switches", switches.collect());
        if e.color_list.is_some() {
            let list: Vec<String> = s.list(e).iter().map(|c| c.hex()).collect();
            v.insert("color_list".into(), json!(list));
            if e.limits.is_some() {
                v.insert("limits".into(), json!(s.all_limits(e)));
                v.insert("limit_range".into(), json!(s.bar(e)));
            }
        }
        if e.reverse && s.reverse {
            v.insert("reverse".into(), json!(true));
        }
        if e.datasource {
            for (i, key) in ["control1_by", "control2_by"].into_iter().enumerate() {
                let b = s.by[i];
                if b.on && !e.controls[i].is_empty() {
                    v.insert(key.into(), json!([b.from, b.to]));
                }
            }
            if let Some(src) = self.source(st)
                && src.name != "water"
            {
                v.insert("source".into(), json!(src.name));
            }
        }
        Value::Object(v)
    }
}

fn find_mode<'a>(st: &'a State, key: &str, name: &str) -> Option<&'a Mode> {
    st.output(key)?.modes.iter().find(|m| m.name == name)
}
fn sources<'a>(st: &'a State, key: &str) -> &'a [DataSource] {
    st.output(key).map_or(&[], |o| &o.sources)
}

// --- Changes

impl Outputs {
    pub fn new(st: &State) -> Self {
        Outputs {
            all: KEYS.map(|k| Output::new(st, k)),
            draft: None,
            attenuation: false,
        }
    }

    pub fn refresh(&mut self, st: &State) {
        for o in self.all.iter_mut().filter(|o| !o.own) {
            o.show_coolercontrol(st);
        }
    }

    pub fn typing(&self) -> Option<Field> {
        self.draft.as_ref().map(|d| d.1)
    }

    pub fn update(&mut self, st: &State, n: usize, msg: Msg) -> Edits {
        let mut edits = Edits::new();
        if let Msg::Typed(f, text) = msg {
            if self.draft.as_ref().is_some_and(|d| (d.0, d.1) != (n, f)) {
                self.done(st, &mut edits);
            }
            if !waits(f) {
                self.all[n].typed(st, f, &text, &mut edits);
            }
            self.draft = Some((n, f, text));
            return edits;
        }
        self.done(st, &mut edits);
        match msg {
            Msg::Attenuation => self.attenuation = !self.attenuation,
            Msg::Copy => {
                let Some(from) = sibling(n) else {
                    return edits;
                };
                let from = self.all[from.0].clone();
                self.all[n] = Output {
                    key: self.all[n].key,
                    ..from
                };
                self.all[n].save(st, &mut edits);
            }
            msg => self.all[n].update(st, msg, &mut edits),
        }
        edits
    }

    /// done ends the typing in a box.
    fn done(&mut self, st: &State, edits: &mut Edits) {
        if let Some((n, f, text)) = self.draft.take()
            && waits(f)
        {
            self.all[n].typed(st, f, &text, edits);
        }
    }
}

/// waits: the value counts only when the box is left. Halfway typed, a bar's end would push the
/// limits together, and a limit would change places with the next.
fn waits(f: Field) -> bool {
    matches!(f, Field::BarLow | Field::BarHigh | Field::Limit(_))
}

impl Output {
    fn typed(&mut self, st: &State, f: Field, text: &str, edits: &mut Edits) {
        if f == Field::Hex {
            if let Some(c) = Rgb::parse(text) {
                self.update(st, Msg::Color(c), edits);
            }
        } else if let Some(v) = number(text) {
            self.set_value(st, f, v, edits);
        }
    }

    fn value(&self, st: &State, f: Field) -> Option<f64> {
        let e = || self.effect(st);
        Some(match f {
            Field::From(i) => self.set.by[i].from as f64,
            Field::To(i) => self.set.by[i].to as f64,
            Field::BarLow => self.set.bar(e()?)[0] as f64,
            Field::BarHigh => self.set.bar(e()?)[1] as f64,
            Field::Limit(i) => *self.set.all_limits(e()?).get(i)? as f64,
            Field::Threshold => parts::tuning(st, &self.mode, "threshold"),
            Field::Smoothing => parts::tuning(st, &self.mode, "smoothing"),
            _ => return None,
        })
    }

    fn set_value(&mut self, st: &State, f: Field, v: f64, edits: &mut Edits) {
        if let Some(msg) = parts::retyped(self.color(st, &self.target), f, v) {
            return self.update(st, msg, edits);
        }
        if parts::save_tuning(&self.mode, f, v, edits) {
            return;
        }
        let (Some(e), Some(src)) = (self.effect(st), self.source(st)) else {
            return;
        };
        let v = (v.round() as i64).max(src.min).min(src.max.min(32767));
        let [lo, hi] = self.set.bar(e);
        match f {
            Field::From(i) => self.set.by[i].from = v,
            Field::To(i) => self.set.by[i].to = v,
            Field::BarLow | Field::BarHigh => {
                let limits = self.set.all_limits(e);
                self.set.bar = Some(if f == Field::BarLow {
                    [v.min(hi - 1), hi]
                } else {
                    [lo, v.max(lo + 1)]
                });
                self.set.limits = Some(limits);
                self.set.limits = Some(self.set.all_limits(e)); // onto the new bar
            }
            Field::Limit(i) => {
                let mut l = self.set.all_limits(e);
                if let Some(x) = l.get_mut(i) {
                    *x = v.max(lo).min(hi);
                }
                l.sort_unstable();
                self.set.limits = Some(l);
            }
            _ => return,
        }
        self.set.touched = true;
        self.save(st, edits);
    }

    fn update(&mut self, st: &State, msg: Msg, edits: &mut Edits) {
        // First what isn't an effect's setting.
        match &msg {
            Msg::Step(f, by) => {
                if let Some(v) = self.value(st, *f) {
                    self.set_value(st, *f, v + by, edits);
                }
                return;
            }
            Msg::Limit(i, v) => return self.set_value(st, Field::Limit(*i), *v, edits),
            Msg::Own(on) => {
                self.own = *on;
                if !on {
                    self.show_coolercontrol(st); // the output goes back to that
                }
                return self.save(st, edits);
            }
            Msg::Mode(name) => {
                let Some(m) = find_mode(st, self.key, name) else {
                    return;
                };
                if self.own && self.mode == *name {
                    return;
                }
                self.own = true; // choosing a mode here sets it here
                self.mode.clone_from(name);
                self.take_defaults(m);
                self.keep_target(st);
                return self.save(st, edits);
            }
            Msg::Select(i) | Msg::Wheel(WheelMsg::Select(i)) => {
                if let Some(t) = self.targets(st).into_iter().nth(*i) {
                    self.select(st, t);
                }
                return;
            }
            Msg::Wheel(_) | Msg::Bright(_) | Msg::Color(_) => {
                if let Msg::Wheel(WheelMsg::Hue(i, _)) = msg
                    && let Some(t) = self.targets(st).into_iter().nth(i)
                    && t != self.target
                {
                    self.select(st, t);
                }
                if let Some((hsv, c)) = parts::recolor(self.hsv, &msg) {
                    self.hsv = hsv;
                    self.recolor(st, c);
                }
                return self.save(st, edits);
            }
            _ => {}
        }
        match (msg, self.effect(st)) {
            (Msg::Rising(v), _) => self.set.rising = v.into(),
            (Msg::Falling(v), _) => self.set.falling = v.into(),
            (Msg::Value(key, v), Some(_)) => {
                self.set.values.insert(key, v.into());
            }
            (Msg::Switch(key, on), Some(_)) => {
                self.set.switches.insert(key, on);
            }
            (Msg::Reverse(on), Some(_)) => self.set.reverse = on,
            (Msg::By(i, on), Some(_)) => self.set.by[i].on = on,
            (Msg::Source(name), Some(_)) => {
                let Some(s) = find_source(sources(st, self.key), &name) else {
                    return;
                };
                if self.source(st).is_some_and(|was| was.name == s.name) {
                    return;
                }
                self.set.source.clone_from(&s.name);
                for b in &mut self.set.by {
                    (b.from, b.to) = (s.from, s.to); // as aquasuite does
                }
            }
            (Msg::AddColor, Some(e)) => {
                let mut l = self.set.list(e);
                if e.color_list.as_ref().is_none_or(|c| l.len() >= c.max) {
                    return;
                }
                if e.limits.is_some() {
                    self.set.limits = Some(self.set.limits(e, l.len()));
                    l.push(*l.last().unwrap_or(&RED));
                } else {
                    l.push(RED); // as aquasuite does
                }
                self.set.list = Some(l.clone());
                self.select(st, Target::List(l.len() - 1));
            }
            (Msg::RemoveColor, Some(e)) => {
                let mut l = self.set.list(e);
                if e.color_list
                    .as_ref()
                    .is_none_or(|c| l.len() <= c.min.max(1))
                {
                    return;
                }
                let last = l.len() - 1;
                let i = match self.target {
                    Target::List(i) if e.limits.is_none() => i.min(last),
                    _ => last,
                };
                l.remove(i);
                if e.limits.is_some() {
                    self.set.limits = Some(self.set.limits(e, l.len() - 1));
                    self.set.list = Some(l);
                    self.keep_target(st);
                } else {
                    self.set.list = Some(l);
                    self.select(st, Target::List(i.saturating_sub(1)));
                }
            }
            _ => return,
        }
        self.set.touched = true;
        self.save(st, edits);
    }
}

// --- The LED row

impl Output {
    fn fades(&self, m: &Mode, e: &Effect) -> bool {
        let key = if m.name == "bargraph" {
            "fade_ranges"
        } else {
            "fade"
        };
        gradient(m) || self.set.on(e, key)
    }

    /// bar_leds is Color switch, Bar graph and Color gradient, as aquasuite shows them.
    fn bar_leds(&self, st: &State, m: &Mode, e: &Effect, n: usize) -> Option<Vec<Rgb>> {
        e.limits.as_ref()?;
        let s = &self.set;
        let [lo, hi] = s.bar(e);
        let (lo, span) = (lo as f64, (hi - lo).max(1) as f64);
        let place = |i: usize| lo + (i as f64 + 0.5) / n as f64 * span;
        let mut out: Vec<Rgb> = if gradient(m) {
            (0..n).map(|i| s.range_color(e, place(i), true)).collect()
        } else {
            let v = reading(st, self.source(st)?)?;
            if m.name == "colorswitch" {
                vec![s.range_color(e, v, self.fades(m, e)); n]
            } else {
                let part = ((v - lo) / span).clamp(0.0, 1.0);
                let lit = if s.on(e, "show_bar") {
                    (part * n as f64).round() as usize
                } else {
                    0
                };
                let ranges = s.on(e, "show_ranges");
                let led = |i| {
                    if i < lit {
                        s.range_color(e, if ranges { place(i) } else { v }, self.fades(m, e))
                    } else {
                        s.named(e, "background")
                    }
                };
                let mut out: Vec<Rgb> = (0..n).map(led).collect();
                if s.on(e, "show_peak") && lit > 0 {
                    out[lit - 1] = s.named(e, "peak");
                }
                out
            }
        };
        if s.reverse {
            out.reverse();
        }
        Some(out)
    }

    fn leds(&self, st: &State, t: f32, lit: bool) -> Vec<Rgb> {
        let n = LEDS;
        let Some(m) = self.mode(st).filter(|_| lit) else {
            return vec![DARK; n];
        };
        if !m.color_labels.is_empty() {
            return vec![preview::load(self.colors[0], self.colors[1], t); n];
        }
        let Some(e) = &m.effect else {
            return preview::effect(&m.name, t, n, self.colors[0]);
        };
        let s = &self.set;
        if let Some(mut leds) = self.bar_leds(st, m, e, n) {
            // Three LEDs a second per step of Rotation, as aquasuite's looked.
            if let Some(r) = e.settings.iter().find(|x| x.key == "rotation") {
                let way = if s.on(e, "reverse_rotation") {
                    -3.0
                } else {
                    3.0
                };
                let shift = (t * s.value(r) as f32 * way).floor() as i64;
                leds.rotate_right(shift.rem_euclid(n as i64) as usize);
            }
            return leds;
        }
        let list = s.list(e);
        let own = |c: &&crate::plugin::EffectColor| {
            matches!(c.key.as_str(), "color" | "color1" | "strip")
        };
        let c = if let Some(c) = list.first() {
            *c
        } else if let Some(c) = e.colors.iter().find(own) {
            s.named(e, &c.key)
        } else if self.count(st) > 0 {
            self.colors[0]
        } else {
            preview::demo_color(&m.name)
        };
        let through = if list.is_empty() {
            None
        } else {
            preview::through(&m.name, t, n, &list, s.on(e, "fade"))
        };
        let mut leds = through.unwrap_or_else(|| preview::effect(&m.name, t, n, c));
        if e.reverse && s.reverse {
            leds.reverse();
        }
        leds
    }
}

impl Outputs {
    /// moves: the LED row of output n is animated.
    pub fn moves(&self, st: &State, n: usize) -> bool {
        STRIPS[device(n)].on(st)
            && self.all[n].mode(st).is_some_and(|m| {
                // The bars only with Rotation.
                let turns = |e: &Effect| {
                    let r = e.settings.iter().find(|s| s.key == "rotation");
                    r.is_some_and(|r| self.all[n].set.value(r) > 0)
                };
                match m.effect.as_ref().filter(|e| e.limits.is_some()) {
                    Some(e) => turns(e),
                    None => !matches!(m.name.as_str(), "static" | "off"),
                }
            })
    }
}

// --- The tab

impl Outputs {
    fn draft(&self, n: usize) -> Draft<'_> {
        let (of, f, text) = self.draft.as_ref()?;
        (*of == n).then_some((*f, text.as_str()))
    }

    pub fn view<'a>(&'a self, st: &'a State, n: usize, t: f32) -> Element<'a, Msg> {
        let o = &self.all[n];
        let header = Header {
            label: o.mode(st).map_or(&o.mode, |m| &m.label),
            leds: o.leds(st, t, STRIPS[device(n)].on(st)),
            own: o.own,
            copy: sibling(n),
            others: sibling(n).into_iter().collect(),
            coolercontrol: parts::coolercontrol(st, o.key),
        };
        column![
            boxed(parts::header(header)),
            boxed(
                row![
                    parts::color_section(self.draft(n), o.color_section(st)),
                    self.options(st, n)
                ]
                .spacing(28)
            ),
        ]
        .spacing(12)
        .into()
    }

    fn number<'a>(&self, st: &State, n: usize, f: Field, unit: &'a str) -> Element<'a, Msg> {
        let o = &self.all[n];
        let v = o.value(st, f).map_or(String::new(), |v| v.to_string());
        field(self.draft(n), f, v, unit, None, o.own)
    }

    fn options<'a>(&'a self, st: &'a State, n: usize) -> Element<'a, Msg> {
        let o = &self.all[n];
        let mut c = Column::new().spacing(10).width(Fill);
        let Some(m) = o.mode(st) else {
            return c.into();
        };
        if !m.color_labels.is_empty() {
            return c
                .push(parts::load_tuning(self.draft(n), st, &m.name))
                .into();
        }
        let Some(e) = &m.effect else {
            return c.into();
        };
        let s = &o.set;
        if e.datasource
            && let Some(src) = o.source(st)
        {
            c = c.push(setting(
                "Data source",
                source_tile(st, src, true, o.own.then_some(Msg::PickSource)),
            ));
        }
        if e.datasource || m.attenuation {
            c = c.push(self.attenuation(o));
        }
        if e.datasource {
            for (i, what) in e.controls.iter().enumerate().filter(|(_, w)| !w.is_empty()) {
                c = c.push(
                    toggler(s.by[i].on)
                        .label(format!("Control {what} by data source"))
                        .on_toggle_maybe(o.own.then_some(move |on| Msg::By(i, on))),
                );
                if s.by[i].on
                    && let Some(src) = o.source(st)
                {
                    c = c.push(self.by(st, n, i, src));
                }
            }
            if let Some(problem) = o.problem(st) {
                c = c.push(text(problem).style(text::danger));
            }
        }
        // Colors: the background first, as in aquasuite, then the list or the ranges, the
        // numbered ones on one line, and the rest.
        let shown = |key: &str| e.needs.get(key).is_none_or(|on| s.on(e, on));
        let before = s.list(e).len();
        let swatch = |i: usize| {
            let t = Target::Named(e.colors[i].key.clone());
            color_button(
                o.color(st, &t),
                String::new(),
                o.target == t,
                o.own,
                before + i,
            )
        };
        let numbered = |l: &str| {
            l.strip_prefix("Color ")
                .is_some_and(|n| n.bytes().all(|b| b.is_ascii_digit()))
        };
        for (i, x) in e
            .colors
            .iter()
            .enumerate()
            .filter(|(_, x)| x.key == "background")
        {
            c = c.push(setting(&x.label, swatch(i)));
        }
        if e.color_list.is_some() {
            c = if e.limits.is_some() {
                c.push(self.ranges(st, n, m, e))
            } else {
                c.push(o.list(st, e))
            };
        }
        let several: Vec<Element<'a, Msg>> = (0..e.colors.len())
            .filter(|i| numbered(&e.colors[*i].label))
            .map(|i| swatch(i).into())
            .collect();
        if !several.is_empty() {
            c = c.push(setting("Colors", Row::with_children(several).spacing(6)));
        }
        for (i, x) in e.colors.iter().enumerate() {
            if x.key != "background" && !numbered(&x.label) && shown(&x.key) {
                c = c.push(setting(&x.label, swatch(i)));
            }
        }
        for x in &e.settings {
            // A slider that a data source has taken over isn't shown.
            let taken = |i: usize| e.datasource && e.controls[i] == x.key && s.by[i].on;
            if taken(0) || taken(1) || !shown(&x.key) {
                continue;
            }
            let v = s.value(x);
            let key = x.key.clone();
            let send = move |v| Msg::Value(key.clone(), v);
            c = c.push(setting(&x.label, percent(v, x.min, x.max, o.own, send)));
            if x.key == "rotation" && v > FAST_ROTATION {
                c = c.push(
                    text(format!(
                        "Above {FAST_ROTATION} the colors move very fast and flash, which can be \
                         uncomfortable to look at and can trigger seizures in people with \
                         photosensitive epilepsy."
                    ))
                    .style(text::warning),
                );
            }
        }
        c.push(o.switches(e)).into()
    }

    fn attenuation<'a>(&self, o: &Output) -> Element<'a, Msg> {
        let icon = if self.attenuation {
            parts::CHEVRON_DOWN
        } else {
            parts::CHEVRON_RIGHT
        };
        let head = button(
            row![parts::icon(icon, 14.0), text("Attenuation")]
                .spacing(6)
                .align_y(Center),
        )
        .padding([2, 4])
        .style(parts::icon_style)
        .on_press(Msg::Attenuation);
        if !self.attenuation {
            return head.into();
        }
        column![
            head,
            note("Filtering of fluctuating values"),
            setting(
                "Rising values",
                percent(o.set.rising, 1, 100, o.own, Msg::Rising)
            ),
            setting(
                "Falling values",
                percent(o.set.falling, 1, 100, o.own, Msg::Falling)
            ),
        ]
        .spacing(8)
        .into()
    }

    /// The range of the data source for a "Control ... by data source".
    fn by<'a>(&self, st: &State, n: usize, i: usize, src: &'a DataSource) -> Element<'a, Msg> {
        let b = self.all[n].set.by[i];
        column![
            row![
                text("0 % at"),
                self.number(st, n, Field::From(i), &src.unit),
                space().width(8),
                text("100 % at"),
                self.number(st, n, Field::To(i), &src.unit),
            ]
            .spacing(8)
            .align_y(Center),
            canvases::reading_bar(b.from as f64, b.to as f64, reading(st, src)),
        ]
        .spacing(8)
        .into()
    }

    /// The ranges of the data source with a color each, on a bar.
    fn ranges<'a>(
        &'a self,
        st: &'a State,
        n: usize,
        m: &'a Mode,
        e: &'a Effect,
    ) -> Element<'a, Msg> {
        let o = &self.all[n];
        let s = &o.set;
        let (list, limits, [lo, hi]) = (s.list(e), s.all_limits(e), s.bar(e));
        let src = o.source(st);
        let unit = src.map_or("", |s| s.unit.as_str());
        let points = gradient(m);
        let fade = o.fades(m, e);
        const PARTS: usize = 160;
        let at = |i: usize| lo as f64 + (i as f64 + 0.5) / PARTS as f64 * (hi - lo) as f64;
        let bar = Ranges {
            lo,
            hi,
            limits: limits.clone(),
            selected: match o.target {
                Target::List(i) => Some(i),
                _ => None,
            },
            reading: src.and_then(|s| reading(st, s)),
            colors: (0..PARTS).map(|i| s.range_color(e, at(i), fade)).collect(),
            on: o.own,
        };
        let mut c = column![
            row![
                text("Bar from"),
                self.number(st, n, Field::BarLow, ""),
                text("to"),
                self.number(st, n, Field::BarHigh, unit),
                o.plus_minus(e, "Add a range above the last one", "Remove the last range"),
            ]
            .spacing(8)
            .align_y(Center),
            canvases::range_bar(bar, Msg::Select, Msg::Limit),
        ]
        .spacing(8);
        for (i, color) in list.iter().enumerate() {
            let t = Target::List(i);
            let name = o.name(st, &t);
            let mut r = row![
                color_button(*color, name, o.target == t, o.own, i).width(100),
                text(if points { "at" } else { "up to" }).width(34),
            ]
            .spacing(8)
            .align_y(Center);
            let limit = if points { i.checked_sub(1) } else { Some(i) };
            r = match limit.filter(|l| *l < limits.len()) {
                Some(l) => r.push(self.number(st, n, Field::Limit(l), unit)),
                None if points => r.push(text("the bar's start")),
                None => r.push(text("the bar's end")),
            };
            if let Some(key) = e.range_switches.get(i) {
                let key = key.clone();
                r = r.push(space().width(Fill)).push(
                    toggler(s.on(e, &key))
                        .label("Blink")
                        .on_toggle_maybe(o.own.then_some(move |on| Msg::Switch(key.clone(), on))),
                );
            }
            c = c.push(r);
        }
        c.into()
    }

    /// picker is the mode list for output n: aquasuite's effects. Off is the Strips switch.
    pub fn picker<'a>(&'a self, st: &'a State, n: usize, t: f32) -> Element<'a, Msg> {
        let o = &self.all[n];
        let Some(out) = st.output(o.key) else {
            return space().into();
        };
        let leds = |m: &Mode| preview::effect(&m.name, t, 24, preview::demo_color(&m.name));
        let mut c = Column::new().spacing(6);
        for m in out.modes.iter().filter(|m| offered(m)) {
            c = c.push(parts::mode_tile(
                m,
                leds(m),
                m.desc.clone(),
                m.name == o.mode,
                true,
            ));
        }
        if !out.unavailable.is_empty() {
            c = c.push(text("Need aquasuite on Windows").font(BOLD));
        }
        for m in &out.unavailable {
            let faint = leds(m).iter().map(|c| mix(DARK, *c, 0.35)).collect();
            let desc = format!("{}. Needs sound or screen data from aquasuite", m.desc);
            c = c.push(parts::mode_tile(m, faint, desc, false, false));
        }
        c.into()
    }

    pub fn chosen(&self, st: &State, n: usize) -> f32 {
        let o = &self.all[n];
        st.output(o.key).map_or(0.0, |out| {
            let shown = out
                .modes
                .iter()
                .filter(|m| offered(m))
                .chain(&out.unavailable);
            parts::how_far(&shown.cloned().collect::<Vec<_>>(), &o.mode)
        })
    }

    /// source_picker is the list of data sources for output n.
    pub fn source_picker<'a>(&'a self, st: &'a State, n: usize) -> Element<'a, Msg> {
        let o = &self.all[n];
        let now = o.source(st).map(|s| &s.name);
        let all: Vec<&DataSource> = sources(st, o.key).iter().collect();
        let rows = all.chunks(3).map(|part| {
            let mut r = Row::new().spacing(8);
            for s in part {
                let press = Some(Msg::Source(s.name.clone()));
                r = r.push(source_tile(st, s, now == Some(&s.name), press));
            }
            for _ in part.len()..3 {
                r = r.push(space().width(Fill));
            }
            r.into()
        });
        Column::with_children(rows).spacing(8).into()
    }
}

fn offered(m: &Mode) -> bool {
    m.kind.is_empty() && m.name != "off"
}

fn source_tile<'a>(
    st: &State,
    s: &'a DataSource,
    chosen: bool,
    press: Option<Msg>,
) -> Element<'a, Msg> {
    button(column![text(source_name(s)), text(source_reading(st, s))].spacing(2))
        .width(Fill)
        .padding([6, 10])
        .style(move |t: &Theme, status| parts::choice_style(t, status, chosen))
        .on_press_maybe(press)
        .into()
}

/// percent is one of an effect's sliders.
fn percent<'a>(
    v: i64,
    min: i64,
    max: i64,
    on: bool,
    send: impl Fn(i32) -> Msg + 'a,
) -> Element<'a, Msg> {
    let value = text(v.to_string()).width(28);
    if !on {
        return value.into(); // iced has no slider that's off
    }
    row![slider(min as i32..=max as i32, v as i32, send), value]
        .spacing(10)
        .align_y(Center)
        .into()
}

impl Output {
    fn color_section(&self, st: &State) -> Colors {
        let color = self.color(st, &self.target);
        let targets = self.targets(st);
        // The mode's own colors are shown together, an effect's one at a time.
        let together = matches!(self.target, Target::Mode(_)) && targets.len() > 1;
        let (shown, selected, names) = if together {
            let shown = targets.iter().map(|t| self.color(st, t)).collect();
            let i = targets.iter().position(|t| *t == self.target).unwrap_or(0);
            (shown, i, targets.iter().map(|t| self.name(st, t)).collect())
        } else {
            (vec![color; targets.len().min(1)], 0, vec![])
        };
        Colors {
            editing: match targets.len() {
                0 => Some("No colors to set".to_string()),
                n if n > 1 && !together => Some(self.name(st, &self.target)),
                _ => None,
            },
            shown,
            selected,
            names,
            color,
            hsv: self.hsv,
            hue_up: false,
            on: self.own && !targets.is_empty(),
        }
    }

    /// The effect's list of colors.
    fn list<'a>(&self, st: &State, e: &'a Effect) -> Element<'a, Msg> {
        let label = e.color_list.as_ref().map_or("", |c| c.label.as_str());
        let mut r = Row::new().spacing(6).align_y(Center);
        for i in 0..self.set.list(e).len() {
            let t = Target::List(i);
            r = r.push(color_button(
                self.color(st, &t),
                String::new(),
                self.target == t,
                self.own,
                i,
            ));
        }
        r = r.push(self.plus_minus(
            e,
            "Add a color (red, at the end)",
            "Remove the selected color",
        ));
        setting(label, r)
    }

    /// + and - for the list, each only where the effect allows it.
    fn plus_minus<'a>(&self, e: &Effect, add: &'a str, remove: &'a str) -> Element<'a, Msg> {
        let n = self.set.list(e).len();
        let (min, max) = e
            .color_list
            .as_ref()
            .map_or((0, 0), |c| (c.min.max(1), c.max));
        let mut r = Row::new().spacing(4);
        for (label, what, msg, on) in [
            ("+", add, Msg::AddColor, n < max),
            ("-", remove, Msg::RemoveColor, n > min),
        ] {
            if on && self.own {
                let b = button(text(label).width(Fill).align_x(Center))
                    .width(26)
                    .padding([4, 0])
                    .style(button::secondary)
                    .on_press(msg);
                r = r.push(tooltip(b, parts::hint(what), tooltip::Position::Bottom));
            }
        }
        r.into()
    }

    /// The switches in two columns, with Reverse direction in aquasuite's place.
    fn switches<'a>(&self, e: &'a Effect) -> Element<'a, Msg> {
        let mut all: Vec<Element<'a, Msg>> = vec![];
        let reverse = || -> Element<'a, Msg> {
            toggler(self.set.reverse)
                .label("Reverse direction")
                .on_toggle_maybe(self.own.then_some(Msg::Reverse))
                .into()
        };
        for x in e
            .switches
            .iter()
            .filter(|x| !e.range_switches.contains(&x.key))
        {
            if e.reverse && x.key == e.reverse_before {
                all.push(reverse());
            }
            let key = x.key.clone();
            all.push(
                toggler(self.set.on(e, &x.key))
                    .label(x.label.as_str())
                    .on_toggle_maybe(self.own.then_some(move |on| Msg::Switch(key.clone(), on)))
                    .into(),
            );
        }
        if e.reverse && e.reverse_before.is_empty() {
            all.push(reverse());
        }
        let mut c = Column::new().spacing(10);
        let mut all = all.into_iter();
        while let Some(first) = all.next() {
            let second = all.next().unwrap_or_else(|| space().into());
            let half = |x| iced::widget::container(x).width(Fill);
            c = c.push(row![half(first), half(second)].spacing(12));
        }
        c.into()
    }
}

/// A device's own Strips switch and brightness, for all its outputs.
struct Strips {
    /// Its settings, and whether the switch's is "off" (the D5 Next's) or "on".
    switch: &'static str,
    says_off: bool,
    brightness: &'static str,
    /// The button that takes the brightness out of the settings.
    give_back: &'static str,
    note: &'static str,
}

const STRIPS: [Strips; 2] = [
    Strips {
        switch: "d5_strips_off",
        says_off: true,
        brightness: "d5_brightness",
        give_back: "Let CoolerControl set it",
        note: "The D5 Next's brightness: it dims the pump ring and the RGBpx LED. Setting it here \
               overrides CoolerControl's D5 Next Brightness channel. Strips turns both off and \
               keeps their effects and colors.",
    },
    Strips {
        switch: "ls_strips",
        says_off: false,
        brightness: "ls_brightness",
        give_back: "Leave it unset",
        note: "The LEAKSHIELD's own switch and brightness, shown as it has them until they're set \
               here. Its alarms are on the plugin's page in CoolerControl.",
    },
];

fn device(n: usize) -> usize {
    usize::from(n == LEAKSHIELD)
}

impl Strips {
    fn on(&self, st: &State) -> bool {
        let set = st.setting(&[self.switch]).and_then(Value::as_bool);
        if self.says_off {
            set != Some(true)
        } else {
            set.or(st.ls_strips_now).unwrap_or(true)
        }
    }
    fn brightness_now(&self, st: &State) -> Option<i64> {
        if self.says_off {
            st.d5_brightness_now
        } else {
            st.ls_brightness_now
        }
    }
}

/// switch_strips is the setting for output n's device after its switch.
pub fn switch_strips(n: usize, on: bool) -> Edits {
    let s = &STRIPS[device(n)];
    let v = match (s.says_off, on) {
        (true, true) => Value::Null, // only "off" is a setting
        (true, false) => json!(true),
        (false, on) => json!(on),
    };
    let mut edits = Edits::new();
    put(&mut edits, &[s.switch], v);
    edits
}

/// set_brightness is the same for its brightness (None: not set here).
pub fn set_brightness(n: usize, v: Option<i32>) -> Edits {
    let mut edits = Edits::new();
    let v = v.map_or(Value::Null, Value::from);
    put(&mut edits, &[STRIPS[device(n)].brightness], v);
    edits
}

/// strips is the bar with the switch and brightness of output n's device.
pub fn strips(st: &State, n: usize) -> Element<'_, crate::Msg> {
    use crate::Msg;
    let s = &STRIPS[device(n)];
    let set = st.setting(&[s.brightness]).and_then(Value::as_i64);
    let now = set.or(s.brightness_now(st));
    let mut bar = row![
        text("Brightness"),
        text(now.map_or("Unknown".to_string(), |v| format!("{v} %"))).width(56),
        slider(0..=100, now.unwrap_or(100) as i32, move |v| {
            Msg::Brightness(n, Some(v))
        }),
    ]
    .spacing(10)
    .align_y(Center);
    if set.is_some() {
        bar = bar.push(
            button(s.give_back)
                .style(button::secondary)
                .on_press(Msg::Brightness(n, None)),
        );
    }
    boxed(
        column![
            toggler(s.on(st))
                .label("Strips")
                .on_toggle(move |on| Msg::Strips(n, on)),
            bar,
            note(s.note),
        ]
        .spacing(10),
    )
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::plugin;

    fn state(outputs: Value, settings: Value) -> State {
        serde_json::from_value(json!({
            "outputs": outputs,
            "settings": settings,
            "readings": {"water": {"value": 50.0, "unit": "°C"}},
            "coolercontrol": {"d5pump": {"mode": "status"}},
        }))
        .unwrap()
    }

    fn cases() -> Value {
        let file = std::env::var("AKVARELL_EFFECT_CASES");
        let text = match &file {
            Ok(f) => std::fs::read_to_string(f).unwrap(),
            Err(_) => include_str!("../tests/effects.json").to_string(),
        };
        serde_json::from_str(&text).unwrap()
    }

    /// Settings are read and written the same as by the plugin page (tests/effects.json: what it
    /// saves, for every effect).
    #[test]
    fn saves_what_the_page_saves() {
        let all = cases();
        for c in all["cases"].as_array().unwrap() {
            let name = c["output"].as_str().unwrap();
            let key = KEYS.into_iter().find(|k| *k == name).unwrap();
            let set = json!({"lighting": {key: c["lighting"]}});
            let st = state(all["outputs"].clone(), set);
            assert_eq!(
                Output::new(&st, key).lighting(&st),
                c["saved"],
                "{name} {}",
                c["lighting"]
            );
        }
    }

    struct Bench(State, Outputs);
    impl Bench {
        fn new(settings: Value) -> Self {
            let st = state(cases()["outputs"].clone(), settings);
            let o = Outputs::new(&st);
            Bench(st, o)
        }
        fn send(&mut self, n: usize, m: Msg) {
            let edits = self.1.update(&self.0, n, m);
            plugin::apply(&mut self.0.settings, &edits);
        }
        fn mode(&mut self, name: &str) {
            self.send(0, Msg::Mode(name.into()));
        }
        fn effect(&self, key: &str) -> Value {
            let path = ["lighting", "d5pump", "effect", key];
            self.0.setting(&path).cloned().unwrap_or(Value::Null)
        }
        fn typed(&mut self, f: Field, s: &str) {
            self.send(0, Msg::Typed(f, s.into()));
        }
    }

    #[test]
    fn choosing_an_effect_keeps_aquasuites_settings_until_one_is_changed() {
        let mut b = Bench::new(json!({}));
        assert_eq!(b.1.all[0].mode, "status"); // CoolerControl's
        b.mode("rainbow");
        assert_eq!(
            b.0.setting(&["lighting", "d5pump"]),
            Some(&json!({"mode": "rainbow", "colors": []}))
        );
        b.send(0, Msg::Value("speed".into(), 80));
        assert_eq!(b.effect("values"), json!({"speed": 80, "color_range": 100}));
    }

    #[test]
    fn color_lists() {
        let mut b = Bench::new(json!({}));
        b.mode("colorsequence");
        b.send(0, Msg::RemoveColor); // two is the least
        assert_eq!(b.effect("color_list"), Value::Null);
        for _ in 0..9 {
            b.send(0, Msg::AddColor);
        }
        assert_eq!(b.effect("color_list").as_array().unwrap().len(), 6);
        b.send(0, Msg::Select(1));
        b.send(0, Msg::Color(Rgb([1, 2, 3])));
        assert_eq!(b.effect("color_list")[1], json!("#010203"));
        b.send(0, Msg::RemoveColor);
        assert_eq!(b.effect("color_list").as_array().unwrap().len(), 5);
        assert_eq!(b.effect("color_list")[1], json!("#ff0000"));
        assert_eq!(b.1.all[0].target, Target::List(0));
    }

    #[test]
    fn ranges() {
        let mut b = Bench::new(json!({}));
        b.mode("colorswitch");
        b.send(0, Msg::AddColor);
        assert_eq!(b.effect("limits"), json!([25, 35]));
        // Typed limits and bar ends count once the box is left.
        b.typed(Field::BarHigh, "6");
        assert_eq!(b.effect("limits"), json!([25, 35]));
        b.typed(Field::BarHigh, "60");
        b.typed(Field::Limit(0), "50"); // on to another box
        assert_eq!(b.effect("limit_range"), json!([0, 60]));
        assert_eq!(b.effect("limits"), json!([25, 35]));
        b.send(0, Msg::Done);
        assert_eq!(b.effect("limits"), json!([35, 50])); // in order
        b.send(0, Msg::Limit(1, 40.0));
        b.send(0, Msg::RemoveColor);
        assert_eq!(b.effect("limits"), json!([35]));
        // 50 °C is in the second range.
        b.send(0, Msg::Select(1));
        b.send(0, Msg::Color(Rgb([9, 8, 7])));
        assert_eq!(b.1.all[0].leds(&b.0, 0.0, true), vec![Rgb([9, 8, 7]); LEDS]);
        assert_eq!(b.1.all[0].leds(&b.0, 0.0, false), vec![DARK; LEDS]);
    }

    #[test]
    fn data_sources() {
        let mut b = Bench::new(json!({}));
        b.mode("static");
        b.send(0, Msg::By(0, true));
        assert_eq!(b.effect("control1_by"), json!([20, 70]));
        // Not saved while it isn't a range.
        b.typed(Field::To(0), "7");
        assert!(b.1.all[0].problem(&b.0).is_some());
        assert_eq!(b.effect("control1_by"), json!([20, 70]));
        b.typed(Field::To(0), "75");
        assert_eq!(b.effect("control1_by"), json!([20, 75]));
        b.send(0, Msg::Source("flow".into()));
        assert_eq!(b.effect("control1_by"), json!([0, 300]));
        assert_eq!(b.effect("source"), json!("flow"));
        // The other output takes over all of it.
        b.send(1, Msg::Copy);
        assert_eq!(
            b.0.setting(&["lighting", "d5rgbpx"]),
            b.0.setting(&["lighting", "d5pump"])
        );
    }

    #[test]
    fn leakshield_pressure_below_zero() {
        let mut b = Bench::new(json!({}));
        let n = LEAKSHIELD;
        b.send(n, Msg::Mode("colorswitch".into()));
        b.send(n, Msg::Typed(Field::BarLow, "-500".into()));
        b.send(n, Msg::Typed(Field::Limit(0), "-120".into()));
        b.send(n, Msg::By(0, true));
        b.send(n, Msg::Typed(Field::From(0), "-400".into()));
        b.send(n, Msg::Typed(Field::To(0), "-50".into()));
        let effect = b.0.setting(&["lighting", "leakshield", "effect"]).unwrap();
        assert_eq!(effect["limit_range"], json!([-500, 100]));
        assert_eq!(effect["limits"], json!([-120]));
        assert_eq!(effect["control1_by"], json!([-400, -50]));
        // It has no other output to copy from.
        let was = b.0.settings.clone();
        b.send(n, Msg::Copy);
        assert_eq!(b.0.settings, was);
    }

    #[test]
    fn strips_and_brightness() {
        let mut st = state(json!([]), json!({}));
        (st.ls_strips_now, st.ls_brightness_now) = (Some(false), Some(70));
        let [d5, ls] = &STRIPS;
        assert!(d5.on(&st) && !ls.on(&st));
        for (n, on, want) in [
            (0, false, json!({"d5_strips_off": true})),
            (1, true, json!({})),
            (2, true, json!({"ls_strips": true})),
            (2, false, json!({"ls_strips": false})),
        ] {
            plugin::apply(&mut st.settings, &switch_strips(n, on));
            assert_eq!(Value::Object(st.settings.clone()), want);
        }
        plugin::apply(&mut st.settings, &set_brightness(2, Some(30)));
        assert_eq!(st.settings["ls_brightness"], 30);
        plugin::apply(&mut st.settings, &set_brightness(2, None));
        assert!(!st.settings.contains_key("ls_brightness"));
    }

    #[test]
    fn previews_draw_every_led() {
        for out in cases()["outputs"].as_array().unwrap() {
            let out: plugin::Output = serde_json::from_value(out.clone()).unwrap();
            for m in out.modes.iter().chain(&out.unavailable) {
                for t in 0..200 {
                    let t = t as f32 * 0.137;
                    let c = preview::demo_color(&m.name);
                    assert_eq!(preview::effect(&m.name, t, 24, c).len(), 24, "{}", m.name);
                }
            }
        }
    }
}
