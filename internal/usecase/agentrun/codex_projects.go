package agentrun

import (
	"encoding/json"
	"fmt"
	"path/filepath"
)

const (
	codexProjectListID   = 6
	codexProjectImportID = 7
)

// Reuse the thread's app-server so the profile, process and credentials match.
// A stable key also covers two workers racing after the same empty list.
func codexProjectStep(enc *json.Encoder, req *Request, frame codexAppEnvelope) (pending bool, err error) {
	if req.Remote != nil || req.Ephemeral || req.SkipProjectRegistration || !filepath.IsAbs(req.Workspace) {
		return false, nil
	}
	list := func(cursor string) (bool, error) {
		params := map[string]string{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		return true, enc.Encode(map[string]any{"id": codexProjectListID, "method": "project/list", "params": params})
	}
	id := responseID(frame.ID)
	if id == 1 {
		var init struct{ CodexHome string }
		if json.Unmarshal(frame.Result, &init) != nil || init.CodexHome == "" {
			return false, nil
		}
		return list("")
	}
	if len(frame.Error) > 0 {
		var failure struct{ Code int }
		if json.Unmarshal(frame.Error, &failure) == nil && failure.Code == -32601 {
			return false, nil
		}
		return false, fmt.Errorf("register Codex project: %s", frame.Error)
	}
	type project struct {
		ID    string
		Roots []struct{ Path string }
	}
	if id == codexProjectImportID {
		var response struct{ Project project }
		if json.Unmarshal(frame.Result, &response) != nil || response.Project.ID == "" {
			return false, fmt.Errorf("missing Codex project after import")
		}
		req.codexProjectID = response.Project.ID
		return false, nil
	}
	var page struct {
		Data       []project
		NextCursor string
	}
	if json.Unmarshal(frame.Result, &page) != nil || page.Data == nil {
		return false, fmt.Errorf("invalid Codex project list")
	}
	for _, p := range page.Data {
		for _, root := range p.Roots {
			if sameProject(req.Workspace, root.Path) {
				req.codexProjectID = p.ID
				return false, nil
			}
		}
	}
	if page.NextCursor != "" {
		return list(page.NextCursor)
	}
	params := map[string]any{"name": filepath.Base(req.Workspace), "roots": []map[string]string{{"path": req.Workspace}}, "idempotencyKey": projectID(req.Workspace)}
	return true, enc.Encode(map[string]any{"id": codexProjectImportID, "method": "project/import", "params": params})
}
