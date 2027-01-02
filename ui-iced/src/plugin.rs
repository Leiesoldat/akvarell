//! The settings socket (/run/akvarell-ui.sock; see internal/service/uisock.go): one JSON object
//! per line each way.
use base64::Engine;
use serde::Deserialize;
use serde_json::{Map, Value, json};
use std::collections::BTreeMap;
use std::io::{BufRead, BufReader, Write};
use std::os::unix::net::UnixStream;
use std::path::Path;
use std::time::Duration;

/// What "get" answers, as far as this window uses it.
#[derive(Debug, Clone, Default, Deserialize)]
pub struct State {
    #[serde(default)]
    pub settings: Map<String, Value>,
    #[serde(default)]
    pub devices: Vec<Device>,
    #[serde(default)]
    pub soft_sources: Vec<Source>,
    /// What the plugin last sent each device's software sensors.
    #[serde(default)]
    pub soft_fed: BTreeMap<String, Vec<Option<f64>>>,
    /// Farbwerk software sensors a load mode has taken over, by number ("3": "System Load").
    #[serde(default)]
    pub farbwerk_loads: BTreeMap<String, String>,
    #[serde(default)]
    pub outputs: Vec<Output>,
    #[serde(default)]
    pub readings: BTreeMap<String, Reading>,
    /// CoolerControl's last lighting per output, which an output not set here follows.
    #[serde(default)]
    pub coolercontrol: BTreeMap<String, Lighting>,
    /// The D5 Next's brightness (%) as the plugin knows it.
    #[serde(default)]
    pub d5_brightness_now: Option<i64>,
    /// The LEAKSHIELD's Strips switch and brightness as set on it, if it's connected.
    #[serde(default)]
    pub ls_strips_now: Option<bool>,
    #[serde(default)]
    pub ls_brightness_now: Option<i64>,
    /// What the LEAKSHIELD reports now (absent if it isn't known).
    #[serde(default)]
    pub ls_status: Option<LsStatus>,
}

/// A lighting output and the modes it has.
#[derive(Debug, Clone, Default, Deserialize)]
pub struct LsStatus {
    /// The fill level in %.
    #[serde(default)]
    pub fill: f64,
    /// The active alarms' names.
    #[serde(default)]
    pub active: Vec<String>,
}

#[derive(Debug, Clone, Deserialize)]
pub struct Output {
    pub key: String,
    #[serde(default)]
    pub modes: Vec<Mode>,
    /// Modes aquasuite has that need data from the PC: only shown, grayed out.
    #[serde(default)]
    pub unavailable: Vec<Mode>,
    /// What its effects can follow.
    #[serde(default)]
    pub sources: Vec<DataSource>,
}

#[derive(Debug, Clone, Deserialize)]
pub struct DataSource {
    /// A reading's name.
    pub name: String,
    pub label: String,
    #[serde(default)]
    pub unit: String,
    /// Its default range, and what a range can be set to.
    pub from: i64,
    pub to: i64,
    pub min: i64,
    pub max: i64,
}

#[derive(Debug, Clone, Deserialize)]
pub struct Mode {
    pub name: String,
    pub label: String,
    /// How many colors it takes.
    #[serde(default)]
    pub min: usize,
    #[serde(default)]
    pub max: usize,
    /// "temp": the colors follow a temperature (source: a reading's name).
    #[serde(default)]
    pub kind: String,
    #[serde(default)]
    pub source: String,
    #[serde(default)]
    pub desc: String,
    /// Colors with a fixed role (idle, busy) and what they are by default.
    #[serde(default)]
    pub defaults: Vec<String>,
    #[serde(default)]
    pub color_labels: Vec<String>,
    /// It follows a data source, so Attenuation can be set.
    #[serde(default)]
    pub attenuation: bool,
    /// Its settings, if they can be set.
    #[serde(default)]
    pub effect: Option<Effect>,
}

/// An effect's settings as aquasuite has them (aqua.EffectDef).
#[derive(Debug, Clone, Default, Deserialize)]
pub struct Effect {
    #[serde(default)]
    pub color_list: Option<ColorList>,
    /// The list's colors are ranges of the data source, with limits between them.
    #[serde(default)]
    pub limits: Option<Limits>,
    #[serde(default)]
    pub colors: Vec<EffectColor>,
    #[serde(default)]
    pub settings: Vec<EffectSetting>,
    #[serde(default)]
    pub switches: Vec<EffectSwitch>,
    #[serde(default)]
    pub reverse: bool,
    /// The switch Reverse direction comes before ("": it comes last).
    #[serde(default)]
    pub reverse_before: String,
    #[serde(default)]
    pub datasource: bool,
    /// Colors and settings shown only while a switch is on.
    #[serde(default)]
    pub needs: BTreeMap<String, String>,
    /// A switch per range, shown with it.
    #[serde(default)]
    pub range_switches: Vec<String>,
    /// What the two "Control ... by data source" switches control ("": there's none).
    #[serde(default)]
    pub controls: [String; 2],
}

#[derive(Debug, Clone, Deserialize)]
pub struct ColorList {
    pub label: String,
    #[serde(default)]
    pub min: usize,
    pub max: usize,
    pub default: Vec<String>,
}

#[derive(Debug, Clone, Deserialize)]
pub struct Limits {
    pub default: Vec<i64>,
    pub default_range: [i64; 2],
}

#[derive(Debug, Clone, Deserialize)]
pub struct EffectColor {
    pub key: String,
    pub label: String,
    pub default: String,
}

#[derive(Debug, Clone, Deserialize)]
pub struct EffectSetting {
    pub key: String,
    pub label: String,
    pub min: i64,
    pub max: i64,
    pub default: i64,
}

#[derive(Debug, Clone, Deserialize)]
pub struct EffectSwitch {
    pub key: String,
    pub label: String,
    #[serde(default)]
    pub default: bool,
}

#[derive(Debug, Clone, Deserialize)]
pub struct Reading {
    pub value: Option<f64>,
    #[serde(default)]
    pub unit: String,
    #[serde(default)]
    pub label: String,
}

#[derive(Debug, Clone, Default, Deserialize)]
pub struct Lighting {
    #[serde(default)]
    pub mode: String,
    #[serde(default)]
    pub colors: Vec<String>,
    /// The effect's settings, as the plugin has them (aqua.EffectParams).
    #[serde(default)]
    pub effect: Value,
}

impl State {
    pub fn output(&self, key: &str) -> Option<&Output> {
        self.outputs.iter().find(|o| o.key == key)
    }
    /// setting is the value at a place in the settings, if it's set.
    pub fn setting(&self, path: &[&str]) -> Option<&Value> {
        let (first, rest) = path.split_first()?;
        rest.iter()
            .try_fold(self.settings.get(*first)?, |v, k| v.get(k))
    }
}

#[derive(Debug, Clone, Deserialize)]
pub struct Device {
    pub key: String,
    pub label: String,
    #[serde(default)]
    pub connected: bool,
}

#[derive(Debug, Clone, Deserialize)]
pub struct Source {
    pub id: String,
    pub label: String,
    pub value: Option<f64>,
}

/// Changed settings, by their place in the settings (such as soft_sensors / d5next). Null takes
/// a setting out.
pub type Edits = BTreeMap<Vec<String>, Value>;

fn socket_path() -> String {
    if let Ok(p) = std::env::var("AKVARELL_UI_SOCKET")
        && !p.is_empty()
    {
        return p;
    }
    // The host path, then the host path as a distrobox container sees it.
    let paths = ["/run/akvarell-ui.sock", "/run/host/run/akvarell-ui.sock"];
    paths
        .into_iter()
        .find(|p| Path::new(p).exists())
        .unwrap_or(paths[0])
        .to_string()
}

fn call(path: &str, req: &Value, answer: Duration) -> Result<Value, String> {
    let io = |e: std::io::Error| match e.kind() {
        std::io::ErrorKind::WouldBlock | std::io::ErrorKind::TimedOut => {
            "No answer from the Akvarell plugin".to_string()
        }
        _ => format!("The connection to the Akvarell plugin broke off ({e})"),
    };
    let mut s = UnixStream::connect(path).map_err(|e| {
        format!(
            "Can't reach the Akvarell plugin ({e}). Is CoolerControl running with Akvarell installed?"
        )
    })?;
    s.set_read_timeout(Some(answer)).map_err(io)?;
    s.set_write_timeout(Some(Duration::from_secs(2)))
        .map_err(io)?;
    s.write_all(format!("{req}\n").as_bytes()).map_err(io)?;
    let mut line = String::new();
    BufReader::new(s).read_line(&mut line).map_err(io)?;
    let v: Value = serde_json::from_str(&line)
        .map_err(|_| "Bad answer from the Akvarell plugin".to_string())?;
    if v["ok"].as_bool() != Some(true) {
        return Err(v["error"].as_str().unwrap_or("Request failed").to_string());
    }
    Ok(v)
}

fn get_from(path: &str) -> Result<State, String> {
    let v = call(path, &json!({"op": "get"}), Duration::from_secs(5))?;
    serde_json::from_value(v).map_err(|e| format!("Bad answer from the Akvarell plugin ({e})"))
}

fn save_to(path: &str, edits: &Edits) -> Result<Map<String, Value>, String> {
    // Into the settings as they are now, not as they were when the window loaded them: the plugin
    // page may have changed something else since.
    let mut settings = get_from(path)?.settings;
    apply(&mut settings, edits);
    call(
        path,
        &json!({"op": "set", "settings": settings}),
        Duration::from_secs(5),
    )?;
    Ok(settings)
}

/// apply puts the edits into the settings and leaves everything else as it is.
pub fn apply(settings: &mut Map<String, Value>, edits: &Edits) {
    for (path, value) in edits {
        let Some((last, folders)) = path.split_last() else {
            continue;
        };
        let mut at = &mut *settings;
        for f in folders {
            let next = at.entry(f.clone()).or_insert_with(|| json!({}));
            if !next.is_object() {
                *next = json!({});
            }
            at = next.as_object_mut().expect("made an object above");
        }
        if value.is_null() {
            at.remove(last);
        } else {
            at.insert(last.clone(), value.clone());
        }
    }
}

async fn background<T: Send + 'static>(
    f: impl FnOnce() -> Result<T, String> + Send + 'static,
) -> Result<T, String> {
    tokio::task::spawn_blocking(f)
        .await
        .unwrap_or_else(|e| Err(e.to_string()))
}

pub async fn get() -> Result<State, String> {
    background(|| get_from(&socket_path())).await
}

/// save applies the edits to the plugin's current settings and returns the result.
pub async fn save(edits: Edits) -> Result<Map<String, Value>, String> {
    background(move || save_to(&socket_path(), &edits)).await
}

/// usb_reset resets a device's USB connection; the plugin answers once it's back on the bus.
pub async fn usb_reset(key: String) -> Result<(), String> {
    background(move || {
        let req = json!({"op": "usb_reset", "device": key});
        call(&socket_path(), &req, Duration::from_secs(25)).map(|_| ())
    })
    .await
}

/// A little longer than the plugin leaves the password dialog open (approvalTime).
const PASSWORD: Duration = Duration::from_secs(150);

/// alarms reads the LEAKSHIELD's alarm settings, or changes some ("name=value") and reads them
/// back. A change waits for the password.
pub async fn alarms(changes: Vec<String>) -> Result<Vec<crate::alarms::Item>, String> {
    background(move || {
        let (req, wait) = if changes.is_empty() {
            (json!({"op": "alarms"}), Duration::from_secs(10))
        } else {
            (json!({"op": "alarms_set", "changes": changes}), PASSWORD)
        };
        let mut v = call(&socket_path(), &req, wait)?;
        serde_json::from_value(v["alarms"].take())
            .map_err(|e| format!("Bad answer from the Akvarell plugin ({e})"))
    })
    .await
}

/// display sends one of the Display tabs' requests; `part` is what's wanted of the answer.
pub async fn display<T: serde::de::DeserializeOwned + Send + 'static>(
    req: Value,
    part: &'static str,
) -> Result<T, String> {
    background(move || {
        let mut v = call(&socket_path(), &req, Duration::from_secs(10))?;
        serde_json::from_value(v[part].take())
            .map_err(|e| format!("Bad answer from the Akvarell plugin ({e})"))
    })
    .await
}

/// The plugin takes a little more than this, in base64.
const IMAGE_MAX: u64 = 8_000_000;

/// image asks for an image file and has the plugin fit it to this icon or logo: its brightness,
/// pixel by pixel. None: no file was chosen.
pub async fn image(
    device: &'static str,
    name: String,
) -> Result<Option<crate::canvases::Picture>, String> {
    let file = rfd::AsyncFileDialog::new()
        .set_title("Choose an image")
        .add_filter("Images", &["png", "jpg", "jpeg", "gif"])
        .pick_file()
        .await;
    let Some(file) = file else { return Ok(None) };
    let path = file.path().to_path_buf();
    let req = background(move || {
        let meta = std::fs::metadata(&path).map_err(|e| e.to_string())?;
        if !meta.is_file() || meta.len() > IMAGE_MAX {
            return Err("it's larger than 8 MB".into());
        }
        let image = base64::engine::general_purpose::STANDARD
            .encode(std::fs::read(&path).map_err(|e| e.to_string())?);
        Ok(json!({"op": "display_image", "device": device, "name": name, "image": image}))
    })
    .await?;
    display(req, "gray").await.map(Some)
}

/// backup sends one of the Backups tab's requests. The devices are read and written for it.
pub async fn backup(op: Value) -> Result<Box<crate::backups::Reply>, String> {
    background(move || {
        // A restore that changes the LEAKSHIELD's alarms asks for the password.
        let wait = if op["action"] == "restore" {
            PASSWORD + Duration::from_secs(30)
        } else {
            Duration::from_secs(30)
        };
        let req = json!({"op": "backup", "backup": op});
        let mut v = call(&socket_path(), &req, wait)?;
        serde_json::from_value(v["backup"].take())
            .map_err(|e| format!("Bad answer from the Akvarell plugin ({e})"))
    })
    .await
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::os::unix::net::UnixListener;

    fn edit(path: &[&str], v: Value) -> Edits {
        Edits::from([(path.iter().map(|s| s.to_string()).collect(), v)])
    }

    #[test]
    fn apply_leaves_the_rest_alone() {
        let mut s = json!({"d5_brightness": 40, "soft_sensors": {"farbwerk": ["cputemp"]}, "new_in_a_later_version": 1});
        apply(
            s.as_object_mut().unwrap(),
            &edit(&["soft_sensors", "d5next"], json!(["gputemp"])),
        );
        assert_eq!(
            s,
            json!({"d5_brightness": 40, "soft_sensors": {"farbwerk": ["cputemp"], "d5next": ["gputemp"]}, "new_in_a_later_version": 1})
        );
    }

    #[test]
    fn apply_takes_out_nulls() {
        let mut s = json!({"lighting": {"fw1": {"mode": "off"}, "fw2": {"mode": "static"}}});
        let o = s.as_object_mut().unwrap();
        apply(o, &edit(&["lighting", "fw1"], Value::Null));
        apply(o, &edit(&["lighting", "fw3"], Value::Null));
        assert_eq!(s, json!({"lighting": {"fw2": {"mode": "static"}}}));
    }

    #[test]
    fn apply_makes_missing_sections() {
        let mut s = Map::new();
        apply(&mut s, &edit(&["soft_sensors", "d5next"], json!([])));
        assert_eq!(Value::Object(s), json!({"soft_sensors": {"d5next": []}}));
    }

    /// A stand-in for the plugin: answers one request per connection.
    fn stand_in(
        name: &str,
        answers: Vec<&'static str>,
    ) -> (String, std::thread::JoinHandle<Vec<Value>>) {
        let path =
            std::env::temp_dir().join(format!("akvarell-test-{}-{name}", std::process::id()));
        let _ = std::fs::remove_file(&path);
        let l = UnixListener::bind(&path).unwrap();
        let p = path.to_str().unwrap().to_string();
        let t = std::thread::spawn(move || {
            let mut asked = vec![];
            for a in answers {
                let (mut c, _) = l.accept().unwrap();
                let mut line = String::new();
                BufReader::new(c.try_clone().unwrap())
                    .read_line(&mut line)
                    .unwrap();
                asked.push(serde_json::from_str(&line).unwrap());
                writeln!(c, "{a}").unwrap();
            }
            let _ = std::fs::remove_file(&path);
            asked
        });
        (p, t)
    }

    #[test]
    fn save_keeps_what_changed_elsewhere() {
        let (p, t) = stand_in(
            "save",
            vec![
                r#"{"ok":true,"settings":{"d5_brightness":55}}"#,
                r#"{"ok":true}"#,
            ],
        );
        save_to(&p, &edit(&["soft_sensors", "d5next"], json!(["cputemp"]))).unwrap();
        let asked = t.join().unwrap();
        assert_eq!(
            asked[1],
            json!({"op": "set", "settings": {"d5_brightness": 55, "soft_sensors": {"d5next": ["cputemp"]}}})
        );
    }

    #[test]
    fn errors_are_told() {
        let (p, t) = stand_in("err", vec![r#"{"ok":false,"error":"bad settings: x"}"#]);
        assert_eq!(get_from(&p).unwrap_err(), "bad settings: x");
        t.join().unwrap();
        assert!(
            get_from("/nonexistent/akvarell.sock")
                .unwrap_err()
                .starts_with("Can't reach the Akvarell plugin")
        );
    }
}
