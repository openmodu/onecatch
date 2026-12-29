package mobile

import (
	"maps"
	"path/filepath"
	"strings"

	"github.com/openmodu/onecatch/pkg/localfile"
)

const mobilePrefsFilename = "mobile-prefs.json"

type mobilePrefs struct {
	ProjectNames      map[string]map[string]string `json:"projectNames,omitempty"`
	Theme             string                       `json:"theme,omitempty"` // "", "dark", "light"
	Mode              string                       `json:"mode,omitempty"`  // "", "team"
	LastDeviceID      string                       `json:"lastDeviceId,omitempty"`
	CollapsedProjects map[string]bool              `json:"collapsedProjects,omitempty"`
	LastHarness       string                       `json:"lastHarness,omitempty"`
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
	if strings.ToLower(strings.TrimSpace(p.Mode)) == "team" {
		p.Mode = "team"
	} else {
		p.Mode = ""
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

func (a *client) savePrefs() error {
	if a.prefsPath == "" {
		return nil
	}
	p := mobilePrefs{
		ProjectNames: a.prefs.ProjectNames,
		Theme:        a.prefs.Theme,
		Mode:         a.prefs.Mode,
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
	return localfile.WriteJSONAtomic(path, snapshot)
}

// Remember labels only. Cached projects must not become available targets
// for new tasks while the host is unreachable.
func (a *client) rememberProjectNames() {
	names := make(map[string]string)
	for _, p := range a.host.Projects {
		if name := strings.TrimSpace(p.Name); name != "" && name != p.ID {
			names[p.ID] = name
		}
	}
	id := a.device.ID
	if id == "" || maps.Equal(a.prefs.ProjectNames[id], names) {
		return
	}
	if a.prefs.ProjectNames == nil {
		a.prefs.ProjectNames = make(map[string]map[string]string)
	}
	a.prefs.ProjectNames[id] = names
	a.savePrefs()
}
