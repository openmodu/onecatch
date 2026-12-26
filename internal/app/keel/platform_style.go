package keeldesktop

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/dyike/keel/gio/font"
	"github.com/dyike/keel/ui/theme"
	"github.com/dyike/keel/ui/window"
	"github.com/openmodu/onecatch/internal/app/keel/terminalview"
)

func platformUIFace(platform string) font.Typeface {
	if platform == "windows" {
		return "Segoe UI, Microsoft YaHei, Microsoft YaHei UI, SimSun, Go, Segoe UI Emoji"
	}
	if platform == "darwin" {
		// Keep the same installed system families for controls and Markdown.
		// SFNS still needs variable-font metric support in the shaper.
		return "Helvetica Neue, PingFang SC, Hiragino Sans GB, Apple Color Emoji"
	}
	return "SF Pro Text, SF Pro, .AppleSystemUIFont, Segoe UI, " + theme.Face
}

func loadPlatformFonts() {
	if runtime.GOOS == "linux" {
		loadLinuxMonoFont()
		return
	}
	if runtime.GOOS != "windows" {
		return
	}
	root := os.Getenv("WINDIR")
	if root == "" {
		root = os.Getenv("SystemRoot")
	}
	if root == "" {
		return
	}
	// As in keel-rex, load installed Windows faces before the first frame.
	// Missing optional language packs retain Keel's system/Go fallback fonts.
	var paths []string
	for _, name := range []string{"segoeui.ttf", "segoeuib.ttf", "consola.ttf", "consolab.ttf", "msyh.ttc", "msyhbd.ttc", "simsun.ttc", "seguiemj.ttf"} {
		path := filepath.Join(root, "Fonts", name)
		if info, err := os.Stat(path); err != nil || info.IsDir() {
			continue
		}
		paths = append(paths, path)
	}
	if len(paths) > 0 {
		var files [][]byte
		for _, path := range paths {
			data, err := os.ReadFile(path)
			if err == nil {
				err = preferFontOutlines(data)
			}
			if err != nil {
				log.Printf("prepare Windows font %s: %v", path, err)
				continue
			}
			files = append(files, data)
		}
		if err := theme.LoadFontsWhere(func(font.Font) bool { return true }, files...); err != nil {
			log.Printf("load Windows fonts: %v", err)
		}
	}
}

func loadLinuxMonoFont() {
	seen := map[string]bool{}
	var files [][]byte
	var family string
	for _, query := range []string{"monospace", "monospace:bold"} {
		out, err := exec.Command("fc-match", "-f", "%{file}\t%{family}\n", query).Output()
		if err != nil {
			continue
		}
		line := strings.TrimSpace(string(out))
		filePath, fam, ok := strings.Cut(line, "\t")
		if !ok || filePath == "" || seen[filePath] {
			continue
		}
		seen[filePath] = true
		data, err := os.ReadFile(filePath)
		if err != nil {
			continue
		}
		files = append(files, data)
		if family == "" {
			if primary, _, _ := strings.Cut(fam, ","); strings.TrimSpace(primary) != "" {
				family = strings.TrimSpace(primary)
			}
		}
	}
	if len(files) == 0 || family == "" {
		return
	}
	if err := theme.LoadFontsWhere(func(font.Font) bool { return true }, files...); err != nil {
		log.Printf("load Linux monospace font %s: %v", family, err)
		return
	}
	terminalview.SetSystemMonoFace(family)
}

func platformWindowOptions(platform string, options window.Options) window.Options {
	// The pinned X11 backend lacks native move/resize gestures for undecorated
	// windows. Retain its system frame; Wayland supports client-side chrome.
	options.Frameless = platform == "darwin" || platform == "windows" || platform == "linux" && os.Getenv("WAYLAND_DISPLAY") != ""
	options.NativeTrafficLights = platform == "darwin"
	options.MenuDisplay = window.MenuDisplayAuto
	if usesDesktopHeader(platform) {
		options.MenuDisplay = window.MenuDisplayHidden
	}
	if platform != "darwin" {
		options.TrafficLightLayout = nil
	}
	return options
}

// Linux and Windows share the app header; macOS uses native traffic lights.
func usesDesktopHeader(platform string) bool {
	return platform == "windows" || platform == "linux"
}
