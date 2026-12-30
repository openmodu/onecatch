package agentrun

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

var projectMu sync.Mutex
var claudeProjectSeparator = regexp.MustCompile("[^a-zA-Z0-9]")

// Local registries belong to the selected CLI profile. Never register a
// remote staging directory or an internal title/summary helper's workspace.
func prepareLocalProject(req *Request, runner Runner) error {
	if req.Remote != nil || req.Ephemeral || req.SkipProjectRegistration || req.Workspace == "" {
		return nil
	}
	path, err := filepath.Abs(req.Workspace)
	if err != nil {
		return err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", path)
	}
	req.Workspace = path
	home := usageHome(req.Environment)
	if !filepath.IsAbs(home) {
		return errors.New("missing absolute CLI home directory")
	}
	dir := func(key, fallback string) string {
		if v := expandUsagePath(environmentValue(req.Environment, key), home); v != "" {
			return v
		}
		return filepath.Join(home, fallback)
	}
	switch req.Runtime {
	case RuntimeDsh:
		if req.dshWeb != nil {
			return nil
		}
		req.dshWorkspaceFile = filepath.Join(dir("DSH_HOME", ".dsh"), "storages", "workspace.json")
		return registerDshProject(req.dshWorkspaceFile, path)
	case RuntimeAgy:
		id, err := registerAgyProject(filepath.Join(home, ".gemini", "config", "projects"), path)
		if err != nil {
			return err
		}
		req.agyProjectID = id
		return nil
	case RuntimeClaude:
		name := claudeProjectSeparator.ReplaceAllString(path, "-")
		// Claude hashes long names itself.
		if len(name) > 200 {
			return nil
		}
		return os.MkdirAll(filepath.Join(dir("CLAUDE_CONFIG_DIR", ".claude"), "projects", name), 0700)
	case RuntimePi, RuntimeModu:
		var root string
		if req.Runtime == RuntimePi {
			if override := environmentValue(req.Environment, "PI_CODING_AGENT_SESSION_DIR"); override != "" {
				return os.MkdirAll(expandUsagePath(override, home), 0700)
			}
			root = dir("PI_CODING_AGENT_DIR", ".pi/agent")
		} else {
			cli, ok := runner.(*ModuRunner)
			if !ok {
				return nil
			}
			root = cli.agentDir
			if root == "" {
				root = filepath.Join(home, ".modu")
			}
		}
		safe := strings.TrimLeft(path, "/\\")
		if safe == "" {
			safe = "root"
		}
		name := "--" + strings.NewReplacer("/", "-", "\\", "-", ":", "-").Replace(safe) + "--"
		return os.MkdirAll(filepath.Join(root, "sessions", name), 0700)
	}
	// Codex registers over app-server. Grok and TRAE key sessions by cwd.
	return nil
}

func sameProject(path, root string) bool {
	if !filepath.IsAbs(root) {
		return false
	}
	if filepath.Clean(root) == path {
		return true
	}
	a, err := os.Stat(path)
	if err != nil {
		return false
	}
	b, err := os.Stat(root)
	return err == nil && os.SameFile(a, b)
}

func projectID(path string) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("onecatch:"+path)).String()
}

// Publish complete documents only. Refuse to replace a registry that another
// client edited between the read and the commit.
func writeProject(path string, before []byte, doc any) error {
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".onecatch-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if before == nil {
		err = os.Link(f.Name(), path)
		if errors.Is(err, os.ErrExist) {
			if existing, readErr := os.ReadFile(path); readErr == nil && bytes.Equal(existing, data) {
				return nil
			}
		}
		return err
	}
	current, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, before) {
		return fmt.Errorf("project registry changed concurrently: %s", path)
	}
	return os.Rename(f.Name(), path)
}

func registerDshProject(file, path string) error {
	return updateDshProject(file, path, "")
}

// Dsh ACP persists the session under cwd but leaves workspace membership
// to the client. Match Dsh's attachSession order without moving existing IDs.
func updateDshProject(file, path, sessionID string) error {
	projectMu.Lock()
	defer projectMu.Unlock()
	raw, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Preserve foreign fields, order, default workspace and existing sessions.
	doc := map[string]any{
		"unit": map[string]any{"name": "workspace", "version": json.Number("2")},
		"global": map[string]any{
			"initialized": true, "workspaceIds": []any{},
			"archivedSessionIds": []any{}, "pinnedSessionIds": []any{},
		},
		"tables": map[string]any{"workspaces": map[string]any{}},
	}
	if err == nil {
		doc = nil
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if !json.Valid(raw) || decoder.Decode(&doc) != nil {
			return errors.New("invalid dsh workspace registry")
		}
	}
	unit, _ := doc["unit"].(map[string]any)
	global, _ := doc["global"].(map[string]any)
	tables, _ := doc["tables"].(map[string]any)
	workspaces, _ := tables["workspaces"].(map[string]any)
	ids, ok := global["workspaceIds"].([]any)
	version, _ := unit["version"].(json.Number)
	environments, _ := tables["environments"].(map[string]any)
	if unit["name"] != "workspace" || (version != "2" && version != "3") || workspaces == nil || !ok || (version == "3" && environments == nil) {
		return errors.New("unsupported dsh workspace registry")
	}
	if global["pendingMutation"] != nil {
		return errors.New("busy dsh workspace registry")
	}
	var target map[string]any
	for _, v := range workspaces {
		row, _ := v.(map[string]any)
		root, _ := row["path"].(string)
		if version == "3" {
			// Dsh's mainDirectoryOf uses only the first resource.
			envID, _ := row["defaultEnvironmentId"].(string)
			env, _ := environments[envID].(map[string]any)
			resources, _ := env["resources"].([]any)
			if len(resources) == 0 {
				return errors.New("missing dsh workspace environment resources")
			}
			main, _ := resources[0].(map[string]any)
			root, _ = main["path"].(string)
			if main["kind"] != "dir" || !filepath.IsAbs(root) {
				return errors.New("invalid dsh workspace main directory")
			}
		}
		if sessionID != "" {
			sessions, ok := row["sessionIds"].([]any)
			if !ok {
				return errors.New("invalid dsh workspace session list")
			}
			for _, existing := range sessions {
				if existing == sessionID {
					return nil
				}
			}
		}
		if sameProject(path, root) {
			target = row
		}
	}
	if sessionID != "" {
		if target == nil {
			return errors.New("dsh workspace disappeared during session setup")
		}
		target["sessionIds"] = append([]any{sessionID}, target["sessionIds"].([]any)...)
		target["updatedAt"] = time.Now().UTC().Format(time.RFC3339Nano)
		return writeProject(file, raw, doc)
	}
	if target != nil {
		return nil
	}
	id := projectID(path)
	if _, exists := workspaces[id]; exists {
		return errors.New("conflicting dsh workspace ID")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	row := map[string]any{"title": filepath.Base(path), "sessionIds": []string{}, "createdAt": now, "updatedAt": now}
	if version == "3" {
		envID := uuid.NewString()
		environments[envID] = map[string]any{
			"resources": []map[string]string{{"kind": "dir", "path": path}},
			"createdAt": now, "updatedAt": now,
		}
		row["defaultEnvironmentId"] = envID
	} else {
		row["path"] = path
	}
	workspaces[id] = row
	global["workspaceIds"] = append(ids, id)
	return writeProject(file, raw, doc)
}

func registerAgyProject(dir, path string) (string, error) {
	projectMu.Lock()
	defer projectMu.Unlock()
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return "", err
		}
		var doc struct {
			ID               string
			ProjectResources struct {
				Resources []struct {
					FolderURI string
					GitFolder struct{ FolderURI string }
				}
			}
		}
		if err = json.Unmarshal(raw, &doc); err != nil {
			return "", fmt.Errorf("read agy project %s: %w", entry.Name(), err)
		}
		for _, res := range doc.ProjectResources.Resources {
			for _, value := range []string{res.FolderURI, res.GitFolder.FolderURI} {
				u, err := url.Parse(value)
				if err != nil || u.Scheme != "file" || (u.Host != "" && u.Host != "localhost") {
					continue
				}
				root := u.Path
				if runtime.GOOS == "windows" {
					root = strings.TrimPrefix(root, "/")
				}
				if sameProject(path, filepath.FromSlash(root)) {
					id := strings.TrimSpace(doc.ID)
					if id == "" {
						id = strings.TrimSuffix(entry.Name(), ".json")
					}
					return id, nil
				}
			}
		}
	}
	uri := url.URL{Scheme: "file", Path: filepath.ToSlash(path)}
	if runtime.GOOS == "windows" {
		uri.Path = "/" + uri.Path
	}
	resource := map[string]any{"folderUri": uri.String()}
	if _, err := os.Stat(filepath.Join(path, ".git")); err == nil {
		resource = map[string]any{"gitFolder": resource}
	}
	id := projectID(path)
	doc := map[string]any{"id": id, "name": filepath.Base(path), "projectResources": map[string]any{"resources": []any{resource}}}
	if err := writeProject(filepath.Join(dir, id+".json"), nil, doc); err != nil {
		return "", err
	}
	return id, nil
}
