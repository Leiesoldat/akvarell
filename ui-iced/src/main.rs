//! Akvarell Settings: the settings window, a tab per device and the backups. It talks to the
//! plugin over its settings socket (plugin.rs).
mod alarms;
mod backups;
mod canvases;
mod color;
mod desktop;
mod display;
mod farbwerk;
mod parts;
mod pictures;
mod plugin;
mod preview;
mod rgbpx;
mod softsensors;
mod themes;

use iced::keyboard::{self, Key, key::Named};
use iced::widget::operation::{self, RelativeOffset};
use iced::widget::{
    Column, Row, button, center, column, container, mouse_area, opaque, pick_list, row, rule,
    scrollable, sensor, space, stack, text,
};
use iced::{
    Center, Color, Element, Event, Fill, Size, Subscription, Task, Theme, event, mouse, window,
};
use serde_json::json;
use softsensors::Device;
use std::time::{Duration, Instant};

const LIST: &str = "list";
const WIDTH: f32 = 1052.0; // the Qt window's
const PICTURE_PAUSE: Duration = Duration::from_millis(1300);
const MIN: Size = Size::new(960.0, 320.0);
/// Like aquasuite, changes apply on their own shortly after the last one.
const APPLY_DELAY: Duration = Duration::from_secs(2);
/// On its own the window takes at most this much of the display's height; a longer tab scrolls.
const MAX_HEIGHT: f32 = 0.75;
/// Without the display's height: what fits a small one.
const FALLBACK_HEIGHT: f32 = 720.0;
/// The title bar, which counts against the display too but isn't known here.
const TITLE_BAR: f32 = 40.0;
/// How long the window manager may still answer with a height the window asked for earlier: KDE
/// on Wayland does, after the window already has a newer one.
const ECHO: Duration = Duration::from_secs(1);
/// How often the LED rows are redrawn: the Farbwerk's modes change slowly.
const FRAME: Duration = Duration::from_millis(100);
const RGBPX_FRAME: Duration = Duration::from_millis(50);
const SETTLE: Duration = Duration::from_millis(150);

/// A lighting output by its number on the device.
#[derive(Debug, Clone, Copy, PartialEq)]
enum Output {
    /// The D5 Next's two and the LEAKSHIELD's (rgbpx.rs).
    Rgbpx(usize),
    Farbwerk(usize),
}
const OUTPUT_NAMES: [&str; 7] = [
    "D5 Next pump ring",
    "D5 Next RGBpx LED",
    "LEAKSHIELD",
    "Farbwerk RGB Output 1",
    "Farbwerk RGB Output 2",
    "Farbwerk RGB Output 3",
    "Farbwerk RGB Output 4",
];

#[derive(Debug, Clone, Copy, PartialEq)]
enum Tab {
    D5Next,
    Leakshield,
    Farbwerk,
    Backups,
}
const TABS: [(Tab, &str); 4] = [
    (Tab::D5Next, "D5 Next"),
    (Tab::Leakshield, "LEAKSHIELD"),
    (Tab::Farbwerk, "Farbwerk"),
    (Tab::Backups, "Backups"),
];
const D5_TABS: [(usize, &str); 4] = [
    (0, "Pump ring"),
    (1, "RGBpx LED"),
    (D5_DISPLAY, "Display"),
    (2, "Software sensors"),
];
const D5_DISPLAY: usize = 3;
const LS_TABS: [(usize, &str); 3] = [
    (0, "Lighting"),
    (LS_DISPLAY, "Display"),
    (LS_ALARMS, "Alarms"),
];
const LS_ALARMS: usize = 1;
const LS_DISPLAY: usize = 2;
const FW_TABS: [(usize, &str); 5] = [
    (0, "RGB Output 1"),
    (1, "RGB Output 2"),
    (2, "RGB Output 3"),
    (3, "RGB Output 4"),
    (4, "Software sensors"),
];

#[derive(Default)]
struct Status {
    text: String,
    error: bool,
}

/// The dialog shown over the window, if any.
enum Dialog {
    /// The mode list of a lighting output.
    Mode(Output),
    /// The data sources for an effect.
    Source(usize),
    ResetUsb,
    /// Before a backup is restored: when it was taken.
    Restore(String),
    /// A device came back from its reset: how to help CoolerControl along.
    ResetDone(String),
    /// Closing, but the last change couldn't be saved.
    CloseAnyway,
}

struct App {
    id: Option<window::Id>,
    state: Option<plugin::State>,
    rgbpx: Option<rgbpx::Outputs>,
    farbwerk: Option<farbwerk::Outputs>,
    backups: backups::Backups,
    alarms: alarms::Alarms,
    /// The D5 Next's and the LEAKSHIELD's.
    displays: [display::Display; 2],
    start: Instant,
    now: Instant,
    tab: Tab,
    d5_tab: usize,
    ls_tab: usize,
    fw_tab: usize,
    theme: themes::Choice,
    status: Status,
    dialog: Option<Dialog>,
    /// Changes not saved yet, and those being saved now.
    edits: plugin::Edits,
    saving: Option<plugin::Edits>,
    /// Counts edits and reloads, so a late timer or answer can tell it's outdated.
    turn: u64,
    resetting: bool,
    refreshing: bool,
    closing: bool,
    // Fitting the window's height to the tab. page (everything in the window), viewport (the room
    // for the tab) and content (the tab) are measured in the same frame, so they go together.
    size: Size,
    page: f32,
    viewport: f32,
    content: f32,
    /// The heights the window asked for lately, newest last. Any other height is one the user
    /// dragged it to (the floor), and fitting stays above that.
    asked: Asked,
    floor: f32,
    display: Option<f32>,
}

#[derive(Debug, Clone)]
enum Msg {
    Opened(window::Id),
    Display(Option<Size>),
    Resized(Size),
    PageSize(Size),
    ViewportSize(Size),
    ContentSize(Size),
    Settle,
    Show(Tab),
    ShowD5(usize),
    ShowLs(usize),
    ShowFw(usize),
    Theme(themes::Choice),
    Reload,
    Loaded(u64, Result<plugin::State, String>),
    Refresh,
    Refreshed(Result<plugin::State, String>),
    Pick(Device, usize, String),
    Light(Output, parts::Msg),
    Backups(backups::Msg),
    Alarms(alarms::Msg),
    Screen(usize, display::Msg),
    /// Of the device output n is on.
    Strips(usize, bool),
    /// None: not set here.
    Brightness(usize, Option<i32>),
    /// A frame for the animated LED rows.
    Frame(Instant),
    /// A click or a key that can take the focus off the box being typed in.
    Clicked,
    Tab(bool),
    Escape,
    Focused(bool),
    ApplyDue(u64),
    Saved(Result<serde_json::Map<String, serde_json::Value>, String>),
    AskReset,
    Reset(String, String),
    ResetDone(String, String, Result<(), String>),
    CloseDialog,
    CloseRequested,
    CloseNow,
}

impl App {
    fn new() -> (Self, Task<Msg>) {
        let app = App {
            id: None,
            state: None,
            rgbpx: None,
            farbwerk: None,
            backups: backups::Backups::default(),
            alarms: alarms::Alarms::default(),
            displays: [false, true].map(display::Display::new),
            start: Instant::now(),
            now: Instant::now(),
            tab: Tab::D5Next,
            d5_tab: 0,
            ls_tab: 0,
            fw_tab: 0,
            theme: themes::saved(),
            status: Status::default(),
            dialog: None,
            edits: Default::default(),
            saving: None,
            turn: 0,
            resetting: false,
            refreshing: false,
            closing: false,
            size: Size::new(WIDTH, 560.0),
            page: 0.0,
            viewport: 0.0,
            content: 0.0,
            asked: Asked::new(560.0),
            floor: 0.0,
            display: None,
        };
        (app, Task::perform(plugin::get(), |r| Msg::Loaded(0, r)))
    }

    fn say(&mut self, text: impl Into<String>) {
        self.status = Status {
            text: text.into(),
            error: false,
        };
    }
    fn fail(&mut self, text: impl Into<String>) {
        self.status = Status {
            text: text.into(),
            error: true,
        };
    }

    fn load(&mut self) -> Task<Msg> {
        let turn = self.turn;
        Task::perform(plugin::get(), move |r| Msg::Loaded(turn, r))
    }

    /// loaded takes over everything the plugin sent.
    fn loaded(&mut self, st: plugin::State) {
        self.rgbpx = Some(rgbpx::Outputs::new(&st));
        self.farbwerk = Some(farbwerk::Outputs::new(&st));
        self.state = Some(st);
        self.say("Loaded.");
    }

    /// edit changes settings here at once and saves them when the edits pause.
    fn edit(&mut self, edits: plugin::Edits) -> Task<Msg> {
        if edits.is_empty() {
            return Task::none();
        }
        if let Some(st) = &mut self.state {
            plugin::apply(&mut st.settings, &edits);
        }
        self.edits.extend(edits);
        self.apply_soon()
    }

    /// backup does what the Backups tab asks for after a message.
    fn backup(&mut self, then: backups::Then) -> Task<Msg> {
        match then {
            backups::Then::Nothing => Task::none(),
            backups::Then::Ask(op) => {
                Task::perform(plugin::backup(op), |r| Msg::Backups(backups::Msg::Reply(r)))
            }
            backups::Then::Question => {
                self.dialog = self.backups.selected().map(Dialog::Restore);
                Task::none()
            }
            backups::Then::Copy(s) => iced::clipboard::write(s.to_string()),
            backups::Then::Reload => {
                self.turn += 1;
                self.edits.clear();
                self.load()
            }
        }
    }

    fn alarms(&mut self, m: alarms::Msg) -> Task<Msg> {
        match self.alarms.update(m) {
            alarms::Then::Nothing => Task::none(),
            alarms::Then::Read => Task::perform(plugin::alarms(vec![]), |r| {
                Msg::Alarms(alarms::Msg::Read(r))
            }),
            alarms::Then::Apply(changes) => Task::perform(plugin::alarms(changes), |r| {
                Msg::Alarms(alarms::Msg::Applied(r))
            }),
        }
    }

    /// display does what a display's tab asks for: 0 the D5 Next's, 1 the LEAKSHIELD's.
    fn display_do(&mut self, i: usize, all: Vec<display::Do>) -> Task<Msg> {
        use display::{Do, Msg as M};
        let device = self.displays[i].device();
        let ask = |extra: serde_json::Value| {
            let mut req = json!({"op": "display", "device": device});
            if let (Some(r), serde_json::Value::Object(e)) = (req.as_object_mut(), extra) {
                r.extend(e);
            }
            req
        };
        let mut then = vec![];
        for d in all {
            then.push(match d {
                Do::Say(s) => {
                    self.say(s);
                    continue;
                }
                Do::Fail(s) => {
                    self.fail(s);
                    continue;
                }
                Do::Read => Task::perform(plugin::display(ask(json!({})), "display"), move |r| {
                    Msg::Screen(i, M::Read(r))
                }),
                Do::Wait(turn) => Task::perform(tokio::time::sleep(APPLY_DELAY), move |_| {
                    Msg::Screen(i, M::Due(turn))
                }),
                Do::Send(page, changes) => {
                    let req = ask(json!({"page": page, "changes": changes}));
                    Task::perform(plugin::display(req, "display"), move |r| {
                        Msg::Screen(i, M::Sent(r))
                    })
                }
                Do::Look(page) => {
                    let req = ask(json!({"op": "display_screen", "page": page}));
                    Task::perform(plugin::display(req, "screen"), move |r| {
                        Msg::Screen(i, M::Screen(r))
                    })
                }
                // aquasuite leaves as long between two pictures.
                Do::Pause => Task::perform(tokio::time::sleep(PICTURE_PAUSE), move |_| {
                    Msg::Screen(i, M::NextPicture)
                }),
                Do::Name(name, text) => {
                    let req = ask(json!({"op": "display_text", "name": name, "text": text}));
                    Task::perform(plugin::display(req, "display"), move |r| {
                        Msg::Screen(i, M::Renamed(r))
                    })
                }
                Do::Choose(name) => Task::perform(plugin::image(device, name), move |r| {
                    Msg::Screen(i, M::Draw(pictures::Msg::Chosen(r)))
                }),
                Do::Picture(name, pixels) => {
                    let req = ask(json!({"op": "display_picture", "name": name, "pixels": pixels}));
                    Task::perform(plugin::display(req, "display"), move |r| {
                        Msg::Screen(i, M::Drawn(r))
                    })
                }
            });
        }
        Task::batch(then)
    }

    /// display_shown is the display whose tab is open.
    fn display_shown(&self) -> Option<usize> {
        match self.tab {
            Tab::D5Next if self.d5_tab == D5_DISPLAY => Some(0),
            Tab::Leakshield if self.ls_tab == LS_DISPLAY => Some(1),
            _ => None,
        }
    }

    /// read_device reads what isn't in the refreshed state again, for the tab that's open.
    fn read_device(&mut self, discard: bool) -> Task<Msg> {
        if let Some(i) = self.display_shown() {
            let ask = self.displays[i].open(discard);
            return self.display_do(i, ask);
        }
        self.read_alarms()
    }

    fn alarms_shown(&self) -> bool {
        self.tab == Tab::Leakshield && self.ls_tab == LS_ALARMS
    }

    /// read_alarms reads them again if their tab is open: they aren't in what's refreshed.
    fn read_alarms(&mut self) -> Task<Msg> {
        if self.alarms_shown() {
            return self.alarms(alarms::Msg::Refresh);
        }
        Task::none()
    }

    /// check_focus asks whether the box being typed in still has the focus.
    fn check_focus(&self) -> Task<Msg> {
        let px = self.rgbpx.as_ref().and_then(rgbpx::Outputs::typing);
        let fw = self.farbwerk.as_ref().and_then(farbwerk::Outputs::typing);
        match px.or(fw) {
            Some(field) => operation::is_focused(field.id()).map(Msg::Focused),
            None => Task::none(),
        }
    }

    /// typed ends the typing in a box: it shows the value it has now. Some values count only then.
    fn typed(&mut self) -> plugin::Edits {
        let mut edits = plugin::Edits::new();
        if let (Some(st), Some(px), Some(fw)) = (&self.state, &mut self.rgbpx, &mut self.farbwerk) {
            edits.extend(px.update(st, 0, parts::Msg::Done));
            edits.extend(fw.update(st, 0, parts::Msg::Done));
        }
        edits
    }

    /// shown is the lighting output on the tab that's open.
    fn shown(&self) -> Option<Output> {
        match self.tab {
            Tab::D5Next if self.d5_tab < 2 => Some(Output::Rgbpx(self.d5_tab)),
            Tab::Leakshield if self.ls_tab == 0 => Some(Output::Rgbpx(rgbpx::LEAKSHIELD)),
            Tab::Farbwerk if self.fw_tab < 4 => Some(Output::Farbwerk(self.fw_tab)),
            _ => None,
        }
    }

    /// frames is how often something on the screen that moves on its own is redrawn.
    fn frames(&self) -> Option<Duration> {
        let (Some(st), Some(px), Some(fw)) = (&self.state, &self.rgbpx, &self.farbwerk) else {
            return None;
        };
        let list = matches!(self.dialog, Some(Dialog::Mode(_)));
        match self.shown()? {
            Output::Rgbpx(n) => (list || px.moves(st, n)).then_some(RGBPX_FRAME),
            Output::Farbwerk(n) => (list || fw.moves(st, n)).then_some(FRAME),
        }
    }

    fn apply_soon(&mut self) -> Task<Msg> {
        self.turn += 1;
        let turn = self.turn;
        self.say("Applying in a moment…");
        Task::perform(tokio::time::sleep(APPLY_DELAY), move |_| {
            Msg::ApplyDue(turn)
        })
    }

    /// save sends the edits, one save at a time so an older one can't land last.
    fn save(&mut self) -> Task<Msg> {
        if self.saving.is_some() || self.edits.is_empty() {
            return Task::none();
        }
        let edits = std::mem::take(&mut self.edits);
        self.saving = Some(edits.clone());
        Task::perform(plugin::save(edits), Msg::Saved)
    }

    fn close(&self) -> Task<Msg> {
        self.id.map_or_else(iced::exit, window::close)
    }

    /// fit resizes the window to the tab: it grows and shrinks with it, but not below a height the
    /// user dragged it to, and on its own not past MAX_HEIGHT of the display.
    fn fit(&mut self) -> Task<Msg> {
        let Some(id) = self.id else {
            return Task::none();
        };
        if self.content <= 0.0 || self.viewport <= 0.0 {
            return Task::none();
        }
        if self.alarms_shown() && self.alarms.has_bar() {
            return Task::none(); // the bar takes its room from the tab, so Apply stays on the screen
        }
        if self.state.is_none() && !self.status.error {
            return Task::none(); // the first answer is about to fill the tab
        }
        let most = self
            .display
            .map_or(FALLBACK_HEIGHT, |h| h * MAX_HEIGHT - TITLE_BAR);
        let height = fitted(self.content + self.page - self.viewport, most, self.floor);
        if (self.asked.newest() - height).abs() < 1.0 {
            return Task::none();
        }
        self.asked.push(height, Instant::now());
        window::resize(id, Size::new(self.size.width, height))
    }

    fn update(&mut self, m: Msg) -> Task<Msg> {
        match m {
            Msg::Opened(id) => {
                self.id = Some(id);
                return window::monitor_size(id).map(Msg::Display);
            }
            Msg::Display(size) => {
                self.display = size.map(|s| s.height).filter(|h| *h > 0.0);
                if self.display.is_some() {
                    return self.fit();
                }
            }
            Msg::Resized(size) => {
                let moved = (size.height - self.size.height).abs() >= 1.0;
                self.size = size;
                let mut then = vec![];
                match self.asked.came(size.height, Instant::now()) {
                    Came::Newest => {}
                    Came::Older => {
                        then.push(Task::perform(tokio::time::sleep(SETTLE), |_| Msg::Settle));
                    }
                    Came::Other if moved => {
                        self.floor = size.height;
                        self.asked = Asked::new(size.height);
                    }
                    Came::Other => {}
                }
                // On Wayland the display isn't known yet when the window opens.
                if let (None, Some(id)) = (self.display, self.id) {
                    then.push(window::monitor_size(id).map(Msg::Display));
                }
                return Task::batch(then);
            }
            Msg::Settle => {
                // The window was left at a height it had asked for earlier: ask again.
                let height = self.asked.newest();
                if let Some(id) = self.id
                    && (self.size.height - height).abs() >= 2.0
                {
                    self.asked.push(height, Instant::now());
                    return window::resize(id, Size::new(self.size.width, height));
                }
            }
            // The page comes first, then the viewport, so fit() waits for that one.
            Msg::PageSize(s) => self.page = s.height,
            Msg::ContentSize(s) => {
                self.content = s.height;
                return self.fit();
            }
            Msg::ViewportSize(s) => {
                self.viewport = s.height;
                return self.fit();
            }
            Msg::Show(t) => {
                let edits = self.typed();
                self.tab = t;
                let mut then = Task::none();
                if t == Tab::Backups {
                    let ask = self.backups.refresh();
                    then = self.backup(ask);
                }
                return Task::batch([self.edit(edits), then, self.read_device(false)]);
            }
            Msg::ShowLs(i) => {
                let edits = self.typed();
                self.ls_tab = i;
                return Task::batch([self.edit(edits), self.read_device(false)]);
            }
            Msg::Alarms(m) => return self.alarms(m),
            Msg::Screen(i, m) => {
                let sent = matches!(m, display::Msg::Sent(_));
                let ask = self.displays[i].update(m);
                let failed = ask.iter().any(|d| matches!(d, display::Do::Fail(_)));
                let then = self.display_do(i, ask);
                if self.closing && sent {
                    if failed {
                        self.closing = false;
                        self.dialog = Some(Dialog::CloseAnyway);
                    } else {
                        return Task::batch([then, Task::done(Msg::CloseRequested)]);
                    }
                }
                return then;
            }
            Msg::ShowD5(i) => {
                let edits = self.typed();
                self.d5_tab = i;
                return Task::batch([self.edit(edits), self.read_device(false)]);
            }
            Msg::ShowFw(i) => {
                let edits = self.typed();
                self.fw_tab = i;
                return self.edit(edits);
            }
            Msg::Theme(t) => {
                self.theme = t;
                if let Err(e) = themes::save(t) {
                    self.fail(format!("The theme couldn't be kept for next time: {e}"));
                }
            }
            Msg::Reload => {
                self.turn += 1; // a waiting change is dropped, like in the Qt window
                self.edits.clear();
                self.say("Loading…");
                let mut then = Task::none();
                if self.tab == Tab::Backups {
                    self.backups.update(backups::Msg::Discard);
                    let ask = self.backups.refresh();
                    then = self.backup(ask);
                }
                let _ = self.alarms.update(alarms::Msg::Discard);
                return Task::batch([self.load(), then, self.read_device(true)]);
            }
            Msg::Loaded(turn, r) => {
                if turn != self.turn {
                    return Task::none(); // something was changed since
                }
                match r {
                    Ok(st) => self.loaded(st),
                    Err(e) => {
                        self.fail(e);
                        return self.fit();
                    }
                }
            }
            Msg::Refresh => {
                let mut then = Task::none();
                if let Some(i) = self.display_shown() {
                    let ask = self.displays[i].look(0);
                    then = self.display_do(i, ask);
                }
                if !self.refreshing {
                    self.refreshing = true;
                    let get = Task::perform(plugin::get(), Msg::Refreshed);
                    return Task::batch([then, get]);
                }
                return then;
            }
            Msg::Refreshed(r) => {
                self.refreshing = false;
                let Ok(new) = r else {
                    return Task::none(); // the next change or Reload reports it
                };
                match &mut self.state {
                    // Only what's live: the settings may be in the middle of an edit.
                    Some(st) => {
                        let settings = std::mem::take(&mut st.settings);
                        *st = plugin::State { settings, ..new };
                        if let (Some(px), Some(fw)) = (&mut self.rgbpx, &mut self.farbwerk) {
                            px.refresh(st);
                            fw.refresh(st);
                        }
                    }
                    // The plugin wasn't there when the window opened, and is now.
                    None => self.loaded(new),
                }
            }
            Msg::Pick(d, i, id) => {
                let Some(st) = &self.state else {
                    return Task::none();
                };
                let v = softsensors::with_choice(&st.settings, d, i, id);
                let path = vec!["soft_sensors".to_string(), d.key().to_string()];
                return self.edit(plugin::Edits::from([(path, v)]));
            }
            Msg::Light(o, m) => {
                let (Some(st), Some(px), Some(fw)) =
                    (&self.state, &mut self.rgbpx, &mut self.farbwerk)
                else {
                    return Task::none();
                };
                let mut then = Task::none();
                match (&m, o) {
                    (parts::Msg::PickMode, _) => {
                        self.dialog = Some(Dialog::Mode(o));
                        let y = match o {
                            Output::Rgbpx(n) => px.chosen(st, n),
                            Output::Farbwerk(n) => fw.chosen(st, n),
                        };
                        then = operation::snap_to(LIST, RelativeOffset { x: 0.0, y });
                    }
                    (parts::Msg::PickSource, Output::Rgbpx(n)) => {
                        self.dialog = Some(Dialog::Source(n));
                    }
                    (parts::Msg::Mode(_) | parts::Msg::Source(_), _) => self.dialog = None,
                    _ => {}
                }
                let edits = match o {
                    Output::Rgbpx(n) => px.update(st, n, m),
                    Output::Farbwerk(n) => fw.update(st, n, m),
                };
                return Task::batch([self.edit(edits), then]);
            }
            Msg::Backups(m) => {
                if matches!(m, backups::Msg::Restore) {
                    self.dialog = None;
                    // A change that's still waiting would come after the restore and undo part
                    // of it.
                    self.turn += 1;
                    self.edits.clear();
                }
                let then = self.backups.update(m);
                return self.backup(then);
            }
            Msg::Strips(n, on) => return self.edit(rgbpx::switch_strips(n, on)),
            Msg::Brightness(n, v) => return self.edit(rgbpx::set_brightness(n, v)),
            Msg::Frame(now) => self.now = now,
            Msg::Clicked => return self.check_focus(),
            Msg::Tab(back) => {
                let go = if back {
                    operation::focus_previous()
                } else {
                    operation::focus_next()
                };
                return go.chain(self.check_focus());
            }
            Msg::Escape => {
                // Closing needs an answer to its question.
                if !matches!(self.dialog, Some(Dialog::CloseAnyway)) {
                    self.dialog = None;
                }
            }
            Msg::Focused(still) => {
                if !still {
                    let edits = self.typed();
                    return self.edit(edits);
                }
            }
            Msg::ApplyDue(turn) => {
                if turn == self.turn {
                    return self.save();
                }
            }
            Msg::Saved(r) => {
                let sent = self.saving.take().unwrap_or_default();
                match r {
                    Ok(_) if self.edits.is_empty() => {
                        self.say(format!(
                            "Applied {}.",
                            chrono::Local::now().format("%H:%M:%S")
                        ));
                        if self.closing {
                            return self.close();
                        }
                    }
                    // Changed again meanwhile: its own timer saves that, or closing does.
                    Ok(_) if self.closing => return self.save(),
                    Ok(_) => return self.apply_soon(),
                    Err(e) => {
                        // Kept, so the next change (or closing) tries them again.
                        for (path, value) in sent {
                            self.edits.entry(path).or_insert(value);
                        }
                        self.fail(format!("Not saved: {e}"));
                        if self.closing {
                            self.closing = false;
                            self.dialog = Some(Dialog::CloseAnyway);
                        }
                    }
                }
            }
            Msg::AskReset => self.dialog = Some(Dialog::ResetUsb),
            Msg::Reset(key, label) => {
                self.dialog = None;
                self.resetting = true;
                self.say(format!("Resetting the {label}…"));
                return Task::perform(plugin::usb_reset(key.clone()), move |r| {
                    Msg::ResetDone(key.clone(), label.clone(), r)
                });
            }
            Msg::ResetDone(key, label, r) => {
                self.resetting = false;
                match r {
                    Ok(()) => {
                        let msg = format!(
                            "Reset the {label}'s USB connection at {}; it's back on the bus.",
                            chrono::Local::now().format("%H:%M:%S")
                        );
                        // CoolerControl also reads these through liquidctl, which keeps reading
                        // the device's old hwmon entry until coolercontrold restarts.
                        if key == "d5next" || key == "farbwerk" {
                            self.dialog = Some(Dialog::ResetDone(msg.clone()));
                        }
                        self.say(msg);
                    }
                    Err(e) => self.fail(format!("USB reset failed: {e}")),
                }
            }
            Msg::CloseDialog => self.dialog = None,
            Msg::CloseRequested => {
                // A change made just before closing is saved first.
                let edits = self.typed();
                let _ = self.edit(edits); // saved below, not when its timer is due
                // The displays' are sent first; each answer comes back here while closing.
                if let Some(i) = self.displays.iter().position(display::Display::waiting) {
                    self.closing = true;
                    let ask = self.displays[i].send();
                    return self.display_do(i, ask);
                }
                if self.edits.is_empty() && self.saving.is_none() {
                    return self.close();
                }
                self.closing = true;
                return self.save();
            }
            Msg::CloseNow => return self.close(),
        }
        Task::none()
    }

    fn subscription(&self) -> Subscription<Msg> {
        let frames = self.frames().map_or(Subscription::none(), |every| {
            iced::time::every(every).map(Msg::Frame)
        });
        Subscription::batch([
            frames,
            event::listen_with(input),
            window::open_events().map(Msg::Opened),
            window::resize_events().map(|(_, s)| Msg::Resized(s)),
            window::close_requests().map(|_| Msg::CloseRequested),
            iced::time::every(Duration::from_secs(2)).map(|_| Msg::Refresh),
        ])
    }

    fn view(&self) -> Element<'_, Msg> {
        let now = self.state.as_ref().and_then(|s| s.ls_status.as_ref());
        let alarm = now.filter(|s| !s.active.is_empty()).map(|s| {
            let what = s.active.join(", ");
            container(text(format!(
                "⚠ LEAKSHIELD: {what} (fill level {:.1} %)",
                s.fill
            )))
            .width(Fill)
            .padding([8, 16])
            .style(container::danger)
        });
        let mut page = Column::new()
            .push(alarm)
            .push(tab_bar(&TABS, self.tab, Msg::Show));
        match self.tab {
            Tab::D5Next => page = page.push(tab_bar(&D5_TABS, self.d5_tab, Msg::ShowD5)),
            Tab::Leakshield => page = page.push(tab_bar(&LS_TABS, self.ls_tab, Msg::ShowLs)),
            Tab::Farbwerk => page = page.push(tab_bar(&FW_TABS, self.fw_tab, Msg::ShowFw)),
            _ => {}
        }
        // The two sensors report the tab's own height and the room it has, for fit().
        // A scrollable stretches its contents to its own height; the column keeps the tab's.
        let tab = column![
            sensor(container(self.tab_view()).width(Fill).padding(16)).on_resize(Msg::ContentSize)
        ];
        page = page
            .push(sensor(scrollable(tab).width(Fill).height(Fill)).on_resize(Msg::ViewportSize));
        if self.alarms_shown() {
            let bar = self.alarms.bar(now);
            page = page.push(bar.map(|b| container(b.map(Msg::Alarms)).padding([8, 16])));
        }
        let page = page.push(rule::horizontal(1)).push(self.bottom_bar());
        let page = sensor(page).on_resize(Msg::PageSize);
        match &self.dialog {
            None => page.into(),
            Some(d) => {
                let dialog = match d {
                    // These scroll their lists themselves, under a title that stays.
                    Dialog::Mode(_) => over(self.dialog_view(d), 600),
                    Dialog::Source(_) => over(self.dialog_view(d), 520),
                    _ => over(scrollable(self.dialog_view(d)).spacing(12).into(), 440),
                };
                stack![page, dialog].into()
            }
        }
    }

    /// seconds is the time for the animated LED rows.
    fn seconds(&self) -> f32 {
        self.now.duration_since(self.start).as_secs_f32()
    }

    fn tab_view(&self) -> Element<'_, Msg> {
        let Some(st) = &self.state else {
            return text("The settings show here once the Akvarell plugin answers.").into();
        };
        let soft = |d: Device| softsensors::view(st, d, move |i, id| Msg::Pick(d, i, id));
        match self.tab {
            Tab::D5Next if self.d5_tab == 2 => soft(Device::D5Next),
            Tab::Farbwerk if self.fw_tab == 4 => soft(Device::Farbwerk),
            Tab::Leakshield if self.ls_tab == LS_ALARMS => {
                self.alarms.view(st.ls_status.as_ref()).map(Msg::Alarms)
            }
            _ if self.display_shown().is_some() => {
                let i = self.display_shown().unwrap_or_default();
                self.displays[i]
                    .view(&st.readings)
                    .map(move |m| Msg::Screen(i, m))
            }
            _ if self.shown().is_some() => self.light_view(st),
            Tab::Backups => self.backups.view().map(Msg::Backups),
            _ => space().into(),
        }
    }

    fn light_view<'a>(&'a self, st: &'a plugin::State) -> Element<'a, Msg> {
        let (Some(o), Some(px), Some(fw)) = (self.shown(), &self.rgbpx, &self.farbwerk) else {
            return space().into();
        };
        let t = self.seconds();
        match o {
            Output::Rgbpx(n) => {
                let tab = px.view(st, n, t);
                column![tab.map(move |m| Msg::Light(o, m)), rgbpx::strips(st, n)]
                    .spacing(12)
                    .into()
            }
            Output::Farbwerk(n) => fw.view(st, n, t).map(move |m| Msg::Light(o, m)),
        }
    }

    /// list_view is a dialog with a list to choose from.
    fn list_view<'a>(
        &self,
        title: String,
        list: Element<'a, parts::Msg>,
        o: Output,
    ) -> Element<'a, Msg> {
        column![
            row![
                text(title).size(16),
                space().width(Fill),
                parts::icon_button(parts::CLOSE, "Close", Msg::CloseDialog)
            ]
            .align_y(Center),
            scrollable(list.map(move |m| Msg::Light(o, m)))
                .id(LIST)
                .spacing(10),
        ]
        .spacing(12)
        .into()
    }

    fn bottom_bar(&self) -> Element<'_, Msg> {
        let error = self.status.error;
        let status = text(&self.status.text).width(Fill).style(if error {
            parts::error
        } else {
            text::default
        });
        let can_reset =
            !self.resetting && self.state.as_ref().is_some_and(|s| !s.devices.is_empty());
        row![
            status,
            text("Theme"),
            pick_list(themes::ALL, Some(self.theme), Msg::Theme),
            button("Reset USB…")
                .style(button::danger)
                .on_press_maybe(can_reset.then_some(Msg::AskReset)),
            button("Reload")
                .style(button::secondary)
                .on_press(Msg::Reload),
        ]
        .spacing(12)
        .padding(12)
        .align_y(Center)
        .into()
    }

    fn dialog_view(&self, d: &Dialog) -> Element<'_, Msg> {
        let cancel = |label| {
            button(label)
                .style(button::secondary)
                .on_press(Msg::CloseDialog)
        };
        match d {
            Dialog::Mode(o) => {
                let (Some(st), Some(px), Some(fw)) = (&self.state, &self.rgbpx, &self.farbwerk)
                else {
                    return space().into();
                };
                let t = self.seconds();
                let (list, name) = match *o {
                    Output::Rgbpx(n) => (px.picker(st, n, t), OUTPUT_NAMES[n]),
                    Output::Farbwerk(n) => (fw.picker(st, n, t), OUTPUT_NAMES[3 + n]),
                };
                self.list_view(format!("Select LED mode: {name}"), list, *o)
            }
            Dialog::Source(n) => {
                let (Some(st), Some(px)) = (&self.state, &self.rgbpx) else {
                    return space().into();
                };
                let title = format!("Select data source: {}", OUTPUT_NAMES[*n]);
                self.list_view(title, px.source_picker(st, *n), Output::Rgbpx(*n))
            }
            Dialog::ResetUsb => {
                let mut c = column![
                    text("Reset USB").size(16),
                    text(
                        "Use this when a device stops responding. It drops off USB for a moment \
                         and comes back; its lighting may flicker."
                    ),
                ]
                .spacing(12);
                for d in self.state.iter().flat_map(|s| &s.devices) {
                    let label = if d.connected {
                        format!("Reset the {}", d.label)
                    } else {
                        format!("{} (not connected)", d.label)
                    };
                    c = c.push(
                        button(text(label))
                            .width(Fill)
                            .style(button::danger)
                            .on_press_maybe(
                                d.connected
                                    .then(|| Msg::Reset(d.key.clone(), d.label.clone())),
                            ),
                    );
                }
                c.push(cancel("Cancel")).into()
            }
            Dialog::Restore(taken) => column![
                text("Restore backup").size(16),
                text(format!("Restore the backup from {taken}?")),
                text(
                    "The plugin takes a backup of how things are now first, so this can be undone. \
                     Akvarell's settings and the devices' lighting, effects, ranges, brightness \
                     and Strips go back to the backup. The D5 Next's pump and fan settings stay as \
                     they are. If the LEAKSHIELD's alarms are different in the backup, your desktop \
                     asks for your password; without it they stay as they are."
                ),
                row![
                    button("Restore").on_press(Msg::Backups(backups::Msg::Restore)),
                    cancel("Cancel"),
                ]
                .spacing(12),
            ]
            .spacing(12)
            .into(),
            Dialog::ResetDone(msg) => column![
                text("Reset USB").size(16),
                text(msg.clone()),
                text(
                    "If CoolerControl's log then repeats \"some temp sensors cannot be read from \
                     aquacomputer_d5next kernel driver\" every second, restart CoolerControl. It \
                     keeps reading the device as it was before the reset."
                ),
                text("sudo systemctl restart coolercontrold").font(iced::Font::MONOSPACE),
                cancel("OK"),
            ]
            .spacing(12)
            .into(),
            Dialog::CloseAnyway => column![
                text("The last change wasn't saved").size(16),
                text(&self.status.text),
                row![
                    button("Close anyway")
                        .style(button::danger)
                        .on_press(Msg::CloseNow),
                    cancel("Keep open"),
                ]
                .spacing(12),
            ]
            .spacing(12)
            .into(),
        }
    }
}

/// The heights the window asked for, with when.
struct Asked(Vec<(f32, Instant)>);

#[derive(Debug, PartialEq)]
enum Came {
    /// The height asked for last.
    Newest,
    /// One asked for before that, within ECHO: a late answer.
    Older,
    /// One the window never asked for: dragged, maximized or tiled by the user.
    Other,
}

impl Asked {
    fn new(height: f32) -> Self {
        Asked(vec![(height, Instant::now())])
    }
    fn newest(&self) -> f32 {
        self.0.last().map_or(0.0, |a| a.0)
    }
    fn push(&mut self, height: f32, now: Instant) {
        // The one before counts from now on: that's when it stopped being the newest.
        if let Some(last) = self.0.last_mut() {
            last.1 = now;
        }
        self.0.push((height, now));
    }
    fn came(&mut self, height: f32, now: Instant) -> Came {
        let newest = self.0.len().saturating_sub(1);
        let mut i = 0;
        self.0.retain(|(_, at)| {
            i += 1;
            i > newest || now.duration_since(*at) < ECHO
        });
        let same = |h: f32| (h - height).abs() < 2.0;
        if same(self.newest()) {
            Came::Newest
        } else if self.0.iter().any(|a| same(a.0)) {
            Came::Older
        } else {
            Came::Other
        }
    }
}

/// fitted is the window's height for the one its contents need: at most `most`, but never below
/// floor (the user's own choice, which may be past `most`). It leaves a pixel to spare, because a
/// scaled display (125 %) rounds the height and a scroll bar would show.
fn fitted(needed: f32, most: f32, floor: f32) -> f32 {
    (needed.ceil() + 1.0).min(most).max(floor).max(MIN.height)
}

/// input is what the window itself does with clicks and keys.
fn input(e: Event, _: event::Status, _: window::Id) -> Option<Msg> {
    match e {
        Event::Mouse(mouse::Event::ButtonPressed(_)) => Some(Msg::Clicked),
        Event::Keyboard(keyboard::Event::KeyPressed {
            key: Key::Named(k),
            modifiers,
            ..
        }) => match k {
            Named::Tab => Some(Msg::Tab(modifiers.shift())),
            Named::Escape => Some(Msg::Escape),
            _ => None,
        },
        _ => None,
    }
}

/// A row of tabs, the shown one underlined (iced has no tab bar of its own).
fn tab_bar<'a, T: Copy + PartialEq + 'a>(
    tabs: &'a [(T, &'a str)],
    shown: T,
    on_press: impl Fn(T) -> Msg + 'a,
) -> Element<'a, Msg> {
    let tabs = tabs.iter().map(|&(t, label)| {
        let on = t == shown;
        let line = container(space().width(Fill).height(3)).style(move |th: &Theme| {
            if on {
                container::background(th.palette().primary)
            } else {
                container::Style::default()
            }
        });
        let b = button(text(label))
            .padding([7, 12])
            .style(button::text)
            .on_press(on_press(t));
        // As wide as the label, not the window.
        column![b, line].width(iced::Shrink).into()
    });
    column![
        Row::with_children(tabs).padding([0, 8]),
        rule::horizontal(1)
    ]
    .into()
}

/// A dialog in the middle of the window; what's behind it is dimmed and can't be clicked.
fn over<'a>(dialog: Element<'a, Msg>, width: u32) -> Element<'a, Msg> {
    let boxed = container(dialog)
        .style(container::bordered_box)
        .padding(20)
        .max_width(width);
    opaque(mouse_area(center(opaque(boxed)).padding(16).style(|_| {
        container::background(Color::BLACK.scale_alpha(0.55))
    })))
}

fn main() -> iced::Result {
    desktop::register();
    iced::application(App::new, App::update, App::view)
        .title("Akvarell Settings")
        .theme(|a: &App| a.theme.theme())
        .subscription(App::subscription)
        .default_font(iced::Font::DEFAULT)
        .settings(iced::Settings {
            default_text_size: 12.into(), // as large as the Qt window's,
            ..Default::default()
        })
        .window(window::Settings {
            size: Size::new(WIDTH, 560.0),
            min_size: Some(MIN),
            exit_on_close_request: false, // see CloseRequested
            icon: desktop::window_icon(),
            platform_specific: window::settings::PlatformSpecific {
                application_id: desktop::app_id().into(),
                ..Default::default()
            },
            ..Default::default()
        })
        .run()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn late_answers_are_not_drags() {
        let t = Instant::now();
        let ms = |n| t + Duration::from_millis(n);
        let mut a = Asked(vec![(560.0, t)]);
        a.push(541.0, ms(5000));
        // KDE on Wayland: the new height, the one before once more, then the new one again.
        assert_eq!(a.came(541.0, ms(5010)), Came::Newest);
        assert_eq!(a.came(560.0, ms(5020)), Came::Older);
        assert_eq!(a.came(541.0, ms(5030)), Came::Newest);
        // The user drags it, also to a height it had some time ago.
        assert_eq!(a.came(600.0, ms(5040)), Came::Other);
        assert_eq!(a.came(560.0, ms(9000)), Came::Other);
        assert_eq!(a.came(541.0, ms(9000)), Came::Newest);
    }

    #[test]
    fn fitting() {
        assert_eq!(fitted(500.4, 800.0, 0.0), 502.0);
        // At most the cap, but a height the user chose wins, and never under the minimum.
        assert_eq!(fitted(2000.0, 800.0, 0.0), 800.0);
        assert_eq!(fitted(500.0, 800.0, 900.0), 900.0);
        assert_eq!(fitted(100.0, 800.0, 0.0), MIN.height);
    }
}
