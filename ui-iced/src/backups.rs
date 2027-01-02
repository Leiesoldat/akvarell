//! The Backups tab: the plugin's backups of Akvarell's settings and the devices. The plugin takes,
//! lists and restores them and owns their folder; this only asks it to. The location and the
//! scripts are shown but can't be changed here: they're set with sudo.
use crate::parts::{self, BOLD, boxed, faint, note};
use iced::widget::{
    Column, button, column, container, pick_list, row, scrollable, space, text, text_input, toggler,
};
use iced::{Center, Element, Fill, Font, Theme};
use serde::Deserialize;
use serde_json::{Map, Value, json};
use std::collections::BTreeMap;
use std::fmt;

/// What the plugin answers to every request (aqua.BackupReply).
#[derive(Debug, Clone, Default, Deserialize)]
pub struct Reply {
    #[serde(default)]
    ok: bool,
    #[serde(default)]
    error: String,
    #[serde(default)]
    message: String,
    #[serde(default)]
    status: Status,
    /// Every option with the value in effect, and the ones that are set.
    #[serde(default)]
    options: Map<String, Value>,
    #[serde(default)]
    set: Option<Map<String, Value>>,
    #[serde(default)]
    list: Option<Vec<File>>,
    #[serde(default)]
    presets: Option<Vec<String>>,
    #[serde(default)]
    restore: Option<Restored>,
}

#[derive(Debug, Clone, Default, Deserialize)]
struct Status {
    #[serde(default)]
    dir: String,
    #[serde(default)]
    levels: Option<Vec<LevelStatus>>,
    #[serde(default)]
    capacity: i64,
    #[serde(default)]
    capacity_state: String,
    #[serde(default)]
    last_error: String,
}

#[derive(Debug, Clone, Deserialize)]
struct LevelStatus {
    level: String,
    #[serde(default)]
    keep: i64,
    #[serde(default)]
    count: i64,
    #[serde(default)]
    newest: String,
    #[serde(default)]
    next: String,
    #[serde(default)]
    state: String,
}

#[derive(Debug, Clone, Deserialize)]
struct File {
    name: String,
    #[serde(default)]
    taken: String,
    #[serde(default)]
    reason: String,
    #[serde(default)]
    size: f64,
}

#[derive(Debug, Clone, Default, Deserialize)]
struct Restored {
    #[serde(default)]
    skipped: Option<Vec<String>>,
    #[serde(default)]
    warnings: Option<Vec<String>>,
}

#[derive(Debug, Clone)]
pub enum Msg {
    Refresh,
    Now,
    Select(String),
    /// Asks before restoring the selected backup (the window shows the question).
    AskRestore,
    Restore,
    Number(&'static str, String),
    Text(String, String),
    Switch(&'static str, bool),
    Choice(&'static str, i64),
    Preset(Preset),
    Advanced,
    /// Copies a command.
    Copy(&'static str),
    Discard,
    Save,
    Reply(Result<Box<Reply>, String>),
}

/// What the window does after a message.
pub enum Then {
    Nothing,
    Ask(Value),
    Question,
    Copy(&'static str),
    /// A backup was restored: every setting may be another now.
    Reload,
}

#[derive(Debug, Clone, PartialEq)]
pub struct Preset(String);
impl fmt::Display for Preset {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str(if self.0.is_empty() { "(none)" } else { &self.0 })
    }
}

/// A number with a name, such as a weekday.
#[derive(Debug, Clone, Copy, PartialEq)]
struct Named(i64, &'static str);
impl fmt::Display for Named {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str(self.1)
    }
}

const DAYS: [&str; 7] = [
    "Sunday",
    "Monday",
    "Tuesday",
    "Wednesday",
    "Thursday",
    "Friday",
    "Saturday",
];
const MONTHS: [&str; 12] = [
    "January",
    "February",
    "March",
    "April",
    "May",
    "June",
    "July",
    "August",
    "September",
    "October",
    "November",
    "December",
];
const LEVELS: [&str; 6] = [
    "frequently",
    "hourly",
    "daily",
    "weekly",
    "monthly",
    "yearly",
];

/// The options that are numbers, what they're called in an error, and what they can be.
const NUMBERS: [(&str, &str, i64, i64); 24] = [
    ("frequently", "Keep (frequently)", 0, 99_999),
    ("hourly", "Keep (hourly)", 0, 99_999),
    ("daily", "Keep (daily)", 0, 99_999),
    ("weekly", "Keep (weekly)", 0, 99_999),
    ("monthly", "Keep (monthly)", 0, 99_999),
    ("yearly", "Keep (yearly)", 0, 99_999),
    (
        "frequent_period",
        "The minutes between frequent backups",
        1,
        1440,
    ),
    ("hourly_min", "The minute (hourly)", 0, 59),
    ("daily_hour", "The hour (daily)", 0, 23),
    ("daily_min", "The minute (daily)", 0, 59),
    ("weekly_hour", "The hour (weekly)", 0, 23),
    ("weekly_min", "The minute (weekly)", 0, 59),
    ("monthly_mday", "The day (monthly)", 1, 31),
    ("monthly_hour", "The hour (monthly)", 0, 23),
    ("monthly_min", "The minute (monthly)", 0, 59),
    ("yearly_mday", "The day (yearly)", 1, 31),
    ("yearly_hour", "The hour (yearly)", 0, 23),
    ("yearly_min", "The minute (yearly)", 0, 59),
    (
        "prune_defer",
        "The disk use to remove old backups at",
        0,
        100,
    ),
    ("script_timeout", "The script time limit", -1, 86_400),
    ("capacity_warn", "The disk use to warn at", 0, 100),
    ("capacity_crit", "The critical disk use", 0, 100),
    ("weekly_wday", "The weekday", 0, 6),
    ("yearly_mon", "The month", 1, 12),
];

#[derive(Default)]
pub struct Backups {
    reply: Option<Box<Reply>>,
    selected: Option<String>,
    /// Options changed here and not saved yet. Numbers are as typed, so text.
    changed: BTreeMap<String, Value>,
    advanced: bool,
    /// A request is on its way.
    busy: bool,
    message: String,
    error: bool,
    /// The message is about saving the options, so it's shown there.
    saving: bool,
}

/// when writes a time from the plugin in the local time zone.
fn when(t: &str) -> String {
    match chrono::DateTime::parse_from_rfc3339(t) {
        Ok(t) if t.timestamp() > 946_684_800 => t
            .with_timezone(&chrono::Local)
            .format("%Y-%m-%d %H:%M")
            .to_string(),
        _ => "-".to_string(), // never
    }
}

fn capital(s: &str) -> String {
    let mut c = s.chars();
    c.next()
        .map_or(String::new(), |f| f.to_uppercase().chain(c).collect())
}

/// kind says why a backup was taken.
fn kind(reason: &str) -> String {
    match reason {
        "prerestore" => "Before a restore".to_string(),
        "premigration" => "Before an upgrade".to_string(),
        r => capital(r),
    }
}

impl Backups {
    /// ask marks a request as sent; one at a time.
    fn ask(&mut self, op: Value) -> Then {
        if self.busy {
            return Then::Nothing;
        }
        self.busy = true;
        self.saving = op["action"] == "set";
        self.say("", false);
        Then::Ask(op)
    }

    pub fn refresh(&mut self) -> Then {
        self.ask(json!({"action": "status"}))
    }

    pub fn update(&mut self, msg: Msg) -> Then {
        match msg {
            Msg::Refresh => return self.refresh(),
            Msg::Now => return self.ask(json!({"action": "now"})),
            Msg::Select(name) => self.selected = Some(name),
            Msg::AskRestore => {
                if self.selected.is_some() {
                    return Then::Question;
                }
            }
            Msg::Restore => {
                if let Some(name) = self.selected.clone() {
                    return self.ask(json!({"action": "restore", "file": name}));
                }
            }
            Msg::Number(key, s) => self.change(key, Value::String(s)),
            Msg::Text(key, s) => self.change(&key, Value::String(s)),
            Msg::Switch(key, on) => self.change(key, json!(on)),
            Msg::Choice(key, v) => self.change(key, json!(v)),
            Msg::Preset(p) => self.change("use_template", json!(p.0)),
            Msg::Advanced => self.advanced = !self.advanced,
            Msg::Copy(s) => return Then::Copy(s),
            Msg::Discard => {
                self.changed.clear();
                self.say("", false);
            }
            Msg::Save => {
                self.saving = true;
                match self.to_save() {
                    Ok(options) => return self.ask(json!({"action": "set", "options": options})),
                    Err(e) => self.say(&e, true),
                }
            }
            Msg::Reply(r) => return self.replied(r),
        }
        Then::Nothing
    }

    fn say(&mut self, message: &str, error: bool) {
        self.message = message.to_string();
        self.error = error;
    }

    fn replied(&mut self, r: Result<Box<Reply>, String>) -> Then {
        self.busy = false;
        let r = match r {
            Ok(r) => r,
            Err(e) => {
                self.say(&e, true);
                return Then::Nothing;
            }
        };
        let mut lines = vec![r.error.clone(), r.message.clone()];
        if let Some(res) = &r.restore {
            for (what, l) in [("Skipped", &res.skipped), ("Warning", &res.warnings)] {
                let l = l.as_deref().unwrap_or_default();
                if !l.is_empty() {
                    lines.push(format!("{what}: {}", l.join(", ")));
                }
            }
        }
        lines.retain(|l| !l.is_empty());
        if !lines.is_empty() {
            self.say(&lines.join("\n"), !r.ok);
        }
        if r.ok && r.message == "Saved" {
            self.changed.clear();
        }
        let restored = r.restore.is_some();
        let gone = |name: &String| !r.list.iter().flatten().any(|f| f.name == *name);
        if self.selected.as_ref().is_some_and(gone) {
            self.selected = None;
        }
        self.reply = Some(r);
        if restored {
            // Its options are the backup's own part: they aren't restored, so edits stay.
            Then::Reload
        } else {
            Then::Nothing
        }
    }

    fn option(&self, key: &str) -> Option<&Value> {
        self.reply.as_ref()?.options.get(key)
    }

    /// change notes an option that differs from what's in effect.
    fn change(&mut self, key: &str, v: Value) {
        let now = self.option(key).map(as_text);
        if now == Some(as_text(&v)) {
            self.changed.remove(key);
        } else {
            self.changed.insert(key.to_string(), v);
        }
    }

    /// to_save is the options as set, with the changed ones: the others go on following the
    /// preset or the defaults.
    fn to_save(&self) -> Result<Value, String> {
        let mut out = self
            .reply
            .as_ref()
            .and_then(|r| r.set.clone())
            .unwrap_or_default();
        for (key, v) in &self.changed {
            let v = match NUMBERS.iter().find(|n| n.0 == key) {
                Some((_, name, lo, hi)) => match as_text(v).trim().parse::<i64>() {
                    Ok(n) if (*lo..=*hi).contains(&n) => json!(n),
                    _ => return Err(format!("{name} must be a number from {lo} to {hi}.")),
                },
                None => match v {
                    Value::String(s) => json!(s.trim()),
                    v => v.clone(),
                },
            };
            if key == "use_template" && v == "" {
                out.remove(key);
            } else {
                out.insert(key.clone(), v);
            }
        }
        Ok(Value::Object(out))
    }

    /// selected is the chosen backup's time, for the question before restoring it.
    pub fn selected(&self) -> Option<String> {
        let name = self.selected.as_ref()?;
        let list = self.reply.as_ref()?.list.as_ref()?;
        list.iter()
            .find(|f| f.name == *name)
            .map(|f| when(&f.taken))
    }
}

/// as_text is an option's value as the boxes show it.
fn as_text(v: &Value) -> String {
    match v {
        Value::String(s) => s.clone(),
        v => v.to_string(),
    }
}

// --- The tab

impl Backups {
    pub fn view(&self) -> Element<'_, Msg> {
        let intro = note(
            "Backups of Akvarell's settings and of the devices it touches (their lighting, effects, \
             ranges, brightness and Strips). CoolerControl's own settings aren't included: it has \
             its own backup. A restore puts everything back at once, but leaves the D5 Next's pump \
             and fan settings alone.",
        );
        let mut c = column![intro].spacing(12);
        if !self.saving && !self.message.is_empty() {
            c = c.push(self.message());
        }
        let Some(r) = &self.reply else {
            if self.message.is_empty() {
                c = c.push("Asking the plugin…");
            }
            return c.push(self.press("Refresh", Msg::Refresh, false)).into();
        };
        c.push(row![boxed(self.list(r)), boxed(status(&r.status))].spacing(12))
            .push(boxed(self.options(r)))
            .into()
    }

    fn message(&self) -> iced::widget::Text<'_> {
        let style = if self.error {
            parts::error
        } else {
            text::default
        };
        text(&self.message).style(style)
    }

    /// A button that waits while a request is on its way.
    fn press<'a>(&self, label: &'a str, msg: Msg, main: bool) -> Element<'a, Msg> {
        button(label)
            .style(if main {
                button::primary
            } else {
                button::secondary
            })
            .on_press_maybe((!self.busy).then_some(msg))
            .into()
    }

    fn list<'a>(&'a self, r: &'a Reply) -> Element<'a, Msg> {
        let line = |a, b, c| {
            row![
                container(a).width(130),
                container(b).width(Fill),
                container(c).width(70)
            ]
            .spacing(8)
        };
        let head = |s| Element::<Msg>::from(text(s).font(BOLD));
        let files = r.list.iter().flatten();
        let mut rows = Column::new().spacing(2);
        for f in files.clone() {
            let chosen = self.selected.as_ref() == Some(&f.name);
            let size = format!("{:.1} KB", f.size / 1024.0);
            rows = rows.push(
                button(line(
                    text(when(&f.taken)).into(),
                    text(kind(&f.reason)).into(),
                    text(size).into(),
                ))
                .width(Fill)
                .padding([4, 8])
                .style(move |t: &Theme, status| {
                    let mut s = parts::icon_style(t, status);
                    if chosen {
                        let p = t.extended_palette().primary.base;
                        s.background = Some(p.color.into());
                        s.text_color = p.text;
                    }
                    s
                })
                .on_press(Msg::Select(f.name.clone())),
            );
        }
        if files.count() == 0 {
            rows = rows.push(container(note("No backups yet.")).padding([4, 8]));
        }
        let restore = button("Restore…")
            .style(button::secondary)
            .on_press_maybe((!self.busy && self.selected.is_some()).then_some(Msg::AskRestore));
        column![
            text("Backups").size(14),
            container(line(head("Taken"), head("Kind"), head("Size"))).padding([0, 8]),
            container(scrollable(rows).spacing(6)).height(150),
            row![
                self.press("Back up now", Msg::Now, true),
                restore,
                space().width(Fill),
                self.press("Refresh", Msg::Refresh, false),
            ]
            .spacing(8),
        ]
        .spacing(8)
        .into()
    }

    /// The text an option's box shows.
    fn shown(&self, key: &str) -> String {
        let v = self.changed.get(key).or_else(|| self.option(key));
        v.map_or(String::new(), as_text)
    }
    fn on(&self, key: &str) -> bool {
        self.shown(key) == "true"
    }

    fn number(&self, key: &'static str) -> Element<'_, Msg> {
        text_input("", &self.shown(key))
            .width(50)
            .padding([4, 8])
            .on_input(move |s| Msg::Number(key, s))
            .into()
    }
    fn switch<'a>(&self, key: &'static str, label: &'a str) -> Element<'a, Msg> {
        toggler(self.on(key))
            .label(label)
            .on_toggle(move |on| Msg::Switch(key, on))
            .into()
    }
    /// A list of names for a number; the first is `from`.
    fn names(
        &self,
        key: &'static str,
        names: &'static [&'static str],
        from: i64,
    ) -> Element<'_, Msg> {
        let all: Vec<Named> = (from..).zip(names).map(|(i, n)| Named(i, n)).collect();
        let now = self.shown(key).parse().ok();
        let now = all.iter().find(|n| Some(n.0) == now).copied();
        pick_list(all, now, move |n: Named| Msg::Choice(key, n.0))
            .padding([4, 8])
            .into()
    }

    fn options<'a>(&'a self, r: &'a Reply) -> Element<'a, Msg> {
        let path = r.options.get("path").map(as_text).unwrap_or_default();
        let mut presets = vec![Preset(String::new())];
        presets.extend(r.presets.iter().flatten().cloned().map(Preset));
        let left = column![
            row![
                text("Location").width(70),
                text(if path.is_empty() {
                    "The plugin's folder (default)".to_string()
                } else {
                    path
                })
            ]
            .spacing(8),
            note(
                "The plugin writes there as root, so the location is set only with sudo, to a \
                 folder only root can change. The backups move along."
            ),
            command("sudo /usr/local/bin/akvarell backup set path=/var/backups/akvarell"),
            row![
                text("Preset").width(70),
                pick_list(
                    presets,
                    Some(Preset(self.shown("use_template"))),
                    Msg::Preset
                )
                .padding([4, 8])
            ]
            .spacing(8)
            .align_y(Center),
            self.switch("autosnap", "Take scheduled backups"),
            self.switch(
                "autoprune",
                "Remove old scheduled backups (beyond each level's count)"
            ),
            self.switch(
                "skip_unchanged",
                "Skip a scheduled backup when nothing changed since that level's last one"
            ),
        ]
        .spacing(10)
        .width(Fill);
        let icon = if self.advanced {
            parts::CHEVRON_DOWN
        } else {
            parts::CHEVRON_RIGHT
        };
        let advanced = button(
            row![
                parts::icon(icon, 14.0),
                text("Advanced: pruning, scripts and monitoring")
            ]
            .spacing(6)
            .align_y(Center),
        )
        .padding([2, 4])
        .style(parts::icon_style)
        .on_press(Msg::Advanced);
        let mut c = column![
            text("Options").size(14),
            row![left, self.schedule()].spacing(28),
            advanced
        ]
        .spacing(12);
        if self.advanced {
            c = c.push(self.advanced(r));
        }
        let changed = !self.changed.is_empty();
        let mut save = row![space().width(Fill)].spacing(8).align_y(Center);
        if self.saving && !self.message.is_empty() {
            save = save.push(self.message());
        }
        if changed {
            save =
                save.push(note("Not saved yet"))
                    .push(self.press("Discard", Msg::Discard, false));
        }
        let ready = changed && !self.busy;
        c.push(save.push(button("Save options").on_press_maybe(ready.then_some(Msg::Save))))
            .into()
    }

    /// One line per level: how many are kept and when it's taken.
    fn schedule(&self) -> Element<'_, Msg> {
        let line = |a: Element<'static, Msg>, b, c| {
            row![container(a).width(90), container(b).width(60), c]
                .spacing(10)
                .align_y(Center)
        };
        let head = |s| Element::from(text(s).font(BOLD));
        let mut c = column![
            text("Schedule (keep 0: level off)"),
            line(head("Level"), head("Keep"), head("When"))
        ]
        .spacing(8);
        for level in LEVELS {
            let at = |hour, min| {
                row![text("at"), self.number(hour), text(":"), self.number(min)]
                    .spacing(6)
                    .align_y(Center)
            };
            let when = match level {
                "frequently" => row![
                    text("every"),
                    self.number("frequent_period"),
                    text("minutes")
                ],
                "hourly" => row![text("at minute"), self.number("hourly_min")],
                "daily" => at("daily_hour", "daily_min"),
                "weekly" => row![
                    text("on"),
                    self.names("weekly_wday", &DAYS, 0),
                    at("weekly_hour", "weekly_min")
                ],
                "monthly" => row![
                    text("on day"),
                    self.number("monthly_mday"),
                    at("monthly_hour", "monthly_min")
                ],
                _ => row![
                    text("on"),
                    self.names("yearly_mon", &MONTHS, 1),
                    self.number("yearly_mday"),
                    at("yearly_hour", "yearly_min")
                ],
            };
            let when = when.spacing(6).align_y(Center).into();
            c = c.push(line(text(capital(level)).into(), self.number(level), when));
        }
        c.width(480).into()
    }

    fn advanced<'a>(&'a self, r: &'a Reply) -> Element<'a, Msg> {
        let unit = |label, key, unit| {
            row![
                text(label).width(Fill),
                self.number(key),
                text(unit).width(16)
            ]
            .spacing(8)
            .align_y(Center)
        };
        let mut scripts = Column::new().spacing(4);
        for key in [
            "pre_snapshot_script",
            "post_snapshot_script",
            "pre_pruning_script",
            "pruning_script",
        ] {
            let v = r.options.get(key).map(as_text).unwrap_or_default();
            let v = if v.is_empty() { "none".to_string() } else { v };
            scripts = scripts.push(text(format!("{key}: {v}")));
        }
        let left = column![
            unit(
                "Remove old ones only when the disk is this full (0: always)",
                "prune_defer",
                "%"
            ),
            unit("Script time limit (0: none)", "script_timeout", "s"),
            self.switch(
                "no_inconsistent_snapshot",
                "Skip the backup when the pre-backup script fails"
            ),
            self.switch(
                "force_post_snapshot_script",
                "Run the post-backup script even when the pre-backup script failed"
            ),
            text("Scripts").font(BOLD),
            scripts,
            text(
                "Scripts run as root, so they're set only with sudo, from files root put in the \
                 plugin folder's backup-scripts/."
            )
            .style(text::warning),
            command("sudo /usr/local/bin/akvarell backup set post_snapshot_script=NAME"),
        ]
        .spacing(10)
        .width(Fill);
        let age = |key: String| {
            let shown = self.shown(&key);
            text_input("", &shown)
                .width(80)
                .padding([4, 8])
                .on_input(move |s| Msg::Text(key.clone(), s))
        };
        let mut ages = column![
            row![
                text("Newest older than").font(BOLD).width(130),
                text("warn").font(BOLD).width(80),
                text("critical").font(BOLD)
            ]
            .spacing(10)
        ]
        .spacing(6);
        for level in LEVELS {
            ages = ages.push(
                row![
                    text(capital(level)).width(130),
                    age(format!("{level}_warn")),
                    age(format!("{level}_crit"))
                ]
                .spacing(10)
                .align_y(Center),
            );
        }
        let right = column![
            self.switch("monitor", "Monitor the backups (status above, plugin log)"),
            self.switch("monitor_dont_warn", "Don't warn"),
            self.switch("monitor_dont_crit", "Don't report critical"),
            ages,
            note("Such as 90m, 28h or 32d; 0: off"),
            row![
                text("Disk use: warn at"),
                self.number("capacity_warn"),
                text("%, critical at"),
                self.number("capacity_crit"),
                text("%")
            ]
            .spacing(8)
            .align_y(Center),
        ]
        .spacing(10)
        .width(480);
        row![left, right].spacing(28).into()
    }
}

/// A command with a button to copy it for a terminal.
fn command(s: &'static str) -> Element<'static, Msg> {
    row![
        text(s).font(Font::MONOSPACE).size(11).width(Fill),
        button("Copy")
            .style(button::secondary)
            .padding([2, 8])
            .on_press(Msg::Copy(s))
    ]
    .spacing(8)
    .align_y(Center)
    .into()
}

fn state(s: &str) -> Element<'static, Msg> {
    match s {
        "crit" => text("critical").font(BOLD).style(parts::error),
        "warn" => text("warning").font(BOLD).style(text::warning),
        "off" => text("off").style(faint),
        _ => text("ok").style(text::success),
    }
    .into()
}

fn status(st: &Status) -> Element<'_, Msg> {
    let line = |a, b, c, d, e| {
        row![
            container(a).width(80),
            container(b).width(60),
            container(c).width(115),
            container(d).width(115),
            container(e).width(Fill)
        ]
        .spacing(6)
    };
    let head = |s| Element::<Msg>::from(text(s).font(BOLD));
    let mut c = column![
        text("Status").size(14),
        line(
            head("Level"),
            head("Kept"),
            head("Newest"),
            head("Next"),
            head("State")
        )
    ]
    .spacing(8);
    for l in st.levels.iter().flatten().filter(|l| l.keep > 0) {
        c = c.push(line(
            text(capital(&l.level)).into(),
            text(format!("{} of {}", l.count, l.keep)).into(),
            text(when(&l.newest)).into(),
            text(when(&l.next)).into(),
            state(&l.state),
        ));
    }
    c = c.push(
        row![
            text(format!("Disk use {} %", st.capacity)),
            state(&st.capacity_state)
        ]
        .spacing(8),
    );
    c = c.push(note(format!("In {}", st.dir)));
    if !st.last_error.is_empty() {
        c = c.push(text(&st.last_error).style(text::warning));
    }
    c.into()
}

#[cfg(test)]
mod tests {
    use super::*;

    fn reply(more: Value) -> Msg {
        let mut r = json!({
            "ok": true,
            "options": {"weekly": 4, "monthly": 6, "weekly_hour": 23, "autosnap": true,
                        "daily_warn": "28h", "use_template": "", "path": "/var/backups/akvarell"},
            "set": {"monthly": 6, "path": "/var/backups/akvarell", "later": 1},
            "list": [{"name": "a.json", "taken": "2026-12-28T12:00:00-05:00", "reason": "manual", "size": 2048}],
            "status": {"levels": null, "capacity": 5, "capacity_state": "ok"},
        });
        for (k, v) in more.as_object().unwrap() {
            r[k] = v.clone();
        }
        Msg::Reply(Ok(serde_json::from_value(r).unwrap()))
    }

    fn open() -> Backups {
        let mut b = Backups::default();
        assert!(matches!(b.refresh(), Then::Ask(_)));
        assert!(matches!(b.refresh(), Then::Nothing)); // one at a time
        b.update(reply(json!({})));
        b
    }

    #[test]
    fn saves_only_what_was_changed() {
        let mut b = open();
        b.update(Msg::Number("weekly", "8".into()));
        b.update(Msg::Number("weekly_hour", "2".into()));
        b.update(Msg::Number("weekly_hour", "23".into())); // back to what it was
        b.update(Msg::Switch("autosnap", false));
        b.update(Msg::Text("daily_warn".into(), " 30h ".into()));
        b.update(Msg::Preset(Preset("production".into())));
        let Then::Ask(op) = b.update(Msg::Save) else {
            panic!()
        };
        assert_eq!(
            op,
            json!({"action": "set", "options": {"monthly": 6, "path": "/var/backups/akvarell",
                "later": 1, "weekly": 8, "autosnap": false, "daily_warn": "30h", "use_template": "production"}})
        );
        // Kept if the plugin refuses them, gone once saved.
        b.update(reply(json!({"ok": false, "error": "no"})));
        assert!(b.error && !b.changed.is_empty());
        b.update(Msg::Save);
        b.update(reply(json!({"message": "Saved"})));
        assert!(!b.error && b.changed.is_empty());
    }

    #[test]
    fn numbers_out_of_range_are_not_sent() {
        for bad in ["", "24", "-1", "x", "2.5"] {
            let mut b = open();
            b.update(Msg::Number("weekly_hour", bad.into()));
            assert!(matches!(b.update(Msg::Save), Then::Nothing), "{bad}");
            assert_eq!(
                b.message,
                "The hour (weekly) must be a number from 0 to 23."
            );
        }
    }

    #[test]
    fn restoring() {
        let mut b = open();
        assert!(matches!(b.update(Msg::AskRestore), Then::Nothing)); // none selected
        b.update(Msg::Select("a.json".into()));
        assert!(b.selected().is_some());
        assert!(matches!(b.update(Msg::AskRestore), Then::Question));
        let Then::Ask(op) = b.update(Msg::Restore) else {
            panic!()
        };
        assert_eq!(op, json!({"action": "restore", "file": "a.json"}));
        let r = json!({"message": "Restored a.json", "restore": {"skipped": ["LEAKSHIELD"], "warnings": null}});
        assert!(matches!(b.update(reply(r)), Then::Reload));
        assert_eq!(b.message, "Restored a.json\nSkipped: LEAKSHIELD");
    }

    #[test]
    fn times() {
        assert_eq!(when(""), "-");
        assert_eq!(when("0001-01-01T00:00:00Z"), "-");
        assert_eq!(when("2026-12-28T12:00:00Z").len(), 16);
    }
}
