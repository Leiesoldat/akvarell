//! The "Software sensors" tabs: what the plugin feeds the D5 Next's eight and the Farbwerk's four
//! software sensors. Saved as settings "soft_sensors": {"d5next": [ids...], "farbwerk": [...]}
//! ("" = unset).
use crate::plugin::{Source, State};
use iced::font::{Font, Weight};
use iced::widget::{Column, column, pick_list, row, text};
use iced::{Center, Element, Fill};
use serde_json::{Map, Value, json};
use std::fmt;

#[derive(Debug, Clone, Copy, PartialEq)]
pub enum Device {
    D5Next,
    Farbwerk,
}

impl Device {
    pub fn key(self) -> &'static str {
        match self {
            Device::D5Next => "d5next",
            Device::Farbwerk => "farbwerk",
        }
    }
    fn count(self) -> usize {
        match self {
            Device::D5Next => 8,
            Device::Farbwerk => 4,
        }
    }
    fn intro(self) -> &'static str {
        match self {
            Device::D5Next => {
                "The plugin sends these to the D5 Next once a second. Effects on the pump ring and \
                 the RGBpx LED can follow them as Soft. Sensor 1–8 under Select data source. The \
                 D5 Next keeps a value about 15 seconds, so a sensor goes back to unset when its \
                 source has no reading or the plugin stops."
            }
            Device::Farbwerk => {
                "The plugin sends these to the Farbwerk once a second; its Software Sensor 1–4 \
                 modes follow them. While an output is in System Load, software sensor 3 carries \
                 the CPU load instead, and while one is in Gaming Load, software sensor 4 carries \
                 the GPU load."
            }
        }
    }
}

/// A choice in a sensor's list. Only the ID counts when comparing: the reading keeps changing.
#[derive(Debug, Clone)]
pub struct Item {
    pub id: String,
    text: String,
}
impl PartialEq for Item {
    fn eq(&self, o: &Self) -> bool {
        self.id == o.id
    }
}
impl fmt::Display for Item {
    fn fmt(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str(&self.text)
    }
}

/// ids are the device's sources in the settings, one per sensor.
pub fn ids(settings: &Map<String, Value>, d: Device) -> Vec<String> {
    let set = settings.get("soft_sensors").and_then(|s| s.get(d.key()));
    (0..d.count())
        .map(|i| {
            set.and_then(|a| a.get(i))
                .and_then(Value::as_str)
                .unwrap_or("")
                .to_string()
        })
        .collect()
}

/// with_choice is the device's setting with sensor i's source changed.
pub fn with_choice(settings: &Map<String, Value>, d: Device, i: usize, id: String) -> Value {
    let mut v = ids(settings, d);
    v[i] = id;
    json!(v)
}

fn item(id: &str, sources: &[Source]) -> Item {
    let text = if id.is_empty() {
        "None (unset)".to_string()
    } else {
        match sources.iter().find(|s| s.id == id) {
            None => format!("{id} (not found)"),
            Some(Source {
                label,
                value: Some(v),
                ..
            }) => format!("{label}: {v:.1} °C"),
            Some(s) => format!("{}: no reading", s.label),
        }
    };
    Item {
        id: id.to_string(),
        text,
    }
}

fn items(selected: &str, sources: &[Source]) -> Vec<Item> {
    let mut v = vec![item("", sources)];
    v.extend(sources.iter().map(|s| item(&s.id, sources)));
    if !v.iter().any(|i| i.id == selected) {
        v.push(item(selected, sources)); // a sensor that isn't there now
    }
    v
}

pub fn view<'a, M: Clone + 'a>(
    st: &'a State,
    d: Device,
    on_pick: impl Fn(usize, String) -> M + Copy + 'a,
) -> Element<'a, M> {
    let bold = Font {
        weight: Weight::Bold,
        ..Font::DEFAULT
    };
    let line = |a: Element<'a, M>, b: Element<'a, M>, c: Element<'a, M>| {
        row![
            iced::widget::container(a).width(150),
            iced::widget::container(b).width(Fill),
            iced::widget::container(c).width(170),
        ]
        .spacing(12)
        .align_y(Center)
    };
    let mut rows = Column::new().spacing(8).push(line(
        text("Sensor").font(bold).into(),
        text("Source").font(bold).into(),
        text("Sent").font(bold).into(),
    ));
    let fed = st.soft_fed.get(d.key());
    let mut taken = vec![];
    for (i, id) in ids(&st.settings, d).into_iter().enumerate() {
        let v = fed.and_then(|f| f.get(i)).copied().flatten();
        let mut sent = v.map_or("- - -".to_string(), |v| format!("{v:.1} °C"));
        if d == Device::Farbwerk
            && let Some(load) = st.farbwerk_loads.get(&(i + 1).to_string())
        {
            let busy = v.is_some_and(|v| v > 0.0);
            sent = format!("{load} ({})", if busy { "busy" } else { "idle" });
            taken.push(format!("software sensor {} carries {load}", i + 1));
        }
        let list = pick_list(
            items(&id, &st.soft_sources),
            Some(item(&id, &st.soft_sources)),
            move |it: Item| on_pick(i, it.id),
        )
        .width(Fill);
        rows = rows.push(line(
            text(format!("Software sensor {}", i + 1)).into(),
            list.into(),
            text(sent).into(),
        ));
    }
    let mut all = column![text(d.intro()), rows].spacing(16);
    if !taken.is_empty() {
        all = all.push(text(format!(
            "A Farbwerk output is in a load mode, so {} (0 idle / 100 busy) instead of its source \
             until no output uses it.",
            taken.join(" and ")
        )));
    }
    all.into()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn choices() {
        let s = json!({"soft_sensors": {"d5next": ["cputemp", "gone"]}});
        let s = s.as_object().unwrap();
        assert_eq!(ids(s, Device::D5Next)[..3], ["cputemp", "gone", ""]);
        assert_eq!(ids(s, Device::Farbwerk), ["", "", "", ""]);
        assert_eq!(
            with_choice(s, Device::Farbwerk, 1, "gputemp".into()),
            json!(["", "gputemp", "", ""])
        );
        let src = [Source {
            id: "cputemp".into(),
            label: "CPU temperature".into(),
            value: Some(45.25),
        }];
        let texts: Vec<_> = items("gone", &src).iter().map(Item::to_string).collect();
        assert_eq!(
            texts,
            [
                "None (unset)",
                "CPU temperature: 45.2 °C",
                "gone (not found)"
            ]
        );
        assert_eq!(items("cputemp", &src).len(), 2);
    }
}
