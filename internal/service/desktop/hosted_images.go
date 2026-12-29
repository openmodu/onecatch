package desktop

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/openmodu/onecatch/internal/service/worker"
)

// A phone may read images from this run's local workspace, worktree, managed
// attachments, or agent-emitted cached/temp images referenced by this conversation.
// Never turn a model-provided path into arbitrary host file access.
func (h *hostedRuns) ReadImage(ctx context.Context, runID, source string) ([]byte, string, error) {
	detail, err := h.app.GetRunDetail(ctx, runID)
	if err != nil {
		return nil, "", err
	}
	if err = h.CheckWorkspace(ctx, detail.Task.WorkspaceID); err != nil {
		return nil, "", err
	}
	invalid := func() ([]byte, string, error) {
		return nil, "", coded("image_invalid", "image is outside this conversation or unavailable")
	}
	source = strings.TrimSpace(strings.Trim(strings.TrimSpace(source), "<>"))
	if source == "" || strings.HasPrefix(source, "//") {
		return invalid()
	}
	if strings.HasPrefix(source, "file:") || strings.HasPrefix(source, "sandbox:") {
		parsed, parseErr := url.Parse(source)
		if parseErr != nil || (parsed.Host != "" && parsed.Host != "localhost") {
			return invalid()
		}
		if parsed.Path != "" {
			source = parsed.Path
		} else {
			source = parsed.Opaque
		}
		if strings.TrimSpace(source) == "" {
			return invalid()
		}
	} else if parsed, parseErr := url.Parse(source); parseErr == nil && parsed.Scheme != "" {
		return invalid()
	}
	path := filepath.Clean(source)
	if !filepath.IsAbs(path) {
		if detail.Task.Worktree != nil && strings.TrimSpace(detail.Task.Worktree.Path) != "" {
			wtCandidate := filepath.Join(detail.Task.Worktree.Path, path)
			if _, statErr := os.Stat(wtCandidate); statErr == nil {
				path = wtCandidate
			} else {
				path = filepath.Join(detail.Workspace.Path, path)
			}
		} else {
			path = filepath.Join(detail.Workspace.Path, path)
		}
	}

	inAllowedScope := false
	allowed := false
	checkRoot := func(root string) {
		root = strings.TrimSpace(root)
		if root == "" {
			return
		}
		if pathWithin(path, root) {
			inAllowedScope = true
			if resolvedPathWithin(path, root) {
				allowed = true
			}
		}
	}

	if detail.Workspace.RemoteFS == nil {
		checkRoot(detail.Workspace.Path)
		if !allowed && detail.Task.Worktree != nil {
			checkRoot(detail.Task.Worktree.Path)
		}
	}

	// Paths outside the workspace may match attachments belonging to this run.
	if !allowed {
		attachmentRoots := []string{
			h.app.localAttachmentRoot(),
			pastedAttachmentRoot(),
		}
		if detail.Workspace.RemoteFS == nil {
			attachmentRoots = append(attachmentRoots, filepath.Join(detail.Workspace.Path, ".onecatch", "attachments"))
			if detail.Task.Worktree != nil && strings.TrimSpace(detail.Task.Worktree.Path) != "" {
				attachmentRoots = append(attachmentRoots, filepath.Join(detail.Task.Worktree.Path, ".onecatch", "attachments"))
			}
		}
		checkAttachment := func(stored string) {
			if filepath.Clean(stored) != path {
				return
			}
			for _, root := range attachmentRoots {
				checkRoot(root)
				if allowed {
					return
				}
			}
		}
		for _, attachment := range detail.Task.Attachments {
			checkAttachment(attachment.StoredPath)
		}
		if !allowed {
			for _, instruction := range detail.Instructions {
				for _, attachment := range instruction.Attachments {
					checkAttachment(attachment)
				}
			}
		}
	}

	// Agent-emitted inline/temp/artifact images are allowed only when the path
	// stays strictly inside a managed agent image root AND is explicitly
	// referenced by this run's conversation transcript.
	if !allowed {
		transcriptRoots := []string{}
		if cacheRoot, cerr := os.UserCacheDir(); cerr == nil && cacheRoot != "" {
			transcriptRoots = append(transcriptRoots, filepath.Join(cacheRoot, "onecatch", "agent-images"))
		}
		if tmpDir := strings.TrimSpace(os.TempDir()); tmpDir != "" {
			transcriptRoots = append(transcriptRoots, tmpDir)
		}
		if filepath.Clean(os.TempDir()) != "/tmp" {
			transcriptRoots = append(transcriptRoots, "/tmp")
		}
		if homeDir, herr := os.UserHomeDir(); herr == nil && homeDir != "" {
			transcriptRoots = append(transcriptRoots, filepath.Join(homeDir, ".gemini", "antigravity-cli", "brain"))
		}
		withinAnyTranscriptRoot := false
		for _, root := range transcriptRoots {
			if pathWithin(path, root) {
				withinAnyTranscriptRoot = true
				break
			}
		}
		if withinAnyTranscriptRoot && h.runTranscriptMentionsPath(ctx, runID, detail, path) {
			for _, root := range transcriptRoots {
				checkRoot(root)
				if allowed {
					break
				}
			}
		}
	}

	if !allowed {
		if inAllowedScope {
			if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
				return nil, "", worker.RemoteError{Code: "image_missing", Message: "image file no longer exists on desktop"}
			}
		}
		return invalid()
	}
	file, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, "", worker.RemoteError{Code: "image_missing", Message: "image file no longer exists on desktop"}
		}
		return invalid()
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return invalid()
	}
	if info.Size() > worker.MaxSharedImageBytes {
		return nil, "", worker.RemoteError{Code: "image_too_large", Message: "image exceeds maximum preview size"}
	}
	data, err := io.ReadAll(io.LimitReader(file, worker.MaxSharedImageBytes+1))
	if err != nil || len(data) == 0 {
		return invalid()
	}
	if len(data) > worker.MaxSharedImageBytes {
		return nil, "", worker.RemoteError{Code: "image_too_large", Message: "image exceeds maximum preview size"}
	}
	mimeType := http.DetectContentType(data)
	if !worker.IsPreviewImage(mimeType) {
		return nil, "", worker.RemoteError{Code: "image_unsupported", Message: "file is not a supported preview image"}
	}
	return data, mimeType, nil
}

func (h *hostedRuns) runTranscriptMentionsPath(ctx context.Context, runID string, detail RunDetail, targetPath string) bool {
	slashed := filepath.ToSlash(targetPath)
	fileURL := (&url.URL{Scheme: "file", Path: slashed}).String()
	escapedPath := (&url.URL{Path: slashed}).EscapedPath()
	sandboxURL := "sandbox:" + slashed
	sandboxEscaped := "sandbox:" + escapedPath
	matches := func(text string) bool {
		return strings.Contains(text, targetPath) ||
			strings.Contains(text, slashed) ||
			strings.Contains(text, fileURL) ||
			strings.Contains(text, sandboxURL) ||
			strings.Contains(text, sandboxEscaped)
	}
	if matches(detail.Task.Prompt) {
		return true
	}
	for _, inst := range detail.Instructions {
		if matches(inst.Content) {
			return true
		}
	}
	if transcript, err := h.app.GetRunTranscript(ctx, runID); err == nil {
		for _, item := range transcript {
			if matches(item.Text) {
				return true
			}
		}
	}
	for _, frame := range h.app.GetRunStreamSnapshot(runID) {
		if matches(frame.Text) {
			return true
		}
	}
	return false
}
