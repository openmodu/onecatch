package mobile

import (
	"maps"
	"path/filepath"
	"strings"

	"github.com/openmodu/onecatch/pkg/localfile"
)

const mobilePrefsFilename = "mobile-prefs.json"

type mobilePrefs struct {
	Theme             string          `json:"theme,omitempty"` // "", "dark", "light"
	LastDeviceID      string          `json:"lastDeviceId,omitempty"`
	CollapsedProjects map[string]bool `json:"collapsedProjects,omitempty"`
	LastHarness       string          `json:"lastHarness,omitempty"`
}

func mobilePrefsPath(root string) string {
	root = strings.TrimSpace(root)
	if root == "" {
		return ""
	}
	return filepath.Join(root, mobilePrefsFilename)
}

func loadMobilePrefs(root string) mobilePrefs {
	path := mobilePrefsPath(root)
	if path == "" {
		return mobilePrefs{}
	}
	var p mobilePrefs
	if err := localfile.ReadJSON(path, &p); err != nil {
		return mobilePrefs{}
	}
	p.Theme = strings.ToLower(strings.TrimSpace(p.Theme))
	if p.Theme != "dark" && p.Theme != "light" {
		p.Theme = ""
	}
	p.LastDeviceID = strings.TrimSpace(p.LastDeviceID)
	p.LastHarness = strings.TrimSpace(p.LastHarness)
	return p
}

func resolveDarkTheme(savedTheme string, systemDark bool) bool {
	switch strings.ToLower(strings.TrimSpace(savedTheme)) {
	case "dark":
		return true
	case "light":
		return false
	default:
		return systemDark
	}
}

func (a *client) savePrefs() {
	if a.prefsPath == "" {
		return
	}
	p := mobilePrefs{
		Theme:        a.prefs.Theme,
		LastDeviceID: a.prefs.LastDeviceID,
		LastHarness:  a.prefs.LastHarness,
	}
	if len(a.collapsedProjects) > 0 {
		collapsed := make(map[string]bool)
		for k, v := range a.collapsedProjects {
			if v {
				collapsed[k] = true
			}
		}
		if len(collapsed) > 0 {
			p.CollapsedProjects = collapsed
		}
	}
	a.prefs = p
	path := a.prefsPath
	snapshot := p
	if snapshot.CollapsedProjects != nil {
		snapshot.CollapsedProjects = maps.Clone(snapshot.CollapsedProjects)
	}
	_ = localfile.WriteJSONAtomic(path, snapshot)
}
