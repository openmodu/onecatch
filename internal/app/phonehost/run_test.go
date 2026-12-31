package phonehost

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/openmodu/onecatch/internal/app/project"
	"github.com/openmodu/onecatch/internal/app/teamcli"
	"github.com/openmodu/onecatch/internal/service/mobile"
	"github.com/openmodu/onecatch/internal/testutil/teamtest"
)

func TestServePhone(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	listener.Close()
	root, first, second := t.TempDir(), t.TempDir(), t.TempDir()
	teamtest.Start(t, root)
	url := "https://127.0.0.1:" + port
	phone, err := mobile.NewService(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer phone.Close()
	var id string
	for attempt := 0; attempt < 2; attempt++ {
		func() {
			args := []string{"--data-dir", root, "--port", port}
			marker := "Certificate SHA-256:"
			if attempt == 0 {
				args = append(args, "--pair", "--project", first, "--project", first)
				marker = "Pairing code:"
			}
			runCtx, stop := context.WithCancel(ctx)
			reader, writer := io.Pipe()
			done := make(chan error, 1)
			go func() {
				err := Run(runCtx, args, writer, io.Discard)
				writer.CloseWithError(err)
				done <- err
			}()
			defer func() {
				stop()
				reader.Close()
				if err := <-done; err != nil {
					t.Error(err)
				}
			}()
			scanner := bufio.NewScanner(reader)
			var value string
			for scanner.Scan() {
				if rest, ok := strings.CutPrefix(scanner.Text(), marker); ok {
					value = strings.Fields(rest)[0]
					break
				}
			}
			if value == "" {
				t.Fatalf("missing %s: %v", marker, scanner.Err())
			}
			if attempt == 0 {
				info, err := phone.PairWorker(ctx, url, value)
				if err != nil {
					t.Fatal(err)
				}
				id = info.ID
				if _, err := phone.PairWorker(ctx, url, value); err == nil {
					t.Fatal("pairing code accepted twice")
				}
				if err := project.Run(ctx, []string{"add", "--data-dir", root, second}, strings.NewReader(""), io.Discard, io.Discard); err != nil {
					t.Fatal(err)
				}
			}
			if attempt == 0 {
				for _, args := range [][]string{{"member", "set", "--id", "lead", "--harness", "codex"}, {"config", "--max-active", "4"}} {
					if err := teamcli.Run(ctx, append(args, "--data-dir", root), io.Discard, io.Discard); err != nil {
						t.Fatal(err)
					}
				}
			}
			snap, err := phone.TeamSnapshot(ctx, id)
			if err != nil || snap.State.MaxActive != 4 || len(snap.State.Members) == 0 || snap.State.Engine != "hub" || !snap.State.Connected || snap.State.Members[0].Harness != "codex" {
				t.Fatalf("team after pairing/restart: %+v, %v", snap.State, err)
			}
			if err := phone.PauseTeam(ctx, id, true); err != nil {
				t.Fatal(err)
			}
			if err := phone.PauseTeam(ctx, id, false); err != nil {
				t.Fatal(err)
			}
			if err := project.Config(ctx, []string{"--data-dir", root}, strings.NewReader("1\nclaude\n"), io.Discard, io.Discard); err != nil {
				t.Fatal(err)
			}
			host, err := phone.RefreshHost(ctx, id)
			if err != nil || host.DefaultRuntime != "claude" || host.DefaultSandbox != "read-only" {
				t.Fatalf("default host config = runtime:%q sandbox:%q, %v", host.DefaultRuntime, host.DefaultSandbox, err)
			}
			items, err := phone.ListWorkspaces(ctx, id)
			if err != nil || len(items) != 2 {
				t.Fatalf("projects = %+v, err = %v", items, err)
			}
			for _, path := range []string{first, second} {
				want, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				found := false
				for _, item := range items {
					if got, err := os.Stat(item.Path); err == nil && os.SameFile(want, got) && item.Shared {
						found = true
					}
				}
				if !found {
					t.Errorf("missing %s in %+v", path, items)
				}
			}
		}()
	}
	if _, err := os.Stat(root + "/host-worker/hosting.json"); !os.IsNotExist(err) {
		t.Errorf("desktop auto-start preference changed: %v", err)
	}
}

func TestServeInvalidArgs(t *testing.T) {
	for i, args := range [][]string{{"--port", "0"}, {"--port", "65536"}, {"--project", " "}, {"unexpected"}} {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if err := Run(ctx, append([]string{"--data-dir", t.TempDir()}, args...), io.Discard, io.Discard); err == nil {
				t.Fatal("accepted invalid arguments")
			}
		})
	}
}
