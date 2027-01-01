package teamengine

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/openmodu/onecatch/pkg/localfile"
)

// The pinned release serves two frontends, one bundled and one downloaded on
// startup. Adapt only our managed export, never the source checkout or team data.
// Each edit runs from a unique anchor up to (but not including) the next one.
type sourceEdit struct{ from, until, replacement string }

type managedSource struct {
	path, digest string
	edits        []sourceEdit
}

var apiSources = []managedSource{
	{"backend/src/server.ts", "9fe6fc4003c3aa8613869ad078106dc3d80dc835b10e63edd0fbba6b20d67f03", []sourceEdit{
		{"import { ensureWebClient }", "\n", ""},
		{"const NSH_WEB =", "\n", ""},
		{`  if (process.env.NODE_ENV !== "test") void ensureWebClient()`, "\n", ""},
		{"      // The NSH client's web package", "      if (!auth(req))",
			`      if (!url.pathname.startsWith("/api/") && !url.pathname.startsWith("/media/")) return json({ error: "not found" }, 404);` + "\n"},
	}},
	// Keep the optional remote API deployable without downloading or binding assets.
	{"backend/src/cloud.ts", "23a332b797755d41c3eeb01698f6abea7eccfddf7431030246c1078edf0c463f", []sourceEdit{
		{"import { ensureWebClient }", "\n", ""},
		{"  if (!(await ensureWebClient()))", "\n", ""},
	}},
	{"backend/cloud/src/index.ts", "887bced0ffb88a6ff361443cc8685ca6d1ae76bd84eb395ef8ebf04c36c8fc8a", []sourceEdit{
		{" ASSETS: Fetcher;", "\n", ""},
		{"    if (!mcp && HASHED.test", "    if (!env.HUB_TOKEN)",
			`    if (!mcp && !url.pathname.startsWith("/api/") && !url.pathname.startsWith("/media/")) return json({ error: "not found" }, 404);` + "\n"},
		{"/** Content-hashed files", "/** Turned away by HUB_ALLOW_IPS", ""},
	}},
	{"backend/cloud/wrangler.toml", "91ebc68b6c8ea1425bacb4869531d79bb515c27fa0f5e90c20b6fc71feda370b", []sourceEdit{
		{"[assets]", "[[durable_objects.bindings]]", ""},
	}},
}

const downloader = "backend/src/webclient.ts"

// Remove the downloader last. Its presence also identifies installed copies
// that still need conversion when starting directly via the CLI or daemon.
func needsConversion(code string) bool {
	for _, name := range []string{downloader, "backend/web", "dist/web"} {
		if _, err := os.Lstat(filepath.Join(code, name)); !os.IsNotExist(err) {
			return true
		}
	}
	return false
}

func prepareAPIOnly(code string) error {
	if !needsConversion(code) {
		return nil
	}
	root, err := os.OpenRoot(code)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err := root.Lstat(".git"); !os.IsNotExist(err) {
		return fmt.Errorf("团队服务目录包含 Git 仓库，未修改源码")
	}
	if err := adaptSources(root, apiSources, "OneCatch API-only export"); err != nil {
		return err
	}
	for _, path := range []string{"backend/web", "dist/web", "scripts/build-web.sh", "backend/test/webclient.spec.ts", downloader} {
		if err := root.RemoveAll(path); err != nil {
			return err
		}
	}
	return nil
}

func adaptSources(root *os.Root, files []managedSource, label string) error {
	code := root.Name()
	changes := make(map[string]string)
	for _, file := range files {
		data, err := root.ReadFile(file.path)
		if err != nil {
			return err
		}
		src := strings.ReplaceAll(string(data), "\r\n", "\n")
		// File writes are atomic. A previous conversion may have stopped
		// between files, in which case the completed edits can be skipped.
		header := "// " + label + "\n"
		if filepath.Ext(file.path) == ".toml" {
			header = "# " + label + "\n"
		}
		line, rest, _ := strings.Cut(src, "\n")
		body := src
		var shebang string
		if strings.HasPrefix(line, "#!") {
			shebang, body = line+"\n", rest
			header = shebang + header
		}
		if strings.HasPrefix(src, header) || (label == "OneCatch API-only export" && strings.HasPrefix(src, "// OneCatch team tools v") && strings.Contains(src, "\n// OneCatch API-only export\n")) {
			continue
		}
		const personal = "// OneCatch team tools v3\n"
		v3 := label == toolExport && strings.HasPrefix(body, personal)
		if v3 {
			if len(loopEdits[file.path]) == 0 {
				continue // No change to this module in v4.
			}
			// A previous offline upgrade may have left older version markers.
			body = strings.TrimPrefix(body, personal)
			for _, v := range []string{"2", "1"} {
				body = strings.TrimPrefix(body, "// OneCatch team tools v"+v+"\n")
			}
			src = shebang + personal + body
		}
		digest := fmt.Sprintf("%x", sha256.Sum256([]byte(src)))
		if label == toolExport {
			switch {
			case v3 && cachedPersonal[digest] == file.path:
				file.digest, file.edits = digest, nil
				if file.path == "backend/src/runner.ts" {
					file.edits = []sourceEdit{{"// Appended to the service runner.", "", personalModel}}
				}
			case cachedTools[digest] == file.path:
				file.digest, file.edits = digest, personalEdits[file.path]
			default:
				file.edits = slices.Concat(file.edits, personalEdits[file.path])
			}
			file.edits = slices.Concat(file.edits, loopEdits[file.path])
		}
		if digest != file.digest {
			return fmt.Errorf("团队服务 %s 的 %s 已变更，未覆盖本地修改", releaseTag, file.path)
		}
		src = body
		for i, edit := range file.edits {
			before, rest, found := strings.Cut(src, edit.from)
			_, after, end := strings.Cut(rest, edit.until)
			if edit.until == "" {
				after = ""
			}
			if !found || !end {
				return fmt.Errorf("无法处理团队服务 %s 的 %s（第 %d 项）", releaseTag, file.path, i+1)
			}
			src = before + edit.replacement + edit.until + after
		}
		changes[file.path] = header + src
	}
	// Write the entry used by needsTools last, including after an interruption.
	for i := len(files) - 1; i >= 0; i-- {
		name := files[i].path
		src, ok := changes[name]
		if !ok {
			continue
		}
		if err := localfile.WriteTextAtomic(filepath.Join(code, name), src); err != nil {
			return err
		}
	}
	return nil
}
