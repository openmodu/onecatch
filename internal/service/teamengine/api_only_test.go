package teamengine

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/openmodu/onecatch/pkg/localfile"
)

func TestHubConversionPreservesUnknownSources(t *testing.T) {
	e := New(t.TempDir())
	custom := filepath.Join(e.code(), "backend/src/server.ts")
	for _, path := range []string{custom, filepath.Join(e.code(), downloader)} {
		if err := localfile.WriteTextAtomic(path, "custom"); err != nil {
			t.Fatal(err)
		}
	}
	if err := prepareAPIOnly(e.code()); err == nil {
		t.Fatal("converted an unrecognized runtime")
	}
	if b, err := os.ReadFile(custom); err != nil || string(b) != "custom" || !needsConversion(e.code()) {
		t.Fatal("changed existing files on failure")
	}
}

func TestHubUpgradeRemovesCachedClientOffline(t *testing.T) {
	source := os.Getenv("ONECATCH_TEST_TEAM_SOURCE")
	if source == "" {
		t.Skip("requires the pinned service checkout")
	}
	e := New(t.TempDir())
	installTestPackage(t, e)
	for _, file := range slices.Concat(apiSources, agentSources, policySources) {
		b, err := exec.Command("git", "-C", source, "show", Revision+":"+file.path).Output()
		if err != nil {
			t.Fatal(err)
		}
		if err := localfile.WriteTextAtomic(filepath.Join(e.code(), file.path), string(b)); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path string) {
		t.Helper()
		if err := localfile.WriteTextAtomic(path, "keep"); err != nil {
			t.Fatal(err)
		}
	}
	clientFiles := []string{downloader, "backend/web/index.html", "dist/web/.release", "dist/web/client/index.html", "scripts/build-web.sh", "backend/test/webclient.spec.ts"}
	for _, file := range clientFiles {
		write(filepath.Join(e.code(), file))
	}
	link := Connection{Port: 21988, Host: "existing", Token: strings.Repeat("x", 32)}
	if err := localfile.WriteJSONAtomic(e.config(), link); err != nil {
		t.Fatal(err)
	}
	if err := e.SetAutoStart(false); err != nil {
		t.Fatal(err)
	}
	keep := []string{filepath.Join(e.code(), "LICENSE"), filepath.Join(e.data(), "settings.json"), filepath.Join(e.data(), "tasks/done/T-0001.md")}
	for _, path := range keep {
		write(path)
	}
	// Simulate a machine already on the API-only package, before the new tools.
	if err := prepareAPIOnly(e.code()); err != nil || !needsTools(e.code()) {
		t.Fatalf("expected an API-only install awaiting tool upgrade: %v", err)
	}
	for range 2 {
		if err := e.Setup(t.Context(), "", 18787); err != nil {
			t.Fatal(err)
		}
		if c, err := e.Connection(); err != nil || c != link || e.AutoStart() {
			t.Fatal("upgrade changed credentials or start preference")
		}
		for _, name := range clientFiles {
			if _, err := os.Stat(filepath.Join(e.code(), name)); !os.IsNotExist(err) {
				t.Fatalf("left %s in the managed package", name)
			}
		}
		for _, file := range apiSources {
			b, err := os.ReadFile(filepath.Join(e.code(), file.path))
			if err != nil {
				t.Fatal(err)
			}
			for _, retired := range []string{"ensureWebClient", "NSH_WEB", "ASSETS", "hashedAsset", "dist/web", "index.html"} {
				if strings.Contains(string(b), retired) {
					t.Fatalf("%s still uses %s", file.path, retired)
				}
			}
		}
		if needsTools(e.code()) {
			t.Fatal("direct CLI invocation would try to upgrade the service again")
		}
		for _, file := range slices.Concat(agentSources, policySources) {
			b, err := os.ReadFile(filepath.Join(e.code(), file.path))
			if err != nil || !strings.Contains(string(b), "// OneCatch team tools v") {
				t.Fatalf("missing tool support in %s: %v", file.path, err)
			}
			for _, retired := range []string{"retryLogins(", "startLogin(", "accountIdentity(", "setHostAuth(", "find-generic-password"} {
				if strings.Contains(string(b), retired) {
					t.Fatalf("%s still uses %s", file.path, retired)
				}
			}
		}
		for _, path := range keep {
			if b, err := os.ReadFile(path); err != nil || string(b) != "keep" {
				t.Fatal("changed", path, err)
			}
		}
	}
}
