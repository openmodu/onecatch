package agentrun

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openmodu/onecatch/internal/usecase/agentrun/seam"
)

func TestProjectRegistrationIsIdempotent(t *testing.T) {
	home := t.TempDir()
	ws := filepath.Join(t.TempDir(), "测试 #repo")
	if err := os.Mkdir(ws, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(home, "link")
	if err := os.Symlink(ws, alias); err != nil {
		alias = ws
	}
	for _, rt := range []Runtime{RuntimeDsh, RuntimeAgy, RuntimeClaude, RuntimePi, RuntimeModu} {
		t.Run(string(rt), func(t *testing.T) {
			req := Request{Workspace: ws, Runtime: rt, Environment: []string{"HOME=" + home}}
			runner := NewEngine(Config{ModuIntegration: "cli"}).Runner(rt)
			if err := prepareLocalProject(&req, runner); err != nil {
				t.Fatal(err)
			}
			folder := map[Runtime]string{RuntimeDsh: ".dsh/storages", RuntimeAgy: ".gemini/config/projects", RuntimeClaude: ".claude/projects", RuntimePi: ".pi/agent/sessions", RuntimeModu: ".modu/sessions"}[rt]
			root := filepath.Join(home, folder)
			snapshot := func() os.FileInfo {
				entries, err := os.ReadDir(root)
				if err != nil || len(entries) != 1 {
					t.Fatalf("project entries %v %v", entries, err)
				}
				info, err := entries[0].Info()
				if err != nil {
					t.Fatal(err)
				}
				return info
			}
			before := snapshot()
			req.Workspace = alias
			if err := prepareLocalProject(&req, runner); err != nil {
				t.Fatal(err)
			}
			after := snapshot()
			if !os.SameFile(before, after) || before.ModTime() != after.ModTime() {
				t.Fatal("existing project rewritten")
			}
			if rt == RuntimeAgy {
				if req.agyProjectID == "" {
					t.Fatal("missing agyProjectID")
				}
				raw, _ := os.ReadFile(filepath.Join(root, before.Name()))
				if !bytes.Contains(raw, []byte("%20%23repo")) || !bytes.Contains(raw, []byte(req.agyProjectID)) {
					t.Fatal(string(raw))
				}
			}
		})
	}
}

func TestDshRegistryPreservesProjectsAndRejectsUnknownSchema(t *testing.T) {
	file := filepath.Join(t.TempDir(), "workspace.json")
	original := `{"unit":{"name":"workspace","version":2},"global":{"workspaceIds":["old"],"defaultWorkspaceId":"old"},"tables":{"workspaces":{"old":{"path":"/old","title":"custom","sessionIds":["s"]}}},"extra":99999999999999999}`
	if err := os.WriteFile(file, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if err := registerDshProject(file, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(file)
	for _, want := range []string{"custom", `"s"`, "99999999999999999", `"defaultWorkspaceId": "old"`} {
		if !strings.Contains(string(raw), want) {
			t.Fatal(string(raw))
		}
	}
	for _, invalid := range []string{"{", strings.Replace(original, "version\":2", "version\":3", 1)} {
		if err := os.WriteFile(file, []byte(invalid), 0600); err != nil {
			t.Fatal(err)
		}
		if registerDshProject(file, t.TempDir()) == nil {
			t.Fatal("accepted invalid registry")
		}
		raw, _ := os.ReadFile(file)
		if string(raw) != invalid {
			t.Fatal("overwrote invalid registry")
		}
	}
}

func TestSkipRemoteAndHelperProjects(t *testing.T) {
	home := t.TempDir()
	req := Request{Workspace: t.TempDir(), Runtime: RuntimeDsh, Remote: &seam.Target{}, Environment: []string{"HOME=" + home}}
	if err := prepareLocalProject(&req, nil); err != nil {
		t.Fatal(err)
	}
	req.Remote = nil
	req.Ephemeral = true
	if err := prepareLocalProject(&req, nil); err != nil {
		t.Fatal(err)
	}
	req.Ephemeral = false
	req.SkipProjectRegistration = true
	if err := prepareLocalProject(&req, nil); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Fatal(entries)
	}
}

func TestCodexImportsOnlyMissingProject(t *testing.T) {
	req := Request{Workspace: t.TempDir()}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	step := func(id, body string, want string) {
		t.Helper()
		buf.Reset()
		pending, err := codexProjectStep(enc, &req, codexAppEnvelope{ID: json.RawMessage(id), Result: json.RawMessage(body)})
		if err != nil || pending != (want != "") || !strings.Contains(buf.String(), want) {
			t.Fatal(buf.String(), pending, err)
		}
	}
	step("1", `{"codexHome":"/home/user"}`, "project/list")
	step("6", `{"data":[],"nextCursor":"next"}`, `"cursor":"next"`)
	step("6", `{"data":[]}`, "project/import")
	if !strings.Contains(buf.String(), projectID(req.Workspace)) {
		t.Fatal(buf.String())
	}
	step("7", `{"project":{"id":"created"}}`, "")
	if err := sendCodexThreadStart(enc, req); err != nil || !strings.Contains(buf.String(), `"projectId":"created"`) {
		t.Fatal(buf.String(), err)
	}
	path, _ := json.Marshal(req.Workspace)
	step("6", `{"data":[{"id":"existing","roots":[{"path":`+string(path)+`}]}]}`, "")
	if req.codexProjectID != "existing" {
		t.Fatal(req.codexProjectID)
	}
}
