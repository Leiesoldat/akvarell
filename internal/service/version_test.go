package service

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// A build from source shows the version of the release it belongs to: the manifest (which
// CoolerControl shows), the plugin and the changelog's newest entry agree.
func TestVersion(t *testing.T) {
	find := func(file, re string) string {
		b, err := os.ReadFile("../../" + file)
		if err != nil {
			t.Fatal(err)
		}
		m := regexp.MustCompile(`(?m)` + re).FindSubmatch(b)
		if m == nil {
			t.Fatalf("no version in %s", file)
		}
		return string(m[1])
	}
	if v := find("manifest.toml", `^version = "(.*)"`); v != pluginVersion {
		t.Errorf("manifest.toml says %s, the plugin %s", v, pluginVersion)
	}
	if v := find("CHANGELOG.md", `^## (\S+)`); v != strings.TrimSuffix(pluginVersion, "-dev") {
		t.Errorf("CHANGELOG.md's newest is %s, the plugin %s", v, pluginVersion)
	}
}
