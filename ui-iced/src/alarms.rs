//! The LEAKSHIELD's Alarms tab, as on the plugin page. The alarms protect the computer, so nothing
//! here is written on its own: Apply sends the changes, and the plugin has the desktop ask for a
//! password before it makes them (any program could use the settings socket).
use crate::parts::{self, BOLD, boxed, note};
use crate::plugin::LsStatus;
use iced::widget::{
    Column, button, checkbox, column, pick_list, row, space, text, text_input, toggler,
};
use iced::{Center, Element, Fill, Theme};
use serde::Deserialize;
use std::collections::BTreeMap;
use std::fmt;

/// An alarm setting as the LEAKSHIELD has it (pageAlarm in the plugin).
#[derive(Debug, Clone, Deserialize)]
pub struct Item {
    name: String,
    /// "switch", "number" or "action".
    kind: String,
    /// "on", "149 ml/h", "power-short", "shortcut:win+l", ...
    value: String,
    #[serde(default)]
    min: i64,
    #[serde(default)]
    max: i64,
    #[serde(default)]
    unit: String,
}

type Rows = &'static [(&'static str, &'static str)];
struct Group {
    title: &'static str,
    note: &'static str,
    /// The switch the group's other settings count for.
    of: Option<&'static str>,
    rows: Rows,
}

const LEAK: Group = Group {
    title: "Leak warning",
    note: "Starts when the leak rate or the time the pump runs in a day goes above its limit.",
    of: Some("leak"),
    rows: &[
        ("leak", "Leak warning"),
        ("leak-rate", "Leak rate above"),
        ("leak-pump-time", "Daily pump time above"),
        ("leak-action", "Action"),
        ("leak-buzzer", "Buzzer"),
    ],
};
const LEAK_ALARMS: Group = Group {
    title: "Leak alarms",
    note: "These are always on and have no limits to set: the LEAKSHIELD decides when they start.",
    of: None,
    rows: &[
        ("alarm1-action", "Alarm 1 (minor leaks)"),
        ("alarm2-action", "Alarm 2 (large leaks)"),
    ],
};
const FILL_WARNING: Group = Group {
    title: "Fill level warning",
    note: "",
    of: Some("fill-warning"),
    rows: &[
        ("fill-warning", "Fill level warning"),
        ("fill-warning-level", "Below"),
        ("fill-warning-action", "Action"),
        ("fill-warning-buzzer", "Buzzer"),
    ],
};
const FILL_ALARM: Group = Group {
    title: "Fill level alarm",
    note: "",
    of: Some("fill-alarm"),
    rows: &[
        ("fill-alarm", "Fill level alarm"),
        ("fill-alarm-level", "Below"),
        ("fill-alarm-action", "Action"),
        ("fill-alarm-buzzer", "Buzzer"),
    ],
};
const SYSTEM: Group = Group {
    title: "System and buzzer",
    note: "",
    of: None,
    rows: &[
        ("system-action", "System alarms: action"),
        ("buzzer", "Alarm buzzer (all alarms)"),
        ("buzzer-until-confirmed", "Buzzer until confirmed"),
        ("standby-actions", "Alarm actions in standby"),
    ],
};
const GROUPS: [&Group; 5] = [&LEAK, &LEAK_ALARMS, &FILL_WARNING, &FILL_ALARM, &SYSTEM];

#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Action(&'static str, &'static str);
impl fmt::Display for Action {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str(self.1)
    }
}
const ACTIONS: [Action; 4] = [
    Action("none", "None"),
    Action("power-short", "Press the power switch (short)"),
    Action("power-long", "Press the power switch (long)"),
    Action("shortcut", "Keyboard shortcut"),
];
/// In the order the plugin writes them.
const MODIFIERS: [(&str, &str); 4] = [
    ("win", "Win"),
    ("alt", "Alt"),
    ("shift", "Shift"),
    ("ctrl", "Ctrl"),
];

/// A key for a shortcut, by the plugin's name for it.
#[derive(Debug, Clone, PartialEq)]
pub struct Key(String);
impl fmt::Display for Key {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str(&self.0.to_uppercase())
    }
}
fn keys() -> Vec<Key> {
    let letters = ('a'..='z').chain('1'..='9').chain(['0']);
    letters
        .map(|c| Key(c.to_string()))
        .chain((1..=12).map(|n| Key(format!("f{n}"))))
        .collect()
}

/// shortcut takes "shortcut:win+l" apart: its modifiers and its key.
fn shortcut(value: &str) -> Option<(Vec<&str>, &str)> {
    let mut parts: Vec<&str> = value.strip_prefix("shortcut:")?.split('+').collect();
    let key = parts.pop().unwrap_or_default();
    Some((parts, key))
}

/// spoken is a value as the lists here show it.
fn spoken(value: &str) -> String {
    if let Some((mods, key)) = shortcut(value) {
        let mut all: Vec<String> = MODIFIERS
            .iter()
            .filter(|m| mods.contains(&m.0))
            .map(|m| m.1.to_string())
            .collect();
        all.push(key.to_uppercase());
        return format!("keyboard shortcut {}", all.join("+"));
    }
    ACTIONS.iter().find(|a| a.0 == value).map_or_else(
        || value.to_string(),
        |a| {
            let mut s = a.1.to_string();
            s[..1].make_ascii_lowercase();
            s
        },
    )
}

/// title names a setting on its own, with the alarm it belongs to.
fn title(name: &str) -> String {
    for g in GROUPS {
        if let Some((n, label)) = g.rows.iter().find(|r| r.0 == name) {
            return match g.of {
                Some(of) if of != *n => format!("{}: {}", g.title, label.to_lowercase()),
                _ if g.title == LEAK_ALARMS.title => format!("Leak {}", label.to_lowercase()),
                _ => label.to_string(),
            };
        }
    }
    name.to_string()
}

#[derive(Debug, Clone)]
pub enum Msg {
    Refresh,
    Set(&'static str, String),
    Modifier(&'static str, &'static str, bool),
    Discard,
    Apply,
    Read(Result<Vec<Item>, String>),
    Applied(Result<Vec<Item>, String>),
}

/// What the window does after a message.
pub enum Then {
    Nothing,
    Read,
    /// Sends "name=value" changes; the answer comes once the password was given or not.
    Apply(Vec<String>),
}

#[derive(Default)]
pub struct Alarms {
    list: Option<Vec<Item>>,
    /// Changed here and not applied, by name. Numbers are as typed.
    edits: BTreeMap<&'static str, String>,
    reading: bool,
    applying: bool,
    message: String,
    error: bool,
}

impl Alarms {
    fn item(&self, name: &str) -> Option<&Item> {
        self.list.as_ref()?.iter().find(|i| i.name == name)
    }

    /// value is a setting as it's shown: changed here, or as the LEAKSHIELD has it.
    fn value(&self, name: &str) -> &str {
        self.edits
            .get(name)
            .map(String::as_str)
            .or_else(|| self.item(name).map(|i| i.value.as_str()))
            .unwrap_or_default()
    }

    /// new is what a setting would be written as; Err: it can't be.
    fn new_value(&self, i: &Item) -> Result<String, String> {
        let v = self.value(&i.name);
        if i.kind != "number" || !self.edits.contains_key(i.name.as_str()) {
            return Ok(v.to_string());
        }
        match v.trim().parse::<i64>() {
            Ok(n) if (i.min..=i.max).contains(&n) => Ok(format!("{n} {}", i.unit)),
            _ => Err(format!(
                "{}: a whole number from {} to {} {}",
                title(&i.name),
                i.min,
                i.max,
                i.unit
            )),
        }
    }

    /// changes are the settings that would become something else, as (name, was, new); Err: one
    /// can't be written.
    fn changes(&self) -> Result<Vec<(&Item, String)>, String> {
        let mut out = vec![];
        for i in self.list.iter().flatten() {
            let new = self.new_value(i)?;
            if new != i.value {
                out.push((i, new));
            }
        }
        Ok(out)
    }

    /// starts_now are the fill level alarms the changes would set off at the level it has now.
    fn starts_now(&self, changes: &[(&Item, String)], now: Option<&LsStatus>) -> Vec<String> {
        let Some(now) = now else { return vec![] };
        let new = |name: &str| {
            self.item(name)
                .and_then(|i| self.new_value(i).ok())
                .unwrap_or_default()
        };
        let mut out = vec![];
        for g in [&FILL_WARNING, &FILL_ALARM] {
            let on = g.of.unwrap_or_default();
            let touched = changes
                .iter()
                .any(|c| g.rows.iter().any(|r| r.0 == c.0.name));
            let level = new(&format!("{on}-level"));
            let level = level.split(' ').next().and_then(|n| n.parse::<f64>().ok());
            if touched && new(on) == "on" && level.is_some_and(|l| l > now.fill) {
                let action = new(&format!("{on}-action"));
                let does = if action == "none" {
                    String::new()
                } else {
                    format!(", with its action: {}", spoken(&action))
                };
                out.push(format!(
                    "⚠ The fill level is {:.1} % now, so the {} starts as soon as this is applied{does}.",
                    now.fill,
                    g.title.to_lowercase()
                ));
            }
        }
        out
    }

    fn say(&mut self, message: impl Into<String>, error: bool) {
        self.message = message.into();
        self.error = error;
    }

    pub fn update(&mut self, m: Msg) -> Then {
        match m {
            // While the password is asked for, the changes stay as they were sent.
            Msg::Set(..) | Msg::Modifier(..) if self.applying => {}
            Msg::Refresh => {
                if !self.reading && !self.applying {
                    self.reading = true;
                    return Then::Read;
                }
            }
            Msg::Set(name, v) => {
                self.edits.insert(name, v);
                self.say("", false);
            }
            Msg::Modifier(name, m, on) => {
                if let Some((mods, key)) = shortcut(self.value(name)) {
                    let mods = MODIFIERS
                        .iter()
                        .map(|x| x.0)
                        .filter(|x| if *x == m { on } else { mods.contains(x) });
                    let all: Vec<&str> = mods.chain([key]).collect();
                    let v = format!("shortcut:{}", all.join("+"));
                    self.edits.insert(name, v);
                }
            }
            Msg::Discard => {
                self.edits.clear();
                self.say("", false);
            }
            Msg::Apply => {
                if self.applying {
                    return Then::Nothing;
                }
                let changes: Vec<String> = match self.changes() {
                    Ok(c) => c.iter().map(|(i, v)| format!("{}={v}", i.name)).collect(),
                    Err(_) => return Then::Nothing, // the view says which one
                };
                if !changes.is_empty() {
                    self.applying = true;
                    self.say(
                        "Enter your password in the dialog the desktop shows…",
                        false,
                    );
                    return Then::Apply(changes);
                }
            }
            Msg::Read(r) => {
                self.reading = false;
                match r {
                    // An edit made meanwhile stays; one that's now as on the device isn't one.
                    Ok(list) => {
                        self.list = Some(list);
                        if self.error {
                            self.say("", false);
                        }
                    }
                    Err(e) => {
                        self.list = None;
                        self.say(e, true);
                    }
                }
            }
            Msg::Applied(r) => {
                self.applying = false;
                match r {
                    Ok(list) => {
                        let sent: Vec<(String, String)> = self
                            .changes()
                            .unwrap_or_default()
                            .into_iter()
                            .map(|(i, v)| (i.name.clone(), v))
                            .collect();
                        self.list = Some(list);
                        self.edits.clear();
                        let kept: Vec<String> = sent
                            .iter()
                            .filter(|(n, v)| self.value(n) != v)
                            .map(|(n, _)| title(n))
                            .collect();
                        if kept.is_empty() {
                            let at = chrono::Local::now().format("%H:%M:%S");
                            self.say(format!("Alarms changed at {at}."), false);
                        } else {
                            let kept = kept.join(", ");
                            self.say(format!("The LEAKSHIELD didn't take: {kept}."), true);
                        }
                    }
                    Err(e) => self.say(format!("Not applied: {e}"), true),
                }
            }
        }
        Then::Nothing
    }

    pub fn view<'a>(&'a self, now: Option<&'a LsStatus>) -> Element<'a, Msg> {
        if self.list.is_none() {
            let what = if self.error {
                text(&self.message).style(parts::error)
            } else {
                note("Reading the alarms…")
            };
            return boxed(
                column![
                    what,
                    button("Try again").on_press_maybe((!self.reading).then_some(Msg::Refresh))
                ]
                .spacing(10),
            );
        }
        let status = match now {
            None => text("The LEAKSHIELD's status isn't known right now."),
            Some(s) if s.active.is_empty() => text("No alarm is active."),
            Some(s) => text(format!("Active now: {}", s.active.join(", "))).style(parts::error),
        };
        let mut status = row![status.font(BOLD), space().width(Fill)].spacing(12);
        if let Some(s) = now {
            status = status.push(text(format!("Fill level {:.1} %", s.fill)));
        }
        let left = column![self.group(&LEAK), self.group(&LEAK_ALARMS)].spacing(12);
        let right = column![self.group(&FILL_WARNING), self.group(&FILL_ALARM)].spacing(12);
        let page = column![
            boxed(status),
            row![left.width(Fill), right.width(Fill)].spacing(12),
            self.group(&SYSTEM),
        ]
        .spacing(12);
        page.push(note(
            "The LEAKSHIELD evaluates these and acts by itself, also with no program running. Check \
             them after changing something, and don't rely on this alone to protect your computer: \
             a real leak can't be tested. CoolerControl can notify you of an alarm: Akvarell's page \
             there says how to set that up.",
        ))
        .into()
    }

    pub fn has_bar(&self) -> bool {
        self.list.is_some()
            && (!self.message.is_empty() || self.changes().map_or(true, |c| !c.is_empty()))
    }

    /// bar lists what isn't applied yet, with the button that applies it. The window keeps it in
    /// sight, under the tab.
    pub fn bar<'a>(&'a self, now: Option<&LsStatus>) -> Option<Element<'a, Msg>> {
        let changes = self.changes();
        let (list, bad) = match &changes {
            Ok(c) => (c.as_slice(), None),
            Err(e) => (&[][..], Some(e.clone())),
        };
        let message = (!self.message.is_empty()).then(|| {
            let style: fn(&Theme) -> text::Style = if self.error {
                parts::error
            } else {
                parts::faint
            };
            text(&self.message).style(style)
        });
        if !self.has_bar() {
            return None;
        }
        if list.is_empty() && bad.is_none() {
            return message.map(boxed);
        }
        let mut c = Column::new()
            .spacing(8)
            .push(text("Not applied yet").font(BOLD));
        for (i, new) in list {
            let was = spoken(&i.value);
            c = c.push(text(format!("{}: {was} → {}", title(&i.name), spoken(new))));
        }
        for s in self.starts_now(list, now) {
            c = c.push(text(s).style(parts::error));
        }
        let ready = bad.is_none() && !self.applying;
        if let Some(e) = bad {
            c = c.push(text(e).style(parts::error));
        } else if !self.applying {
            c = c.push(note(
                "Your desktop asks for your password before anything is changed.",
            ));
        }
        if let Some(m) = message {
            c = c.push(m);
        }
        let buttons = row![
            button("Apply").on_press_maybe(ready.then_some(Msg::Apply)),
            button("Discard")
                .style(button::secondary)
                .on_press_maybe((!self.applying).then_some(Msg::Discard)),
        ]
        .spacing(8);
        Some(boxed(c.push(buttons)))
    }

    fn group<'a>(&'a self, g: &'static Group) -> Element<'a, Msg> {
        let mut c = column![text(g.title).size(14)].spacing(10);
        if !g.note.is_empty() {
            c = c.push(note(g.note));
        }
        // What only counts while its alarm is on is faint without it.
        let off = g.of.is_some_and(|of| self.value(of) != "on");
        for &(name, label) in g.rows {
            if let Some(i) = self.item(name) {
                c = c.push(self.row(i, name, label, off && g.of != Some(name)));
            }
        }
        if g.title == LEAK_ALARMS.title
            && ["alarm1-action", "alarm2-action"]
                .iter()
                .all(|n| self.value(n) == "none")
        {
            c = c.push(
                text("⚠ Neither leak alarm has an action, so a leak doesn't switch the computer off.")
                    .style(parts::error),
            );
        }
        boxed(c)
    }

    fn row<'a>(
        &'a self,
        i: &'a Item,
        name: &'static str,
        label: &'static str,
        off: bool,
    ) -> Element<'a, Msg> {
        let changed = self.new_value(i).as_ref() != Ok(&i.value);
        let style = move |t: &Theme| {
            if changed {
                text::Style {
                    color: Some(t.palette().primary),
                }
            } else if off {
                parts::faint(t)
            } else {
                text::Style::default()
            }
        };
        let free = !self.applying;
        let head = text(label).style(style).width(150);
        let control: Element<Msg> = match i.kind.as_str() {
            "switch" => {
                let on = self.value(name) == "on";
                let to = move |on: bool| Msg::Set(name, if on { "on" } else { "off" }.into());
                return row![
                    toggler(on).on_toggle_maybe(free.then_some(to)),
                    text(label).style(style)
                ]
                .spacing(8)
                .align_y(Center)
                .into();
            }
            "number" => {
                let v = self.value(name);
                let v = v.strip_suffix(i.unit.as_str()).unwrap_or(v).trim_end();
                row![
                    text_input("", v)
                        .width(64)
                        .on_input_maybe(free.then_some(move |s| Msg::Set(name, s))),
                    note(format!("{} ({}–{})", i.unit, i.min, i.max)),
                ]
                .spacing(8)
                .align_y(Center)
                .into()
            }
            _ => self.action(name),
        };
        row![head, control].spacing(8).align_y(Center).into()
    }

    fn action<'a>(&'a self, name: &'static str) -> Element<'a, Msg> {
        let v = self.value(name);
        let keyed = shortcut(v);
        let id = if keyed.is_some() { "shortcut" } else { v };
        let chosen = ACTIONS.iter().find(|a| a.0 == id).copied();
        let free = !self.applying;
        // One this version doesn't know shows as the plugin calls it, until another is chosen.
        let what = pick_list(ACTIONS, chosen, move |a: Action| {
            let v = if a.0 == "shortcut" {
                "shortcut:win+l"
            } else {
                a.0
            };
            Msg::Set(name, v.to_string())
        })
        .placeholder(v)
        .width(Fill);
        let Some((mods, key)) = keyed else {
            return what.into();
        };
        let mut line = row![].spacing(8).align_y(Center);
        for (m, label) in MODIFIERS.iter().rev() {
            line = line.push(
                checkbox(mods.contains(m))
                    .label(*label)
                    .on_toggle_maybe(free.then_some(move |on| Msg::Modifier(name, m, on))),
            );
        }
        let all: Vec<&'static str> = MODIFIERS
            .iter()
            .map(|m| m.0)
            .filter(|m| mods.contains(m))
            .collect();
        let known = keys().into_iter().find(|k| k.0 == key);
        let key = pick_list(keys(), known, move |k: Key| {
            let v: Vec<&str> = all.iter().copied().chain([k.0.as_str()]).collect();
            Msg::Set(name, format!("shortcut:{}", v.join("+")))
        })
        .placeholder(key);
        column![what, line.push(text("+")).push(key)]
            .spacing(6)
            .width(Fill)
            .into()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn item(name: &str, kind: &str, value: &str) -> Item {
        Item {
            name: name.into(),
            kind: kind.into(),
            value: value.into(),
            min: 1,
            max: 95,
            unit: if kind == "number" { "%" } else { "" }.into(),
        }
    }

    fn alarms() -> Alarms {
        let mut a = Alarms::default();
        let list = vec![
            item("alarm1-action", "action", "power-short"),
            item("fill-warning", "switch", "off"),
            item("fill-warning-level", "number", "20 %"),
            item("fill-warning-action", "action", "shortcut:win+l"),
        ];
        a.update(Msg::Read(Ok(list)));
        a
    }

    fn sends(a: &mut Alarms) -> Vec<String> {
        match a.update(Msg::Apply) {
            Then::Apply(c) => c,
            _ => vec![],
        }
    }

    #[test]
    fn sends_only_what_changed() {
        let mut a = alarms();
        a.update(Msg::Set("fill-warning", "on".into()));
        a.update(Msg::Set("fill-warning-level", "20".into())); // typed again, the same
        a.update(Msg::Modifier("fill-warning-action", "ctrl", true));
        assert_eq!(
            sends(&mut a),
            ["fill-warning=on", "fill-warning-action=shortcut:win+ctrl+l"]
        );
        assert!(sends(&mut a).is_empty(), "sent twice");
        // Not approved: the changes stay to try again.
        a.update(Msg::Applied(Err("the password dialog was closed".into())));
        assert!(a.error && a.changes().unwrap().len() == 2);
        a.update(Msg::Discard);
        assert!(sends(&mut a).is_empty());
    }

    #[test]
    fn a_bad_number_is_not_sent() {
        let mut a = alarms();
        for bad in ["", "0", "96", "12.5", "x"] {
            a.update(Msg::Set("fill-warning-level", bad.into()));
            a.update(Msg::Set("fill-warning", "on".into()));
            assert!(a.changes().is_err() && sends(&mut a).is_empty(), "{bad}");
        }
        a.update(Msg::Set("fill-warning-level", " 30 ".into()));
        assert_eq!(
            sends(&mut a),
            ["fill-warning=on", "fill-warning-level=30 %"]
        );
    }

    #[test]
    fn says_what_the_device_did_not_take() {
        let mut a = alarms();
        a.update(Msg::Set("alarm1-action", "none".into()));
        assert_eq!(sends(&mut a), ["alarm1-action=none"]);
        a.update(Msg::Applied(Ok(vec![item(
            "alarm1-action",
            "action",
            "power-short",
        )])));
        assert!(
            a.error && a.message.contains("Leak alarm 1 (minor leaks)"),
            "{}",
            a.message
        );
        assert!(a.changes().unwrap().is_empty());
    }

    #[test]
    fn warns_of_an_alarm_that_starts_at_once() {
        let mut a = alarms();
        let now = LsStatus {
            fill: 21.3,
            active: vec![],
        };
        a.update(Msg::Set("fill-warning", "on".into()));
        assert!(a.starts_now(&a.changes().unwrap(), Some(&now)).is_empty());
        a.update(Msg::Set("fill-warning-level", "30".into()));
        let w = a.starts_now(&a.changes().unwrap(), Some(&now));
        assert!(
            w.len() == 1 && w[0].contains("keyboard shortcut Win+L"),
            "{w:?}"
        );
    }
}
