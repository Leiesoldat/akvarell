package aqua

// The backup options: all of Sanoid's policy options that apply to backup files (see the
// project's claude/backup-design.md), kept under "backup" in config.json. A missing option
// takes its value from the preset named by use_template, then from the defaults.

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// BackupLevels are the schedule levels, shortest first.
var BackupLevels = []string{"frequently", "hourly", "daily", "weekly", "monthly", "yearly"}

// BackupOptions are the backup options with every value filled in.
type BackupOptions struct {
	// Location of the backups ("" = "backups" in the plugin's folder). Set with sudo only, like
	// the scripts, and used only if just root can change it (see CheckBackupDir).
	Path string `json:"path"`
	// SkipUnchanged (Akvarell's own): a scheduled backup is skipped when it would hold the same
	// profile as the newest backup.
	SkipUnchanged bool   `json:"skip_unchanged"`
	UseTemplate   string `json:"use_template"`

	Autosnap  bool `json:"autosnap"`
	Autoprune bool `json:"autoprune"`

	FrequentPeriod int `json:"frequent_period"` // minutes
	Frequently     int `json:"frequently"`
	Hourly         int `json:"hourly"`
	Daily          int `json:"daily"`
	Weekly         int `json:"weekly"`
	Monthly        int `json:"monthly"`
	Yearly         int `json:"yearly"`

	HourlyMin   int `json:"hourly_min"`
	DailyHour   int `json:"daily_hour"`
	DailyMin    int `json:"daily_min"`
	WeeklyWday  int `json:"weekly_wday"` // 0 or 7 = Sunday, 1 = Monday, ...
	WeeklyHour  int `json:"weekly_hour"`
	WeeklyMin   int `json:"weekly_min"`
	MonthlyMday int `json:"monthly_mday"`
	MonthlyHour int `json:"monthly_hour"`
	MonthlyMin  int `json:"monthly_min"`
	YearlyMon   int `json:"yearly_mon"`
	YearlyMday  int `json:"yearly_mday"`
	YearlyHour  int `json:"yearly_hour"`
	YearlyMin   int `json:"yearly_min"`

	PruneDefer int `json:"prune_defer"` // % full before pruning starts (0 = always prune)

	// Scripts: names of files in the plugin folder's backup-scripts/ (see BackupScriptDir),
	// run as root, so only root can provide them.
	PreSnapshotScript       string `json:"pre_snapshot_script"`
	PostSnapshotScript      string `json:"post_snapshot_script"`
	PrePruningScript        string `json:"pre_pruning_script"`
	PruningScript           string `json:"pruning_script"`
	ScriptTimeout           int    `json:"script_timeout"` // seconds; <= 0 = no limit
	NoInconsistentSnapshot  bool   `json:"no_inconsistent_snapshot"`
	ForcePostSnapshotScript bool   `json:"force_post_snapshot_script"`

	Monitor         bool `json:"monitor"`
	MonitorDontWarn bool `json:"monitor_dont_warn"`
	MonitorDontCrit bool `json:"monitor_dont_crit"`

	FrequentlyWarn string `json:"frequently_warn"`
	FrequentlyCrit string `json:"frequently_crit"`
	HourlyWarn     string `json:"hourly_warn"`
	HourlyCrit     string `json:"hourly_crit"`
	DailyWarn      string `json:"daily_warn"`
	DailyCrit      string `json:"daily_crit"`
	WeeklyWarn     string `json:"weekly_warn"`
	WeeklyCrit     string `json:"weekly_crit"`
	MonthlyWarn    string `json:"monthly_warn"`
	MonthlyCrit    string `json:"monthly_crit"`
	YearlyWarn     string `json:"yearly_warn"`
	YearlyCrit     string `json:"yearly_crit"`

	CapacityWarn int `json:"capacity_warn"`
	CapacityCrit int `json:"capacity_crit"`

	// Templates are the user's own presets: option sets by name, for use_template.
	Templates map[string]map[string]json.RawMessage `json:"templates,omitempty"`
}

// DefaultBackupOptions are the defaults: Sanoid's, with the user's schedule (2026-12-21:
// 4 weekly and 6 monthly, the other levels off) and skip unchanged on.
func DefaultBackupOptions() BackupOptions {
	return BackupOptions{
		SkipUnchanged: true,
		Autosnap:      true, Autoprune: true,
		FrequentPeriod: 15, Weekly: 4, Monthly: 6,
		DailyHour: 23, DailyMin: 59,
		WeeklyWday: 1, WeeklyHour: 23, WeeklyMin: 30,
		MonthlyMday: 1,
		YearlyMon:   1, YearlyMday: 1,
		ScriptTimeout:  5,
		Monitor:        true,
		FrequentlyWarn: "0", FrequentlyCrit: "0",
		HourlyWarn: "90m", HourlyCrit: "360m",
		DailyWarn: "28h", DailyCrit: "32h",
		WeeklyWarn: "0", WeeklyCrit: "0",
		MonthlyWarn: "32d", MonthlyCrit: "40d",
		YearlyWarn: "0", YearlyCrit: "0",
		CapacityWarn: 80, CapacityCrit: 95,
	}
}

// BackupPresets are the built-in presets, after Sanoid's example templates.
var BackupPresets = map[string]map[string]any{
	"default":    {"frequently": 0, "hourly": 0, "daily": 0, "weekly": 4, "monthly": 6, "yearly": 0},
	"production": {"frequently": 0, "hourly": 36, "daily": 30, "weekly": 0, "monthly": 3, "yearly": 0},
	"backup":     {"frequently": 0, "hourly": 30, "daily": 90, "weekly": 0, "monthly": 12, "yearly": 0},
	"frequent":   {"frequently": 8, "hourly": 24, "daily": 7, "weekly": 4, "monthly": 6, "yearly": 1},
	"none":       {"autosnap": false, "autoprune": false, "monitor": false},
}

// ParseBackupOptions resolves the options in config.json's "backup" (raw, may be empty):
// the defaults, then the preset named by use_template (the user's own templates first, then
// the built-in ones), then the options set.
func ParseBackupOptions(raw json.RawMessage) (BackupOptions, error) {
	o := DefaultBackupOptions()
	if len(raw) == 0 {
		return o, nil
	}
	var set map[string]json.RawMessage
	if err := json.Unmarshal(raw, &set); err != nil {
		return o, fmt.Errorf("backup options: %w", err)
	}
	// The template's own name and the user's templates come first, to pick the preset.
	var head struct {
		UseTemplate string                                `json:"use_template"`
		Templates   map[string]map[string]json.RawMessage `json:"templates"`
	}
	_ = json.Unmarshal(raw, &head)
	if t := head.UseTemplate; t != "" {
		var preset []byte
		if user, ok := head.Templates[t]; ok {
			delete(user, "path") // the location is set on its own, never by a preset
			preset, _ = json.Marshal(user)
		} else if built, ok := BackupPresets[t]; ok {
			preset, _ = json.Marshal(built)
		} else {
			return o, fmt.Errorf("backup options: no preset %q", t)
		}
		if err := json.Unmarshal(preset, &o); err != nil {
			return o, fmt.Errorf("backup preset %q: %w", t, err)
		}
	}
	if err := json.Unmarshal(raw, &o); err != nil {
		return o, fmt.Errorf("backup options: %w", err)
	}
	return o, o.check()
}

// check reports values out of range.
func (o BackupOptions) check() error {
	var bad []string
	rng := func(name string, v, lo, hi int) {
		if v < lo || v > hi {
			bad = append(bad, fmt.Sprintf("%s %d (%d-%d)", name, v, lo, hi))
		}
	}
	for _, l := range BackupLevels {
		rng(l, o.Count(l), 0, 100000)
	}
	rng("frequent_period", o.FrequentPeriod, 1, 1440)
	rng("hourly_min", o.HourlyMin, 0, 59)
	rng("daily_hour", o.DailyHour, 0, 23)
	rng("daily_min", o.DailyMin, 0, 59)
	rng("weekly_wday", o.WeeklyWday, 0, 7)
	rng("weekly_hour", o.WeeklyHour, 0, 23)
	rng("weekly_min", o.WeeklyMin, 0, 59)
	rng("monthly_mday", o.MonthlyMday, 1, 31)
	rng("monthly_hour", o.MonthlyHour, 0, 23)
	rng("monthly_min", o.MonthlyMin, 0, 59)
	rng("yearly_mon", o.YearlyMon, 1, 12)
	rng("yearly_mday", o.YearlyMday, 1, 31)
	rng("yearly_hour", o.YearlyHour, 0, 23)
	rng("yearly_min", o.YearlyMin, 0, 59)
	rng("prune_defer", o.PruneDefer, 0, 100)
	rng("capacity_warn", o.CapacityWarn, 0, 100)
	rng("capacity_crit", o.CapacityCrit, 0, 100)
	for _, l := range BackupLevels {
		for _, kind := range []string{"warn", "crit"} {
			if _, err := ParseBackupAge(o.Threshold(l, kind)); err != nil {
				bad = append(bad, fmt.Sprintf("%s_%s: %v", l, kind, err))
			}
		}
	}
	for _, s := range []string{o.PreSnapshotScript, o.PostSnapshotScript, o.PrePruningScript, o.PruningScript} {
		if s != "" && (strings.ContainsAny(s, "/\\") || s == "." || s == "..") {
			bad = append(bad, fmt.Sprintf("script %q: give the name of a file in the backup-scripts folder", s))
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("backup options: %s", strings.Join(bad, "; "))
	}
	return nil
}

// Count is how many backups of level to keep (0 = the level is off).
func (o BackupOptions) Count(level string) int {
	switch level {
	case "frequently":
		return o.Frequently
	case "hourly":
		return o.Hourly
	case "daily":
		return o.Daily
	case "weekly":
		return o.Weekly
	case "monthly":
		return o.Monthly
	case "yearly":
		return o.Yearly
	}
	return 0
}

// Threshold is level's warn or crit age as set ("90m", "28h", "32d"; "0" = off).
func (o BackupOptions) Threshold(level, kind string) string {
	v := reflect.ValueOf(o)
	name := strings.ToUpper(level[:1]) + level[1:] + strings.ToUpper(kind[:1]) + kind[1:]
	if f := v.FieldByName(name); f.IsValid() {
		return f.String()
	}
	return "0"
}

// ParseBackupAge reads a monitoring age as Sanoid writes them: a number with s, m, h or d
// (a plain number is minutes; 0 = off).
func ParseBackupAge(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "0" {
		return 0, nil
	}
	unit := time.Minute
	switch s[len(s)-1] {
	case 's':
		unit, s = time.Second, s[:len(s)-1]
	case 'm':
		unit, s = time.Minute, s[:len(s)-1]
	case 'h':
		unit, s = time.Hour, s[:len(s)-1]
	case 'd':
		unit, s = 24*time.Hour, s[:len(s)-1]
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("bad age %q (a number with s, m, h or d)", s)
	}
	return time.Duration(n * float64(unit)), nil
}

// backupOptionsSudo are the options set only with sudo (akvarell backup set), never from the
// settings window or the plugin page, because root acts on them: which folder it writes to,
// and which scripts it runs.
var backupOptionsSudo = []string{"path", "pre_snapshot_script", "post_snapshot_script", "pre_pruning_script", "pruning_script"}

// BackupOptionNames lists the options by their config.json names, in the struct's order.
func BackupOptionNames() []string {
	t := reflect.TypeOf(BackupOptions{})
	var out []string
	for i := 0; i < t.NumField(); i++ {
		name := strings.Split(t.Field(i).Tag.Get("json"), ",")[0]
		if name != "" && name != "templates" {
			out = append(out, name)
		}
	}
	return out
}

// SetBackupOption returns the "backup" object raw with name set to the text value, checked
// against the option's type (and the result checked as a whole). value "" removes the option
// (back to the preset or default).
func SetBackupOption(raw json.RawMessage, name, value string) (json.RawMessage, error) {
	var field reflect.StructField
	found := false
	t := reflect.TypeOf(BackupOptions{})
	for i := 0; i < t.NumField(); i++ {
		if strings.Split(t.Field(i).Tag.Get("json"), ",")[0] == name && name != "templates" {
			field, found = t.Field(i), true
		}
	}
	if !found {
		names := BackupOptionNames()
		sort.Strings(names)
		return nil, fmt.Errorf("no backup option %q (options: %s)", name, strings.Join(names, ", "))
	}
	m := map[string]json.RawMessage{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
	}
	if value == "" {
		delete(m, name)
	} else {
		var v any
		switch field.Type.Kind() {
		case reflect.Bool:
			switch strings.ToLower(value) {
			case "yes", "true", "on", "1":
				v = true
			case "no", "false", "off", "0":
				v = false
			default:
				return nil, fmt.Errorf("%s: %q isn't yes / no", name, value)
			}
		case reflect.Int:
			n, err := strconv.Atoi(value)
			if err != nil {
				return nil, fmt.Errorf("%s: %q isn't a whole number", name, value)
			}
			v = n
		default:
			v = value
		}
		b, _ := json.Marshal(v)
		m[name] = b
	}
	out, _ := json.Marshal(m)
	if _, err := ParseBackupOptions(out); err != nil {
		return nil, err
	}
	return out, nil
}

// KeepSudoOptions is the backup options incoming (from the settings window or the plugin page)
// with the options only sudo may set (backupOptionsSudo) as they are in cur (the file), in the
// user's presets too. Either may be empty.
func KeepSudoOptions(cur, incoming json.RawMessage) json.RawMessage {
	in := map[string]json.RawMessage{}
	if len(incoming) > 0 && json.Unmarshal(incoming, &in) != nil {
		return cur // not an object: keep the file's options
	}
	old := map[string]json.RawMessage{}
	if len(cur) > 0 {
		_ = json.Unmarshal(cur, &old)
	}
	// Names are compared as encoding/json matches them to the options: in any letter case.
	keep := func(in, old map[string]json.RawMessage) {
		for k := range in {
			if isSudoOption(k) {
				delete(in, k)
			}
		}
		for k, v := range old {
			if isSudoOption(k) {
				in[k] = v
			}
		}
	}
	keep(in, old)
	var presets, oldPresets map[string]map[string]json.RawMessage
	for k, v := range in {
		if !strings.EqualFold(k, "templates") {
			continue
		}
		delete(in, k)
		if k == "templates" && json.Unmarshal(v, &presets) != nil {
			presets = nil // not presets: left out
		}
	}
	_ = json.Unmarshal(old["templates"], &oldPresets)
	for name, p := range presets {
		if p == nil {
			delete(presets, name)
			continue
		}
		keep(p, oldPresets[name])
	}
	if len(presets) > 0 {
		in["templates"], _ = json.Marshal(presets)
	}
	if len(in) == 0 {
		return nil
	}
	out, _ := json.Marshal(in)
	return out
}

func isSudoOption(name string) bool {
	return slices.ContainsFunc(backupOptionsSudo, func(o string) bool { return strings.EqualFold(o, name) })
}

// BackupPathSet is the location in the "backup" object raw ("" = the default).
func BackupPathSet(raw json.RawMessage) string {
	var o struct {
		Path string `json:"path"`
	}
	_ = json.Unmarshal(raw, &o)
	return o.Path
}

// BackupOp is a backup action from the settings window or the plugin page.
type BackupOp struct {
	At      int64           `json:"at,omitempty"` // the page's request time (ms), echoed
	Action  string          `json:"action"`       // status, now, restore, set
	File    string          `json:"file,omitempty"`
	Options json.RawMessage `json:"options,omitempty"` // "set": the whole "backup" object
}

// BackupReply answers a BackupOp: always the status, options and list, plus the action's result.
type BackupReply struct {
	At      int64           `json:"at,omitempty"`
	OK      bool            `json:"ok"`
	Error   string          `json:"error,omitempty"`
	Message string          `json:"message,omitempty"`
	Status  BackupStatus    `json:"status"`
	Options BackupOptions   `json:"options"`       // resolved, every value filled in
	Set     json.RawMessage `json:"set,omitempty"` // the options as set (what the user changed)
	List    []BackupFile    `json:"list"`
	Presets []string        `json:"presets"`
	Scripts []string        `json:"scripts"` // files in the scripts folder, for showing
	Restore *RestoreResult  `json:"restore,omitempty"`
}
