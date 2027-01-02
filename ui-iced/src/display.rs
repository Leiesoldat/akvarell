//! The Display tabs of the LEAKSHIELD and the D5 Next. The settings live on the device, not in the
//! plugin's settings: they're read when the tab opens and, like aquasuite's, a change is written
//! shortly after the last one.
use crate::canvases::{self, Picture, Sketch};
use crate::parts::{self, boxed, note};
use crate::pictures::{self, Editor, Then};
use iced::widget::{
    Column, Row, button, column, container, pick_list, row, rule, space, text, text_input, toggler,
};
use iced::{Center, Element, Fill, FillPortion};
use serde::Deserialize;
use std::collections::BTreeMap;
use std::fmt;
use std::time::{Duration, Instant};

/// How often the picture is read, counted loosely: the window asks every 2 s.
const LOOK_EVERY: Duration = Duration::from_millis(3500);
/// The same once it failed: each try can keep a LEAKSHIELD that doesn't answer busy for seconds.
const LOOK_FAILED: Duration = Duration::from_secs(30);

/// uiDisplay in the plugin.
#[derive(Debug, Clone, Default, Deserialize)]
pub struct Data {
    settings: Vec<Setting>,
    /// The LEAKSHIELD's, each with all settings by name.
    #[serde(default)]
    pages: Vec<BTreeMap<String, String>>,
    #[serde(default)]
    templates: Vec<Template>,
    #[serde(default)]
    sources: Vec<String>,
    /// Empty in the answer to a change.
    #[serde(default)]
    texts: Vec<Label>,
    #[serde(default)]
    icons: Vec<Picture>,
    #[serde(default)]
    logo: Option<Picture>,
    /// The logo and icons from before the first change, empty until then.
    #[serde(default)]
    originals: Vec<Picture>,
}

#[derive(Debug, Clone, Deserialize)]
struct Setting {
    name: String,
    value: String,
    /// None: a number.
    #[serde(default)]
    choices: Vec<String>,
}

#[derive(Debug, Clone, Deserialize)]
struct Template {
    name: String,
    label: String,
    texts: usize,
    icons: usize,
    sources: usize,
    limits: bool,
}

#[derive(Debug, Clone, Deserialize)]
struct Label {
    name: String,
    text: String,
}

#[derive(Debug, Clone, Deserialize)]
pub struct Screen {
    page: usize,
    #[serde(flatten)]
    picture: Picture,
}

/// An entry in a list: what's sent, and how it's shown.
#[derive(Debug, Clone, PartialEq)]
struct Choice {
    value: String,
    label: String,
}
impl fmt::Display for Choice {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str(&self.label)
    }
}

#[derive(Debug, Clone)]
pub enum Msg {
    Read(Result<Data, String>),
    /// A page's setting (page 0: the whole display's).
    Set(usize, String, String),
    Due(u64),
    Sent(Result<Data, String>),
    Page(usize),
    Screen(Result<Screen, String>),
    /// Reads every page's picture, or stops doing so; and the next one of them.
    Pictures,
    NextPicture,
    /// Renaming a text: opens it, what's typed, and saving it or not.
    Rename(Option<String>),
    Typed(String),
    SaveName,
    Renamed(Result<Data, String>),
    /// Changing an icon or the logo, and its answer.
    Draw(pictures::Msg),
    Drawn(Result<Data, String>),
}

/// What the window does after a message.
#[derive(Debug, PartialEq)]
pub enum Do {
    Read,
    /// Msg::Due with this number, once the changes had time to settle.
    Wait(u64),
    Send(usize, Vec<String>),
    /// Reads the picture, after turning the display to a page unless it's 0.
    Look(usize),
    /// Msg::NextPicture after a pause.
    Pause,
    Name(String, String),
    /// Asks for an image file for this picture, and has the plugin fit it in.
    Choose(String),
    /// Changes a picture to these pixels.
    Picture(String, String),
    Say(String),
    Fail(String),
}

type Readings = BTreeMap<String, crate::plugin::Reading>;
type Edits = BTreeMap<(usize, String), String>;

pub struct Display {
    leakshield: bool,
    data: Option<Data>,
    failed: Option<String>,
    reading: bool,
    /// Changed here: not sent yet, and on the way.
    edits: Edits,
    sending: Option<Edits>,
    turn: u64,
    /// The page chosen here, from 1.
    page: usize,
    screen: Option<Screen>,
    looking: bool,
    looked: Option<Instant>,
    /// Each page's picture as it was last seen, by page.
    pictures: BTreeMap<usize, Picture>,
    /// The pages whose pictures are still to be read, the next one last.
    queue: Vec<usize>,
    renaming: Option<(String, String)>,
    editor: Option<Editor>,
}

const LABELS: [(&str, &str); 11] = [
    ("brightness", "Brightness"),
    ("idle-brightness", "Brightness when idle"),
    ("page-time", "Next page after"),
    ("temperature-unit", "Temperature unit"),
    ("flow-unit", "Flow unit"),
    ("rotate", "Rotate by 180°"),
    ("auto-invert", "Invert automatically"),
    ("invert", "Invert"),
    ("standby-off", "Switch off after 10 minutes in standby"),
    ("keys", "Keys on the device"),
    ("touch", "Touch interface"),
];

/// The D5 Next's pages, as aquasuite calls them.
const D5_PAGES: [(&str, &str); 17] = [
    ("info", "Device info"),
    ("pump-speed-flow", "Pump speed / flow"),
    ("pump-power", "Pump power"),
    ("pump-speed-water-temp", "Pump speed / water temp."),
    ("fan-power-speed", "Fan power / speed"),
    ("fan-voltage-power", "Fan voltage / power"),
    ("fan-speed-water-temp", "Fan speed / water temp."),
    ("pump-fan-speed", "Pump speed / fan speed"),
    ("pump-fan-power", "Pump power / fan power"),
    ("pump-fan-output", "Pump output / fan output"),
    ("water-temp-flow", "Water temp. / flow"),
    ("chart1", "Chart 1"),
    ("chart2", "Chart 2"),
    ("chart3", "Chart 3"),
    ("chart4", "Chart 4"),
    ("fan-summary", "Fan summary"),
    ("pump-summary", "Pump summary"),
];

/// spoken is a value's name as the lists show it.
fn spoken(v: &str) -> String {
    let fixed = [
        ("c", "Celsius (°C)"),
        ("f", "Fahrenheit (°F)"),
        ("gallons-us", "Gallons (US)"),
        ("gallons-uk", "Gallons (UK)"),
        ("cpu", "CPU"),
        ("plus-minus", "Plus / minus"),
        ("voltage-12v", "Voltage (12 V)"),
        ("voltage-5v", "Voltage (5 V)"),
        ("0.5s", "Every 0.5 seconds"),
        ("1s", "Every second"),
        ("5s", "Every 5 seconds"),
        ("10s", "Every 10 seconds"),
        ("30s", "Every 30 seconds"),
        ("1min", "Every minute"),
        ("5min", "Every 5 minutes"),
        ("10min", "Every 10 minutes"),
    ];
    if let Some(f) = fixed.iter().find(|f| f.0 == v) {
        return f.1.to_string();
    }
    let words = v.replace('-', " ").replace("temp", "temperature");
    let mut c = words.chars();
    c.next()
        .map(|first| first.to_uppercase().chain(c).collect())
        .unwrap_or_default()
}

/// typed is a typed number as the plugin takes it, to compare with the device's; None: it doesn't
/// take it. Every other setting is as it is.
fn typed(name: &str, v: &str) -> Option<String> {
    if name == "page-time" && v != "off" {
        let n = parts::number(v.trim_end().trim_end_matches('s'));
        return n
            .filter(|n| (3.0..=29.0).contains(n))
            .map(|n| n.to_string());
    }
    if name.starts_with("min") || name.starts_with("max") {
        return v.trim().parse::<u16>().ok().map(|n| n.to_string());
    }
    Some(v.to_string())
}

fn is_typed(name: &str) -> bool {
    name == "page-time" || name.starts_with("min") || name.starts_with("max")
}

impl Display {
    pub fn new(leakshield: bool) -> Self {
        Display {
            leakshield,
            data: None,
            failed: None,
            reading: false,
            edits: Edits::new(),
            sending: None,
            turn: 0,
            page: 1,
            screen: None,
            looking: false,
            looked: None,
            pictures: BTreeMap::new(),
            queue: vec![],
            renaming: None,
            editor: None,
        }
    }

    pub fn device(&self) -> &'static str {
        if self.leakshield {
            "leakshield"
        } else {
            "d5next"
        }
    }

    /// open reads the device again; discard drops what isn't sent yet.
    pub fn open(&mut self, discard: bool) -> Vec<Do> {
        if discard {
            self.edits.clear();
            self.renaming = None;
            self.editor = None;
        }
        if self.reading {
            return vec![];
        }
        self.reading = true;
        vec![Do::Read]
    }

    /// look keeps the picture up to date while the tab is open.
    pub fn look(&mut self, page: usize) -> Vec<Do> {
        let busy = self.looking || !self.queue.is_empty();
        if !self.leakshield || self.data.is_none() || (busy && page == 0) {
            return vec![];
        }
        // aquasuite doesn't ask more often than this either.
        let every = if self.screen.is_some() {
            LOOK_EVERY
        } else {
            LOOK_FAILED
        };
        if page == 0 && self.looked.is_some_and(|t| t.elapsed() < every) {
            return vec![];
        }
        self.looked = Some(Instant::now());
        self.looking = true;
        vec![Do::Look(page)]
    }

    fn next_picture(&mut self) -> Vec<Do> {
        if self.looking {
            return vec![]; // its answer goes on with the next one
        }
        match self.queue.pop() {
            Some(n) => self.look(n),
            None => vec![],
        }
    }

    fn on_device(&self, page: usize, name: &str) -> &str {
        let Some(d) = &self.data else { return "" };
        if page == 0 {
            let s = d.settings.iter().find(|s| s.name == name);
            return s.map_or("", |s| &s.value);
        }
        d.pages
            .get(page - 1)
            .and_then(|p| p.get(name))
            .map_or("", String::as_str)
    }

    /// value is a setting as it's shown: changed here, or as the device has it.
    fn value(&self, page: usize, name: &str) -> &str {
        let key = (page, name.to_string());
        self.edits
            .get(&key)
            .or_else(|| self.sending.as_ref()?.get(&key))
            .map_or_else(|| self.on_device(page, name), String::as_str)
    }

    fn sendable(&self, (page, name): &(usize, String), v: &str) -> bool {
        let new = typed(name, v);
        new.is_some() && (!is_typed(name) || new != typed(name, self.on_device(*page, name)))
    }

    /// waiting: there are changes the device doesn't have yet.
    pub fn waiting(&self) -> bool {
        self.sending.is_some() || self.edits.iter().any(|(k, v)| self.sendable(k, v))
    }

    /// send sends the changes a page at a time.
    pub fn send(&mut self) -> Vec<Do> {
        if self.sending.is_some() {
            return vec![];
        }
        let first = self.edits.iter().find(|(k, v)| self.sendable(k, v));
        let Some(page) = first.map(|(k, _)| k.0) else {
            return vec![];
        };
        let now: Edits = self
            .edits
            .iter()
            .filter(|(k, v)| k.0 == page && self.sendable(k, v))
            .map(|(k, v)| (k.clone(), v.clone()))
            .collect();
        self.edits.retain(|k, _| !now.contains_key(k));
        // Sources first: some take the decimals away, which a change of those has to survive.
        let mut list: Vec<_> = now.iter().map(|(k, v)| (&k.1, v)).collect();
        list.sort_by_key(|(n, _)| !n.starts_with("source"));
        let changes = list.iter().map(|(n, v)| format!("{n}={v}")).collect();
        self.sending = Some(now);
        vec![Do::Send(page, changes)]
    }

    fn took(&mut self, mut d: Data) {
        if let Some(old) = self.data.take()
            && d.texts.is_empty()
        {
            d.texts = old.texts;
            d.icons = old.icons;
            d.logo = old.logo;
            d.originals = old.originals;
        }
        self.data = Some(d);
        self.failed = None;
    }

    pub fn update(&mut self, m: Msg) -> Vec<Do> {
        match m {
            Msg::Read(r) => {
                self.reading = false;
                match r {
                    Ok(d) => {
                        self.took(d);
                        return self.look(0);
                    }
                    Err(e) => {
                        self.data = None;
                        self.failed = Some(e);
                    }
                }
            }
            Msg::Set(page, name, v) => {
                self.queue.clear();
                self.edits.insert((page, name), v);
                self.turn += 1;
                return vec![Do::Say("Applying in a moment…".into()), Do::Wait(self.turn)];
            }
            Msg::Due(turn) => {
                if turn == self.turn {
                    let out = self.send();
                    if out.is_empty() && self.sending.is_none() && !self.edits.is_empty() {
                        return vec![Do::Say(String::new())]; // only a value that can't be sent
                    }
                    return out;
                }
            }
            Msg::Sent(r) => {
                let sent = self.sending.take().unwrap_or_default();
                match r {
                    Ok(d) => {
                        self.took(d);
                        let mut out = self.send();
                        if out.is_empty() {
                            let at = chrono::Local::now().format("%H:%M:%S");
                            out.push(Do::Say(format!("Applied {at}.")));
                            let page = sent.keys().next().map_or(0, |k| k.0);
                            out.extend(self.look(page));
                        }
                        return out;
                    }
                    Err(e) => {
                        // Kept, so the next change (or closing) tries them again.
                        for (k, v) in sent {
                            self.edits.entry(k).or_insert(v);
                        }
                        return vec![Do::Fail(format!("Not applied to the display: {e}"))];
                    }
                }
            }
            Msg::Page(n) => {
                self.page = n;
                self.renaming = None;
                self.queue.clear();
                return self.look(n);
            }
            Msg::Screen(r) => {
                self.looking = false;
                self.screen = r.ok();
                match &self.screen {
                    Some(s) => {
                        self.pictures.insert(s.page, s.picture.clone());
                    }
                    None => self.queue.clear(),
                }
                if !self.queue.is_empty() {
                    return vec![Do::Pause];
                }
            }
            Msg::Pictures => {
                if !self.queue.is_empty() {
                    self.queue.clear();
                    return vec![];
                }
                // The chosen page comes last, so the display ends on it.
                let all = 1..=self.data.as_ref().map_or(0, |d| d.pages.len());
                self.queue = [self.page]
                    .into_iter()
                    .chain(all.rev().filter(|n| *n != self.page))
                    .collect();
                return self.next_picture();
            }
            Msg::NextPicture => return self.next_picture(),
            Msg::Rename(name) => {
                self.renaming = name.map(|n| {
                    let now = self.text_of(&n);
                    (n, now)
                });
            }
            Msg::Typed(s) => {
                if let Some((_, t)) = &mut self.renaming {
                    *t = s;
                }
            }
            Msg::SaveName => {
                if let Some((n, t)) = self.renaming.take()
                    && name_problem(&t).is_none()
                    && t != self.text_of(&n)
                {
                    return vec![Do::Name(n, t)];
                }
            }
            Msg::Renamed(r) => match r {
                Ok(d) => {
                    self.took(d);
                    let mut out = vec![Do::Say("Text renamed.".into())];
                    out.extend(self.look(self.page));
                    return out;
                }
                Err(e) => return vec![Do::Fail(format!("Text not renamed: {e}"))],
            },
            Msg::Draw(pictures::Msg::Open(name)) => {
                self.editor = name.and_then(|n| self.edit(&n));
            }
            Msg::Draw(m) => {
                let Some(e) = &mut self.editor else {
                    return vec![];
                };
                return match e.update(m) {
                    Then::Nothing => vec![],
                    Then::Choose(name) => vec![Do::Choose(name)],
                    Then::Save(name, pixels) => {
                        self.queue.clear();
                        vec![Do::Picture(name, pixels)]
                    }
                    Then::Fail(e) => vec![Do::Fail(e)],
                };
            }
            Msg::Drawn(r) => match r {
                Ok(d) => {
                    self.took(d);
                    // Another one may have been opened meanwhile.
                    if self.editor.as_ref().is_some_and(|e| e.saving) {
                        self.editor = None;
                    }
                    let mut out = vec![Do::Say("Picture saved.".into())];
                    out.extend(self.look(self.page));
                    return out;
                }
                Err(e) => {
                    if let Some(ed) = &mut self.editor {
                        ed.saving = false;
                    }
                    return vec![Do::Fail(format!("Picture not saved: {e}"))];
                }
            },
        }
        vec![]
    }

    fn edit(&self, name: &str) -> Option<Editor> {
        let d = self.data.as_ref()?;
        let now = d.logo.iter().chain(&d.icons).find(|p| p.name == name)?;
        let original = d.originals.iter().find(|p| p.name == name);
        Some(Editor::new(now, name, original))
    }

    fn text_of(&self, name: &str) -> String {
        let texts = self.data.iter().flat_map(|d| &d.texts);
        texts
            .filter(|t| t.name == name)
            .map(|t| t.text.clone())
            .next()
            .unwrap_or_else(|| spoken(name))
    }

    // --- The view

    /// view needs the live readings for the D5 Next's pages.
    pub fn view<'a>(&'a self, readings: &'a Readings) -> Element<'a, Msg> {
        let Some(d) = &self.data else {
            return boxed(match &self.failed {
                Some(e) => text(e).style(parts::error),
                None => note("Reading the display's settings…"),
            });
        };
        if self.leakshield {
            self.leakshield(d)
        } else {
            self.d5next(d, readings)
        }
    }

    /// whole is the settings of the whole display: the lists and the switches.
    fn whole<'a>(&'a self, d: &'a Data) -> (Vec<Element<'a, Msg>>, Vec<Element<'a, Msg>>) {
        let (mut lists, mut switches) = (vec![], vec![]);
        for s in &d.settings {
            let Some((_, label)) = LABELS.iter().find(|l| l.0 == s.name) else {
                continue;
            };
            if s.name == "page-time" {
                lists.push(line(*label, self.page_time()));
            } else if s.choices.iter().any(|c| c == "on") {
                // As in aquasuite, inverting by hand needs the automatic off.
                let free = s.name != "invert" || self.value(0, "auto-invert") == "off";
                switches.push(self.switch(0, &s.name, label, free));
            } else {
                lists.push(line(*label, self.list(0, &s.name, &s.choices)));
            }
        }
        (lists, switches)
    }

    /// page_time also has aquasuite's "Disable automatic page change", which is a time to the device.
    fn page_time(&self) -> Element<'_, Msg> {
        let v = self.value(0, "page-time");
        let set = |v: String| Msg::Set(0, "page-time".into(), v);
        let auto = v != "off";
        let shown = if auto {
            v.strip_suffix(" s").unwrap_or(v)
        } else {
            ""
        };
        let input = text_input("", shown)
            .width(64)
            .on_input_maybe(auto.then_some(set));
        let hint = if typed("page-time", v).is_some() {
            note("seconds")
        } else {
            text("3 to 29 seconds").style(parts::error)
        };
        let auto =
            toggler(auto).on_toggle(move |on| set(if on { "10".into() } else { "off".into() }));
        row![input, hint, space().width(8), auto, text("Automatically")]
            .spacing(8)
            .align_y(Center)
            .into()
    }

    /// limits are the ends of a value's bar.
    fn limits(&self, page: usize, i: usize) -> Element<'_, Msg> {
        let end = |what: &'static str| {
            let name = format!("{what}{i}");
            let v = self.value(page, &name);
            let bad = typed(&name, v).is_none();
            let mut r = row![
                text(if what == "min" { "Min" } else { "Max" }),
                text_input("", v)
                    .width(72)
                    .on_input(move |s| Msg::Set(page, name.clone(), s)),
            ]
            .spacing(8)
            .align_y(Center);
            if bad {
                r = r.push(text("0 to 65535").style(parts::error));
            }
            r
        };
        row![end("min"), end("max")]
            .spacing(16)
            .align_y(Center)
            .into()
    }

    fn switch<'a>(
        &'a self,
        page: usize,
        name: &str,
        label: &'a str,
        free: bool,
    ) -> Element<'a, Msg> {
        let name = name.to_string();
        let on = self.value(page, &name) == "on";
        let to = move |on: bool| {
            let v = if on { "on" } else { "off" };
            Msg::Set(page, name.clone(), v.into())
        };
        let label = if free { text(label) } else { note(label) };
        row![toggler(on).on_toggle_maybe(free.then_some(to)), label]
            .spacing(8)
            .align_y(Center)
            .into()
    }

    fn list<'a>(&'a self, page: usize, name: &str, values: &[String]) -> Element<'a, Msg> {
        let all = values.iter().map(|v| Choice {
            value: v.clone(),
            label: spoken(v),
        });
        self.choose(page, name, all.collect())
    }

    fn choose<'a>(&'a self, page: usize, name: &str, all: Vec<Choice>) -> Element<'a, Msg> {
        let now = self.value(page, name);
        let chosen = all.iter().find(|c| c.value == now).cloned();
        let name = name.to_string();
        // One this version doesn't know shows as the plugin calls it.
        pick_list(all, chosen, move |c: Choice| {
            Msg::Set(page, name.clone(), c.value)
        })
        .placeholder(now)
        .width(Fill)
        .into()
    }

    /// As aquasuite's: the whole display, the charts, then a picture of every page.
    fn d5next<'a>(&'a self, d: &'a Data, readings: &'a Readings) -> Element<'a, Msg> {
        let (lists, switches) = self.whole(d);
        let settings = column![
            text("Display settings").size(14),
            row![
                Column::with_children(lists).spacing(10).width(Fill),
                Column::with_children(switches).spacing(12).width(Fill),
            ]
            .spacing(32),
        ]
        .spacing(12);

        let interval: &[String] = d
            .settings
            .iter()
            .find(|s| s.name == "chart1-interval")
            .map_or(&[], |s| &s.choices);
        let charts = (1..=4).map(|n| {
            column![
                text(format!("Chart {n}")),
                canvases::sketch(self.sketch(&format!("chart{n}"), readings), false),
                self.list(0, &format!("chart{n}-source"), &d.sources),
                self.list(0, &format!("chart{n}-interval"), interval),
            ]
            .spacing(8)
            .align_x(Center)
            .width(Fill)
            .into()
        });
        let charts = column![
            text("Charts").size(14),
            Row::with_children(charts).spacing(16)
        ]
        .spacing(12);

        let shown = |n: &str| self.value(0, &format!("page-{n}")) == "on";
        let none = D5_PAGES.iter().all(|(n, _)| !shown(n));
        let hint = if none {
            text("No page is shown.").style(parts::error)
        } else {
            note("Click a page to show or hide it on the D5 Next.")
        };
        let mut pages = column![
            row![text("Pages").size(14), hint]
                .spacing(16)
                .align_y(Center)
        ]
        .spacing(10);
        for part in D5_PAGES.chunks(7) {
            let tiles = part.iter().map(|(name, label)| {
                let on = shown(name);
                let to = if on { "off" } else { "on" };
                let label = if on { text(*label) } else { note(*label) };
                column![
                    button(canvases::sketch(self.sketch(name, readings), !on))
                        .padding(3)
                        .style(move |t, s| parts::choice_style(t, s, on))
                        .on_press(Msg::Set(0, format!("page-{name}"), to.into())),
                    label.size(11),
                ]
                .spacing(4)
                .align_x(Center)
                .width(134)
                .into()
            });
            pages = pages.push(Row::with_children(tiles).spacing(8));
        }
        column![boxed(settings), boxed(charts), boxed(pages)]
            .spacing(12)
            .into()
    }

    /// reading is a live value in the units the display is set to. Without one it's
    /// the unit alone.
    fn reading(&self, readings: &Readings, name: &str, unit: &str) -> String {
        let Some(v) = readings.get(name).and_then(|r| r.value) else {
            return format!("– {unit}");
        };
        match name {
            "water" if self.value(0, "temperature-unit") == "f" => {
                format!("{:.1} °F", v * 1.8 + 32.0)
            }
            "water" => format!("{v:.1} °C"),
            "flow" => match self.value(0, "flow-unit") {
                "gallons-us" => format!("{:.1} gal/h", v / 3.785),
                "gallons-uk" => format!("{:.1} gal/h", v / 4.546),
                _ => format!("{v:.0} l/h"),
            },
            _ if unit == "W" || unit == "V" => format!("{v:.1} {unit}"),
            _ => format!("{v:.0} {unit}"),
        }
    }

    fn sketch(&self, page: &str, readings: &Readings) -> Sketch {
        let value = |name, unit| self.reading(readings, name, unit);
        let (flow, water) = (value("flow", "l/h"), value("water", "°C"));
        let (rpm, duty) = (value("pumpspeed", "rpm"), value("pumpduty", "%"));
        let (fan_rpm, fan_duty) = (value("fanspeed", "rpm"), value("fanduty", "%"));
        let (watts, fan_watts) = (value("pumpwatts", "W"), value("fanwatts", "W"));
        let (amps, fan_amps) = (value("pumpamps", "mA"), value("fanamps", "mA"));
        let volts = value("fanvolts", "V");
        let two = |a: &str, x: String, b: &str, y: String| {
            Sketch::Values([a.to_string(), b.to_string()], [x, y])
        };
        let rows = |rows: [(&str, String); 5]| {
            Sketch::Rows(rows.map(|(n, v)| (n.to_string(), v)).to_vec())
        };
        match page {
            "info" => Sketch::Name("D5 Next".into(), "Firmware".into()),
            "pump-speed-flow" => two("Pump", rpm, "Flow", flow),
            "pump-power" => two("Pump", duty, "", watts),
            "pump-speed-water-temp" => two("Pump", rpm, "Water", water),
            "fan-power-speed" => two("Fan", fan_duty, "", fan_rpm),
            "fan-voltage-power" => two("Fan", volts, "", fan_watts),
            "fan-speed-water-temp" => two("Fan", fan_rpm, "Water", water),
            "pump-fan-speed" => two("Pump", rpm, "Fan", fan_rpm),
            "pump-fan-power" => two("Pump", watts, "Fan", fan_watts),
            "pump-fan-output" => two("Pump", duty, "Fan", fan_duty),
            "water-temp-flow" => two("Water", water, "Flow", flow),
            "fan-summary" => rows([
                ("Fan", fan_duty),
                ("Voltage", volts),
                ("Current", fan_amps),
                ("Power", fan_watts),
                ("Speed", fan_rpm),
            ]),
            "pump-summary" => rows([
                ("Pump", duty),
                ("Current", amps),
                ("Speed", rpm),
                ("Power", watts),
                ("Flow", flow),
            ]),
            chart => Sketch::Chart(spoken(self.value(0, &format!("{chart}-source")))),
        }
    }

    /// As aquasuite's: the pages in a row, the chosen one below, then the whole display.
    fn leakshield<'a>(&'a self, d: &'a Data) -> Element<'a, Msg> {
        let tiles = (1..=d.pages.len()).map(|n| self.tile(d, n));
        let reading = !self.queue.is_empty();
        let pictures = button(if reading { "Stop" } else { "Refresh pictures" })
            .style(button::secondary)
            .on_press(Msg::Pictures);
        let now = match &self.screen {
            _ if reading => "Turning the display to each page…".to_string(),
            Some(s) => format!("The display shows page {} now.", s.page),
            None => "What the display shows isn't known right now.".to_string(),
        };
        let pages = column![
            row![
                text("Pages").size(14),
                note(now),
                space::horizontal(),
                pictures
            ]
            .spacing(16)
            .align_y(Center),
            Row::with_children(tiles).spacing(6),
            rule::horizontal(1),
            self.page(d),
        ]
        .spacing(12);

        let (lists, switches) = self.whole(d);
        let settings = column![
            text("Display settings").size(14),
            row![
                Column::with_children(lists).spacing(10).width(Fill),
                Column::with_children(switches).spacing(12).width(Fill),
            ]
            .spacing(32),
        ]
        .spacing(12);
        let drawn = d.logo.as_ref().map(|logo| {
            let icons = d.icons.iter().map(|p| (p.name.as_str(), p)).collect();
            pictures::view(logo, icons, self.editor.as_ref(), spoken).map(Msg::Draw)
        });
        column![boxed(pages), drawn, boxed(settings)]
            .spacing(12)
            .into()
    }

    fn template<'a>(&self, d: &'a Data, page: usize) -> Option<&'a Template> {
        let now = self.value(page, "template");
        d.templates.iter().find(|t| t.name == now)
    }

    /// shown is a page's picture, or its template's name while there's none.
    fn shown<'a>(&'a self, d: &'a Data, n: usize, scale: f32) -> Element<'a, Msg> {
        match self.pictures.get(&n) {
            Some(p) => canvases::picture(p, scale, true),
            None => {
                let label = self.template(d, n).map_or("Unknown", |t| &t.label);
                container(text(label).size(if scale < 1.0 { 11 } else { 14 }).center())
                    .center_x(128.0 * scale)
                    .center_y(64.0 * scale)
                    .style(|_| container::Style {
                        background: Some(iced::Color::BLACK.into()),
                        text_color: Some(iced::Color::WHITE),
                        ..container::Style::default()
                    })
                    .into()
            }
        }
    }

    fn tile<'a>(&'a self, d: &'a Data, n: usize) -> Element<'a, Msg> {
        let when = match (self.value(n, "normal"), self.value(n, "standby")) {
            ("on", "on") => "",
            ("on", _) => "operation",
            (_, "on") => "standby",
            _ => "hidden",
        };
        let chosen = n == self.page;
        let picture = self.shown(d, n, 0.625);
        let under = row![
            text(n.to_string()),
            space::horizontal(),
            note(when).size(11)
        ]
        .align_y(Center)
        .width(80);
        button(column![picture, under].spacing(4))
            .padding(6)
            .style(move |t, s| parts::choice_style(t, s, chosen))
            .on_press(Msg::Page(n))
            .into()
    }

    /// page is the chosen page: its picture and template, and what the template shows.
    fn page<'a>(&'a self, d: &'a Data) -> Element<'a, Msg> {
        let n = self.page;
        let templates = d.templates.iter().map(|t| Choice {
            value: t.name.clone(),
            label: t.label.clone(),
        });
        let left = column![
            text(format!("Page {n}")).size(14),
            self.shown(d, n, 2.0),
            self.choose(n, "template", templates.collect()),
            self.switch(n, "normal", "Show in normal operation", true),
            self.switch(n, "standby", "Show in standby", true),
        ]
        .spacing(12)
        .width(256);

        let Some(t) = self.template(d, n) else {
            return left.into();
        };
        let values = t.texts.max(t.icons).max(t.sources);
        if values == 0 {
            return row![left, note("This template has nothing to set.")]
                .spacing(24)
                .into();
        }
        let mut right = Column::new().spacing(12).width(Fill);
        for i in 1..=values {
            if i > 1 {
                right = right.push(rule::horizontal(1));
            }
            right = right.push(self.one_value(d, t, n, i, values));
        }
        row![left, right].spacing(24).into()
    }

    /// one_value is the text, icon and data source with one number, as far as the template has them.
    fn one_value<'a>(
        &'a self,
        d: &'a Data,
        t: &'a Template,
        n: usize,
        i: usize,
        of: usize,
    ) -> Element<'a, Msg> {
        let none = || Choice {
            value: "none".into(),
            label: "None".into(),
        };
        let mut c = Column::new().spacing(8).width(Fill);
        if i <= t.texts {
            c = c.push(line("Text", self.text_row(d, n, i, none())));
        }
        if i <= t.icons {
            let name = format!("icon{i}");
            let icons = d.icons.iter().map(|c| Choice {
                value: c.name.clone(),
                label: spoken(&c.name),
            });
            let list = self.choose(n, &name, icons.chain([none()]).collect());
            let now = self.value(n, &name);
            let shown: Element<Msg> = match d.icons.iter().find(|c| c.name == now) {
                Some(c) => canvases::picture(c, 1.0, false),
                None => space().width(23).into(),
            };
            c = c.push(line("Icon", row![list, shown].spacing(10).align_y(Center)));
        }
        if i <= t.sources {
            let sources = d.sources.iter().map(|s| Choice {
                value: s.clone(),
                label: spoken(s),
            });
            let list = self.choose(n, &format!("source{i}"), sources.chain([none()]).collect());
            let places = [
                ("0", "Whole numbers"),
                ("1", "1 decimal"),
                ("2", "2 decimals"),
            ];
            let places = places.map(|(value, label)| Choice {
                value: value.into(),
                label: label.into(),
            });
            let decimals = self.choose(n, &format!("decimals{i}"), places.to_vec());
            c = c.push(line(
                "Data source",
                row![
                    container(list).width(FillPortion(3)),
                    container(decimals).width(FillPortion(2))
                ]
                .spacing(8),
            ));
            if t.limits {
                c = c.push(line("", self.limits(n, i)));
            }
        }
        if of == 1 {
            return c.into();
        }
        row![text(i.to_string()).size(14).width(16), c]
            .spacing(8)
            .into()
    }

    /// text_row chooses a text and renames it: the LEAKSHIELD has 40, shared by all pages.
    fn text_row<'a>(
        &'a self,
        d: &'a Data,
        page: usize,
        i: usize,
        none: Choice,
    ) -> Element<'a, Msg> {
        let name = format!("text{i}");
        let now = self.value(page, &name);
        if let Some((_, typed)) = self.renaming.as_ref().filter(|r| r.0 == now) {
            let problem = name_problem(typed);
            let ready = problem.is_none().then_some(Msg::SaveName);
            let input = text_input("", typed)
                .on_input(Msg::Typed)
                .on_submit_maybe(ready.clone());
            let mut c = column![
                row![
                    input,
                    button("Save").on_press_maybe(ready),
                    button("Cancel")
                        .style(button::secondary)
                        .on_press(Msg::Rename(None)),
                ]
                .spacing(8)
                .align_y(Center),
            ]
            .spacing(6);
            c = c.push(match problem {
                Some(p) => text(p).style(parts::error),
                None => note("Changes this text on every page that shows it."),
            });
            return c.into();
        }
        let texts = d.texts.iter().map(|t| {
            let usual = spoken(&t.name);
            // Two of them read "Sensor" and a renamed one can read like another.
            let same = d.texts.iter().filter(|o| o.text == t.text).count() > 1;
            Choice {
                value: t.name.clone(),
                label: if same {
                    format!("{} ({usual})", t.text)
                } else {
                    t.text.clone()
                },
            }
        });
        let list = self.choose(page, &name, texts.chain([none]).collect());
        let known = d.texts.iter().any(|t| t.name == now);
        let rename = button("Rename")
            .style(button::secondary)
            .on_press_maybe(known.then(|| Msg::Rename(Some(now.to_string()))));
        row![list, rename].spacing(8).align_y(Center).into()
    }
}

/// name_problem says why a text can't be renamed to this (LSTextMax and lsPutText in the plugin).
fn name_problem(t: &str) -> Option<&'static str> {
    if t.is_empty() || t.len() > 23 {
        Some("1 to 23 characters")
    } else if !t.bytes().all(|c| (b' '..=b'~').contains(&c)) {
        Some("Only plain English letters, digits and signs")
    } else {
        None
    }
}

/// line is a setting's name with its control, the controls in line below each other.
fn line<'a>(
    name: impl text::IntoFragment<'a>,
    control: impl Into<Element<'a, Msg>>,
) -> Element<'a, Msg> {
    row![text(name).width(140), container(control).width(Fill)]
        .spacing(8)
        .align_y(Center)
        .into()
}

#[cfg(test)]
mod tests {
    use super::*;

    fn data(json: &str) -> Data {
        serde_json::from_str(json).unwrap()
    }
    fn answer(rotate: &str, time: &str) -> Data {
        data(&format!(
            r#"{{"settings":[{{"name":"rotate","value":"{rotate}","choices":["on","off"]}},{{"name":"page-time","value":"{time}"}}],
            "pages":[{{"template":"chart","source1":"flow"}},{{"template":"logo"}}],"sources":["flow"]}}"#
        ))
    }
    fn ls() -> Display {
        let mut d = Display::new(true);
        assert_eq!(d.open(false), [Do::Read]);
        assert!(d.open(false).is_empty(), "read twice at once");
        let mut first = answer("off", "10 s");
        first.texts.push(Label {
            name: "flow".into(),
            text: "Water".into(),
        });
        assert_eq!(d.update(Msg::Read(Ok(first))), [Do::Look(0)]);
        d
    }
    fn set(d: &mut Display, page: usize, name: &str, v: &str) -> u64 {
        d.update(Msg::Set(page, name.into(), v.into()));
        d.turn
    }

    #[test]
    fn sends_after_the_last_change_a_page_at_a_time() {
        let mut d = ls();
        let early = set(&mut d, 0, "rotate", "on");
        set(&mut d, 1, "decimals1", "2");
        let last = set(&mut d, 1, "source1", "pressure");
        assert!(d.update(Msg::Due(early)).is_empty());
        assert_eq!(
            d.update(Msg::Due(last)),
            [Do::Send(0, vec!["rotate=on".into()])]
        );
        assert_eq!(d.value(0, "rotate"), "on", "shown while it's sent");
        let then = d.update(Msg::Sent(Ok(answer("on", "10 s"))));
        assert_eq!(
            then,
            [Do::Send(
                1,
                vec!["source1=pressure".into(), "decimals1=2".into()]
            )]
        );
        d.update(Msg::Screen(Err("busy".into())));
        let done = d.update(Msg::Sent(Ok(answer("on", "10 s"))));
        assert_eq!(done[1], Do::Look(1));
        assert!(!d.waiting());
        assert_eq!(
            d.text_of("flow"),
            "Water",
            "an answer without texts keeps them"
        );
    }

    #[test]
    fn a_failed_change_is_tried_again() {
        let mut d = ls();
        let t = set(&mut d, 0, "rotate", "on");
        d.update(Msg::Due(t));
        assert!(matches!(
            d.update(Msg::Sent(Err("off the bus".into())))[..],
            [Do::Fail(_)]
        ));
        assert!(d.waiting());
        assert_eq!(d.send(), [Do::Send(0, vec!["rotate=on".into()])]);
    }

    #[test]
    fn a_bad_time_is_not_sent() {
        let mut d = ls();
        for bad in ["", "2", "30", "x"] {
            let t = set(&mut d, 0, "page-time", bad);
            assert_eq!(d.update(Msg::Due(t)), [Do::Say(String::new())], "{bad}");
            assert!(!d.waiting());
        }
        let t = set(&mut d, 0, "page-time", "10");
        assert_eq!(d.update(Msg::Due(t)), [Do::Say(String::new())], "as it was");
        let t = set(&mut d, 0, "page-time", "12.5");
        assert_eq!(
            d.update(Msg::Due(t)),
            [Do::Send(0, vec!["page-time=12.5".into()])]
        );
    }

    #[test]
    fn no_automatic_page_change_and_the_ends_of_a_bar() {
        let mut d = ls();
        set(&mut d, 0, "page-time", "off");
        assert_eq!(d.send(), [Do::Send(0, vec!["page-time=off".into()])]);
        let mut d = ls();
        set(&mut d, 1, "max1", "-5");
        assert!(d.send().is_empty());
        set(&mut d, 1, "max1", "3000");
        assert_eq!(d.send(), [Do::Send(1, vec!["max1=3000".into()])]);
    }

    #[test]
    fn reads_every_picture_and_ends_on_the_chosen_page() {
        let seen = |page| {
            Msg::Screen(Ok(Screen {
                page,
                picture: Picture::default(),
            }))
        };
        let mut d = ls();
        d.update(seen(2));
        d.update(Msg::Page(1));
        d.update(seen(1));
        assert_eq!(d.update(Msg::Pictures), [Do::Look(2)]);
        assert!(d.look(0).is_empty(), "not in between");
        assert_eq!(d.update(seen(2)), [Do::Pause]);
        assert!(d.look(0).is_empty(), "nor in the pause");
        assert_eq!(d.update(Msg::NextPicture), [Do::Look(1)]);
        assert!(d.update(seen(1)).is_empty());
        assert_eq!(d.pictures.len(), 2);
        // A LEAKSHIELD that doesn't answer isn't asked for the rest.
        d.update(Msg::Pictures);
        assert!(d.update(Msg::Screen(Err("busy".into()))).is_empty());
        assert!(d.update(Msg::NextPicture).is_empty());
    }

    #[test]
    fn renames_a_text() {
        let mut d = ls();
        let mut to = |name: &str| {
            d.update(Msg::Rename(Some("flow".into())));
            d.update(Msg::Typed(name.into()));
            d.update(Msg::SaveName)
        };
        for bad in ["", "Durchfluß", "123456789012345678901234", "Water"] {
            assert!(to(bad).is_empty(), "{bad}");
        }
        assert_eq!(to("Flow 1"), [Do::Name("flow".into(), "Flow 1".into())]);
    }

    #[test]
    fn changes_an_icon() {
        let mut d = ls();
        let open = |n: &str| Msg::Draw(pictures::Msg::Open(Some(n.into())));
        d.update(open("fan"));
        assert!(d.editor.is_none(), "not there");
        let with_icon = || {
            let mut a = answer("off", "10 s");
            a.icons = vec![Picture {
                name: "fan".into(),
                ..Picture::from_lit(2, 1, &[false, false])
            }];
            a.texts.push(Label {
                name: "flow".into(),
                text: "Flow".into(),
            });
            a
        };
        d.update(Msg::Read(Ok(with_icon())));
        d.update(open("fan"));
        d.update(Msg::Draw(pictures::Msg::Paint(vec![(0, 0)], true)));
        let save = || Msg::Draw(pictures::Msg::Save);
        let sent = [Do::Picture("fan".into(), "80".into())];
        assert_eq!(d.update(save()), sent);
        d.update(Msg::Drawn(Err("off the bus".into())));
        assert_eq!(d.update(save()), sent, "can be tried again");
        d.update(Msg::Drawn(Ok(with_icon())));
        assert!(d.editor.is_none());
        // An answer to a change of a page comes without the pictures.
        d.update(Msg::Sent(Ok(answer("on", "10 s"))));
        assert_eq!(d.data.as_ref().unwrap().icons.len(), 1);
    }

    #[test]
    fn a_page_shows_the_readings_in_its_units() {
        let mut d = Display::new(false);
        d.data = Some(data(
            r#"{"settings":[{"name":"flow-unit","value":"liters"},{"name":"temperature-unit","value":"f"},
            {"name":"chart2-source","value":"water-temp"}]}"#,
        ));
        let readings: Readings =
            serde_json::from_str(r#"{"flow":{"value":39},"water":{"value":25}}"#).unwrap();
        let of = |a: &str, b: &str| [a.to_string(), b.to_string()];
        assert_eq!(
            d.sketch("water-temp-flow", &readings),
            Sketch::Values(of("Water", "Flow"), of("77.0 °F", "39 l/h"))
        );
        set(&mut d, 0, "flow-unit", "gallons-us");
        assert_eq!(
            d.sketch("pump-speed-flow", &readings),
            Sketch::Values(of("Pump", "Flow"), of("– rpm", "10.3 gal/h"))
        );
        assert_eq!(
            d.sketch("chart2", &readings),
            Sketch::Chart("Water temperature".into())
        );
        let electrical: Readings = serde_json::from_str(
            r#"{"pumpwatts":{"value":3.1},"fanwatts":{"value":0},"fanvolts":{"value":12},"pumpamps":{"value":258}}"#,
        )
        .unwrap();
        assert_eq!(
            d.sketch("pump-fan-power", &electrical),
            Sketch::Values(of("Pump", "Fan"), of("3.1 W", "0.0 W"))
        );
        let Sketch::Rows(rows) = d.sketch("pump-summary", &electrical) else {
            panic!("no table");
        };
        assert_eq!(rows[1].1, "258 mA");
        for (page, _) in D5_PAGES {
            let chart = matches!(d.sketch(page, &readings), Sketch::Chart(_));
            assert_eq!(chart, page.starts_with("chart"), "{page}");
        }
    }

    #[test]
    fn values_read_well() {
        for (v, want) in [
            ("fill-level", "Fill level"),
            ("water-temp", "Water temperature"),
            ("sensor-12", "Sensor 12"),
            ("cpu", "CPU"),
        ] {
            assert_eq!(spoken(v), want);
        }
    }
}
