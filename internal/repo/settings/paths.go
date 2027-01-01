package settings

import (
	"os"
	"path/filepath"
	"strings"

	domainsettings "github.com/openmodu/onecatch/internal/domain/settings"
)

// ModuSDKPaths resolves the same isolated configuration for desktop and team runs.
func ModuSDKPaths(root string, settings domainsettings.RuntimeSettings) (string, string) {
	if settings.Integration == "cli" || settings.ConfigSource != "onecatch" {
		return "", ""
	}
	configPath := expandHomePath(settings.ConfigPath)
	if configPath == "" {
		configPath = filepath.Join(root, "harnesses", "modu", "config.toml")
	}
	return configPath, filepath.Dir(configPath)
}

func expandHomePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, strings.TrimPrefix(path, "~/"))
		}
	}
	if path == "" {
		return ""
	}
	return filepath.Clean(path)
}
