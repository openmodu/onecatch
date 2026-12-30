package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

func TestPhoneReadsConversationImagesWithPairedCredentials(t *testing.T) {
	ctx := context.Background()
	engine := &fifoEngine{started: make(chan agentrun.Request, 4), release: make(chan struct{}, 4)}
	app, store := newLocalTestApp(t, engine)
	binary, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	app.runtimes.engine = agentrun.NewEngine(agentrun.Config{ModuIntegration: "cli", Binaries: map[string]string{"modu": binary}})
	workspace, err := app.AddWorkspace(ctx, AddWorkspaceInput{Path: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	// Absolute image references use the registered workspace root, which
	// resolves aliases such as /var on macOS.
	root := workspace.Path
	png, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	imagePath := filepath.Join(root, "photo with space.png")
	outside := filepath.Join(t.TempDir(), "outside.png")
	for _, path := range []string{imagePath, outside} {
		if err := os.WriteFile(path, png, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "fake.png"), []byte("not an image"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape.png")); err != nil {
		t.Fatal(err)
	}
	task, err := app.CreateTask(ctx, CreateTaskInput{WorkspaceID: workspace.ID, WorkflowID: directAgentWorkflowID, Title: "image", Prompt: "inspect", Harness: "modu", AttachmentPaths: []string{imagePath}})
	if err != nil {
		t.Fatal(err)
	}
	run, err := app.StartRun(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	awaitHostedRequest(t, engine)
	defer func() { engine.release <- struct{}{} }()
	server := worker.NewServer("image-host", "Desktop", "secret", nil, app.runtimes, 1)
	server.SetSharedRuns(&hostedRuns{app: app})
	server.EnablePairing("PAIR1234", time.Now().Add(time.Minute), true)
	httpServer := httptest.NewServer(server.Handler())
	defer httpServer.Close()
	phone, err := mobile.NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	if _, err := phone.PairWorker(ctx, httpServer.URL, "PAIR1234"); err != nil {
		t.Fatal(err)
	}
	views := phone.ListRuns()
	if len(views) != 1 || len(views[0].Attachments) != 1 {
		t.Fatalf("missing attachment metadata: %+v", views)
	}
	instruction, err := app.EnqueueInstruction(ctx, run.ID, InstructionInput{Content: "follow-up photo", AttachmentPaths: []string{imagePath}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Repos.Workflows.ClaimInstructions(ctx, run.ID, false); err != nil {
		t.Fatal(err)
	}
	detail, err := phone.GetRun(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range detail.Events {
		if event.Kind == "user_message" && event.Text == "follow-up photo" {
			found = len(event.Attachments) == 1 && event.Attachments[0] == instruction.Attachments[0]
		}
	}
	if !found {
		t.Fatal("follow-up attachment metadata was lost")
	}
	for _, path := range []string{imagePath, "photo with space.png", "file://" + imagePath, task.Attachments[0].StoredPath, instruction.Attachments[0]} {
		got, mime, err := phone.ReadConversationImage(ctx, run.ID, path)
		if err != nil || mime != "image/png" || !bytes.Equal(got, png) {
			t.Errorf("image %q: mime=%s err=%v", path, mime, err)
		}
	}
	for _, path := range []string{outside, "escape.png", "fake.png", "https://example.com/image.png", "file://other-host/photo.png", "", "../outside.png"} {
		if _, _, err := phone.ReadConversationImage(ctx, run.ID, path); err == nil {
			t.Errorf("unexpected access to %q", path)
		}
	}
	if _, _, err := phone.ReadConversationImage(ctx, "unknown", imagePath); err == nil {
		t.Fatal("unknown run allowed")
	}
	response, err := http.Get(httpServer.URL + "/v1/shared-runs/" + run.ID + "/image?path=photo.png")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d", response.StatusCode)
	}

	// Agent-emitted inline images cached under UserCacheDir/onecatch/agent-images
	// are allowed only when referenced by this run's transcript.
	if cacheRoot, cerr := os.UserCacheDir(); cerr == nil && cacheRoot != "" {
		agentDir := filepath.Join(cacheRoot, "onecatch", "agent-images")
		if err := os.MkdirAll(agentDir, 0o700); err != nil {
			t.Fatal(err)
		}
		refFile, err := os.CreateTemp(agentDir, "test-ref-*.png")
		if err != nil {
			t.Fatal(err)
		}
		refPath := refFile.Name()
		_ = refFile.Close()
		defer os.Remove(refPath)
		if err := os.WriteFile(refPath, png, 0o600); err != nil {
			t.Fatal(err)
		}

		unrefFile, err := os.CreateTemp(agentDir, "test-unref-*.png")
		if err != nil {
			t.Fatal(err)
		}
		unrefPath := unrefFile.Name()
		_ = unrefFile.Close()
		defer os.Remove(unrefPath)
		if err := os.WriteFile(unrefPath, png, 0o600); err != nil {
			t.Fatal(err)
		}

		// Unreferenced cached image must still be refused.
		if _, _, err := phone.ReadConversationImage(ctx, run.ID, unrefPath); err == nil {
			t.Fatalf("unreferenced agent cached image %q was unexpectedly allowed", unrefPath)
		}
		// Record a durable runtime transcript event referencing refPath as an agent reply.
		steps, err := store.Repos.Workflows.ListStepRuns(ctx, run.ID)
		if err != nil || len(steps) == 0 {
			t.Fatalf("list step runs: %v (%d)", err, len(steps))
		}
		payload, _ := json.Marshal(agentrun.Event{
			Kind: agentrun.KindMessage,
			Text: "![返回的图片](<file://" + filepath.ToSlash(refPath) + ">)",
			At:   time.Now().UTC(),
		})
		if _, err := store.Repos.Workflows.AppendRuntimeEvent(ctx, run.ID, steps[0].ID, payload); err != nil {
			t.Fatalf("append runtime event: %v", err)
		}
		got, mime, err := phone.ReadConversationImage(ctx, run.ID, "file://"+filepath.ToSlash(refPath))
		if err != nil || mime != "image/png" || !bytes.Equal(got, png) {
			t.Fatalf("referenced agent cached image failed: mime=%q err=%v", mime, err)
		}

		// Temp screenshots referenced in this run's transcript (including Codex's
		// sandbox:/tmp/... URI scheme) must be readable, while unreferenced temp
		// files remain blocked.
		tmpShotFile, err := os.CreateTemp("", "onecatch-hosted-shot-*.png")
		if err != nil {
			t.Fatal(err)
		}
		tmpShotPath := tmpShotFile.Name()
		_ = tmpShotFile.Close()
		defer os.Remove(tmpShotPath)
		if err := os.WriteFile(tmpShotPath, png, 0o600); err != nil {
			t.Fatal(err)
		}
		// Unreferenced temp image must still be refused.
		if _, _, err := phone.ReadConversationImage(ctx, run.ID, "sandbox:"+filepath.ToSlash(tmpShotPath)); err == nil {
			t.Fatalf("unreferenced temp screenshot %q was unexpectedly allowed", tmpShotPath)
		}
		// Record a transcript message referencing the temp screenshot via sandbox: URI.
		sandboxPayload, _ := json.Marshal(agentrun.Event{
			Kind: agentrun.KindMessage,
			Text: "![截图](sandbox:" + filepath.ToSlash(tmpShotPath) + ")",
			At:   time.Now().UTC(),
		})
		if _, err := store.Repos.Workflows.AppendRuntimeEvent(ctx, run.ID, steps[0].ID, sandboxPayload); err != nil {
			t.Fatalf("append sandbox runtime event: %v", err)
		}
		for _, candidate := range []string{
			"sandbox:" + filepath.ToSlash(tmpShotPath),
			"file://" + filepath.ToSlash(tmpShotPath),
			tmpShotPath,
		} {
			got, mime, err := phone.ReadConversationImage(ctx, run.ID, candidate)
			if err != nil || mime != "image/png" || !bytes.Equal(got, png) {
				t.Fatalf("referenced temp screenshot %q failed: mime=%q err=%v", candidate, mime, err)
			}
		}
		// Once deleted on disk, a previously referenced temp screenshot should return image_missing.
		_ = os.Remove(tmpShotPath)
		if _, _, err := phone.ReadConversationImage(ctx, run.ID, "sandbox:"+filepath.ToSlash(tmpShotPath)); err == nil {
			t.Fatal("deleted temp screenshot unexpectedly succeeded")
		} else if remoteErr, ok := err.(worker.RemoteError); !ok || remoteErr.Code != "image_missing" {
			t.Fatalf("deleted temp screenshot err = %v, want image_missing", err)
		}
	}
}
