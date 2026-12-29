//! What the lighting panels of all devices share: their messages, the boxes to type in, the
//! header with the mode, the color section and the mode list's tiles.
use crate::canvases::{self, WheelMsg};
use crate::color::{self, Hsv, Rgb};
use crate::plugin::{Edits, Mode, State};
use iced::widget::{
    Column, Row, button, column, container, pick_list, row, slider, space, svg, text, text_input,
    toggler, tooltip,
};
use iced::{Center, Color, Element, Fill, Font, Theme, border, font};
use serde_json::Value;
use std::fmt;

pub const LEDS: usize = 30;

/// The box being typed in and what's typed.
pub type Draft<'a> = Option<(Field, &'a str)>;

/// A box to type in. The text typed is kept while the box has the focus, so it isn't rewritten
/// under the cursor.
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
    /// "Control ... by data source" (first or second): the reading at 0 % and at 100 %.
    From(usize),
    To(usize),
    /// The ranges' bar: its ends and the limits between the ranges.
    BarLow,
    BarHigh,
    Limit(usize),
}

impl Field {
    pub fn id(self) -> iced::widget::Id {
        iced::widget::Id::from(format!("box-{self:?}"))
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
    // The effects of the D5 Next (rgbpx.rs), by the keys the plugin gives their settings:
    Value(String, i32),
    Switch(String, bool),
    Reverse(bool),
    AddColor,
    /// Removes the selected color of a list, or the last range.
    RemoveColor,
    Limit(usize, f64),
    Attenuation,
    Rising(i32),
    Falling(i32),
    /// Opens the list of data sources (the window shows it).
    PickSource,
    Source(String),
    By(usize, bool),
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

/// Another output of the device, in the list to copy from.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Name(pub usize, pub &'static str);
impl fmt::Display for Name {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str(self.1)
    }
}

/// tuning is a load mode's threshold or smoothing as set, or its default.
pub fn tuning(st: &State, mode: &str, name: &str) -> f64 {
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
pub fn one_decimal(v: f64) -> String {
    ((v * 10.0).round() / 10.0).to_string()
}

pub fn put(edits: &mut Edits, path: &[&str], v: Value) {
    edits.insert(path.iter().map(|s| s.to_string()).collect(), v);
}

pub fn note<'a>(s: impl text::IntoFragment<'a>) -> iced::widget::Text<'a> {
    text(s).style(faint)
}

/// Text about something wrong, in a red that can be read on the theme's background.
pub fn error(t: &Theme) -> text::Style {
    let red = if t.extended_palette().is_dark {
        Color::from_rgb8(0xe8, 0x7a, 0x72)
    } else {
        Color::from_rgb8(0xb0, 0x2a, 0x24)
    };
    text::Style { color: Some(red) }
}

/// Text that explains, less strong than the rest.
pub fn faint(t: &Theme) -> text::Style {
    text::Style {
        color: Some(t.palette().text.scale_alpha(0.72)),
    }
}

pub fn boxed<'a, M: 'a>(content: impl Into<Element<'a, M>>) -> Element<'a, M> {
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
pub fn chip<'a>(c: Rgb, size: f32) -> Element<'a, Msg> {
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
pub fn setting<'a>(name: &'a str, control: impl Into<Element<'a, Msg>>) -> Element<'a, Msg> {
    row![
        text(name).width(iced::FillPortion(4)),
        container(control).width(iced::FillPortion(5))
    ]
    .spacing(12)
    .align_y(Center)
    .into()
}

/// A box to type a value in, with - and + where that helps.
pub fn field<'a>(
    draft: Draft,
    field: Field,
    value: String,
    unit: &'a str,
    step: Option<f64>,
    enabled: bool,
) -> Element<'a, Msg> {
    let shown = match draft {
        Some((f, typed)) if f == field => typed.to_string(),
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

/// An output's mode at the top of its tab.
pub struct Header<'a> {
    pub label: &'a str,
    pub leds: Vec<Rgb>,
    pub own: bool,
    /// The output to copy from, and the ones there are.
    pub copy: Option<Name>,
    pub others: Vec<Name>,
    /// CoolerControl's mode for the output, if known, and its colors.
    pub coolercontrol: Option<(String, Vec<Rgb>)>,
}

pub fn header(h: Header) -> Element<Msg> {
    let mut top = row![
        text(h.label).size(17),
        icon_button(LED_RING, "Select LED mode", Msg::PickMode),
        space().width(Fill),
    ]
    .spacing(8)
    .align_y(Center);
    if h.copy.is_some() {
        top = top
            .push(note("Copy settings from"))
            .push(pick_list(h.others, h.copy, Msg::CopyFrom))
            .push(button("Copy").style(button::secondary).on_press(Msg::Copy));
    }
    let mut c = column![
        top,
        canvases::leds(h.leds, 12.0, 3.0),
        toggler(h.own)
            .label("Set mode and colors here (CoolerControl's lighting setting is ignored)")
            .on_toggle(Msg::Own),
    ]
    .spacing(12);
    if !h.own {
        c = c.push(note(
            "Mode and colors follow CoolerControl. Choosing a mode here sets them here.",
        ));
    } else if let Some((label, colors)) = h.coolercontrol {
        let mut line = row![note(format!("CoolerControl's setting (ignored): {label}"))]
            .spacing(6)
            .align_y(Center);
        for color in colors {
            line = line.push(chip(color, 12.0));
        }
        c = c.push(line);
    }
    c.into()
}

/// coolercontrol is what the header says of an output's setting in CoolerControl.
pub fn coolercontrol(st: &State, key: &str) -> Option<(String, Vec<Rgb>)> {
    let cc = st.coolercontrol.get(key).filter(|cc| !cc.mode.is_empty())?;
    let out = st.output(key)?;
    let mode = out
        .modes
        .iter()
        .chain(&out.unavailable)
        .find(|m| m.name == cc.mode);
    let label = mode.map_or(&cc.mode, |m| &m.label).clone();
    let colors = cc.colors.iter().filter_map(|c| Rgb::parse(c)).collect();
    Some((label, colors))
}

/// The color section: boxes, wheel, palette and brightness for the selected color.
pub struct Colors {
    /// On the wheel.
    pub shown: Vec<Rgb>,
    pub selected: usize,
    /// Buttons to select one of the shown colors, or else the name of the one being edited.
    pub names: Vec<String>,
    pub editing: Option<String>,
    pub color: Rgb,
    pub hsv: Hsv,
    /// The blend between two colors goes up the hues (the Farbwerk).
    pub hue_up: bool,
    pub on: bool,
}

pub fn color_section<'a>(draft: Draft, c: Colors) -> Element<'a, Msg> {
    let on = c.on;
    let mut fields = Column::new().spacing(8).width(160);
    for (i, name) in c.names.into_iter().enumerate() {
        fields = fields.push(color_button(c.shown[i], name, i == c.selected, on, i).width(Fill));
    }
    if let Some(name) = c.editing {
        fields = fields.push(
            row![chip(c.color, 14.0), text(name)]
                .spacing(8)
                .align_y(Center),
        );
    }
    let line = |name: &'static str, b| row![text(name).width(14), b].spacing(8).align_y(Center);
    for (i, name) in ["R", "G", "B"].into_iter().enumerate() {
        let v = one_decimal(f64::from(c.color.0[i]) / 2.55);
        fields = fields.push(line(
            name,
            field(draft, Field::Channel(i), v, "%", None, on),
        ));
    }
    let hex = c.color.hex()[1..].to_uppercase();
    fields = fields.push(line("#", field(draft, Field::Hex, hex, "", None, on)));
    let send: Option<fn(WheelMsg) -> Msg> = if on { Some(Msg::Wheel) } else { None };
    let chips: Vec<Rgb> = color::palette().collect();
    let palette = Column::with_children(chips.chunks(2).map(|pair| {
        Row::with_children(pair.iter().map(|&c| {
            button(space())
                .width(16)
                .height(16)
                .padding(0)
                .style(move |t: &Theme, _| button::Style {
                    background: Some(c.color().scale_alpha(if on { 1.0 } else { 0.35 }).into()),
                    border: border::width(1).color(t.extended_palette().background.strong.color),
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
    let percent = one_decimal(f64::from(c.hsv.v) * 100.0);
    column![
        row![
            fields,
            canvases::wheel(c.shown, c.selected, c.hsv, c.hue_up, send),
            palette
        ]
        .spacing(12),
        row![
            text("Brightness"),
            field(draft, Field::Brightness, percent, "%", None, on),
            canvases::brightness(c.hsv, bright),
        ]
        .spacing(10)
        .align_y(Center),
    ]
    .spacing(10)
    .width(510)
    .into()
}

/// A color with its name (or none), to select it for the color section.
pub fn color_button<'a>(
    color: Rgb,
    name: String,
    chosen: bool,
    on: bool,
    i: usize,
) -> iced::widget::Button<'a, Msg> {
    let mut r = row![chip(color, 14.0)].spacing(8).align_y(Center);
    if !name.is_empty() {
        r = r.push(text(name));
    }
    button(r)
        .padding([5, 8])
        .style(move |t: &Theme, status| choice_style(t, status, chosen))
        .on_press_maybe(on.then_some(Msg::Select(i)))
}

/// recolor is the selected color after a message of the color section: with the hue and
/// saturation it was given, which black, gray and white would lose.
pub fn recolor(was: Hsv, msg: &Msg) -> Option<(Hsv, Rgb)> {
    // Picked while black: at full brightness, or nothing would change.
    let full = |x: f32| if x > 0.0 { x } else { 1.0 };
    let hsv = match *msg {
        Msg::Wheel(WheelMsg::Pick(h, s)) => Hsv {
            h,
            s,
            v: full(was.v),
        },
        Msg::Wheel(WheelMsg::Hue(_, h)) => Hsv {
            h,
            s: full(was.s),
            v: full(was.v),
        },
        Msg::Bright(v) => Hsv { v, ..was },
        Msg::Color(c) => {
            let mut hsv = c.hsv();
            if hsv.s == 0.0 {
                hsv.h = was.h;
            }
            return Some((hsv, c));
        }
        _ => return None,
    };
    Some((hsv, hsv.rgb()))
}

/// retyped is the color after a value typed in one of the color section's boxes.
pub fn retyped(c: Rgb, field: Field, v: f64) -> Option<Msg> {
    let v = v.clamp(0.0, 100.0) / 100.0;
    match field {
        Field::Channel(i) => {
            let mut c = c;
            c.0[i] = (v * 255.0).round() as u8;
            Some(Msg::Color(c))
        }
        Field::Brightness => Some(Msg::Bright(v as f32)),
        _ => None,
    }
}

/// number reads a typed number, with either decimal sign.
pub fn number(text: &str) -> Option<f64> {
    let v: f64 = text.trim().replace(',', ".").parse().ok()?;
    v.is_finite().then_some(v)
}

/// load_tuning is a load mode's threshold and smoothing.
pub fn load_tuning<'a>(draft: Draft, st: &State, mode: &str) -> Element<'a, Msg> {
    let what = if mode == "sysload" {
        "Busy when the CPU load is at least"
    } else {
        "Busy when the GPU load is at least"
    };
    let shown = |name| one_decimal(tuning(st, mode, name));
    let threshold = field(
        draft,
        Field::Threshold,
        shown("threshold"),
        "%",
        Some(5.0),
        true,
    );
    let smoothing = field(
        draft,
        Field::Smoothing,
        shown("smoothing"),
        "s",
        Some(1.0),
        true,
    );
    column![
        setting(what, threshold),
        setting("averaged over", smoothing),
        note(
            "Shared by every output in this mode. A longer average keeps a short spike from \
             switching the colors.",
        ),
    ]
    .spacing(12)
    .into()
}

/// save_tuning puts a typed threshold or smoothing into the edits; false for another box.
pub fn save_tuning(mode: &str, field: Field, v: f64, edits: &mut Edits) -> bool {
    let (name, lo, hi) = match field {
        Field::Threshold => ("threshold", 1.0, 100.0),
        Field::Smoothing => ("smoothing", 0.0, 300.0),
        _ => return false,
    };
    let v = v.clamp(lo, hi).round() as i64;
    put(edits, &["load", mode, name], Value::from(v));
    true
}

/// A mode in the mode list. available: it can be chosen.
pub fn mode_tile<'a>(
    m: &'a Mode,
    leds: Vec<Rgb>,
    desc: String,
    chosen: bool,
    available: bool,
) -> Element<'a, Msg> {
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
    button(body)
        .width(Fill)
        .padding([8, 10])
        .style(move |t: &Theme, status| button::Style {
            text_color: t
                .palette()
                .text
                .scale_alpha(if available { 1.0 } else { 0.5 }),
            ..choice_style(t, status, chosen)
        })
        .on_press_maybe(available.then(|| Msg::Mode(m.name.clone())))
        .into()
}

/// how_far is about where the mode is in the list (0-1), to scroll there.
pub fn how_far(modes: &[Mode], name: &str) -> f32 {
    let i = modes.iter().position(|m| m.name == name).unwrap_or(0);
    i as f32 / modes.len().saturating_sub(1).max(1) as f32
}

/// A slider for one of aquasuite's 1-20 settings.
pub fn steps<'a>(v: Option<i64>, send: fn(i32) -> Msg) -> Element<'a, Msg> {
    let label = v.map_or("Unknown".to_string(), |v| v.to_string());
    row![
        slider(1..=20, v.unwrap_or(1) as i32, send),
        text(label).width(if v.is_some() { 24 } else { 64 })
    ]
    .spacing(10)
    .align_y(Center)
    .into()
}

pub const CLOSE: &[u8] = include_bytes!("../icons/close.svg");
pub const CHEVRON_RIGHT: &[u8] = include_bytes!("../icons/chevron-right.svg");
pub const CHEVRON_DOWN: &[u8] = include_bytes!("../icons/chevron-down.svg");
/// The button that opens a mode list.
pub const LED_RING: &[u8] = include_bytes!("../icons/led-ring.svg");

/// What a button does, shown under the mouse.
pub fn hint<'a, M: 'a>(what: &'a str) -> Element<'a, M> {
    container(text(what))
        .padding([4, 8])
        .style(container::bordered_box)
        .into()
}

/// An icon to press, with what it does shown under the mouse.
pub fn icon_button<'a, M: Clone + 'a>(
    file: &'static [u8],
    what: &'a str,
    press: M,
) -> Element<'a, M> {
    tooltip(
        button(icon(file, 20.0))
            .padding(4)
            .style(icon_style)
            .on_press(press),
        hint(what),
        tooltip::Position::Bottom,
    )
    .into()
}

pub fn icon<'a, M: 'a>(file: &'static [u8], size: f32) -> Element<'a, M> {
    svg(svg::Handle::from_memory(file))
        .width(size)
        .height(size)
        .style(|t: &Theme, _| svg::Style {
            color: Some(t.palette().text),
        })
        .into()
}

/// An icon without a frame, until the mouse is on it.
pub fn icon_style(t: &Theme, status: button::Status) -> button::Style {
    let hover = matches!(status, button::Status::Hovered | button::Status::Pressed);
    button::Style {
        background: hover.then(|| t.extended_palette().background.strong.color.into()),
        text_color: t.palette().text,
        border: border::rounded(4),
        ..button::Style::default()
    }
}

pub fn choice_style(t: &Theme, status: button::Status, chosen: bool) -> button::Style {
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

pub const BOLD: Font = Font {
    weight: font::Weight::Bold,
    ..Font::DEFAULT
};
