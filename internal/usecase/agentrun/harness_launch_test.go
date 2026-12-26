package agentrun

import (
	"context"
	"os"
	"os/exec"

	"strings"
	"testing"
	"time"
)

// The stub suite cannot catch a wrong command line: a shell stub accepts any
// argv, so every stub test passed while the real Grok binary rejected the
// invocation with "unexpected argument '--sandbox'". These tests check the
// argument vectors the adapters build against the harnesses themselves.
//
// They spend no model quota and need no credentials — each harness is asked
// something it can answer locally — and they skip when the harness is not
// installed, so the suite stays runnable on a bare machine.

// usageRejections are the ways a CLI says it did not understand our arguments.
var usageRejections = []string{"unexpected argument", "Unknown option", "unknown option", "unknown flag", "invalid value"}

func assertNoUsageRejection(t *testing.T, harness, output string) {
	t.Helper()
	for _, rejection := range usageRejections {
		if strings.Contains(output, rejection) {
			t.Fatalf("%s rejected the arguments the adapter builds:\n%s", harness, strings.TrimSpace(output))
		}
	}
}

// TestPiAcceptsTheArgumentsWeBuild runs the real pi with the adapter's own
// argument vector. Pi parses its flags before contacting a provider, so an
// unusable API key still proves the flags themselves were understood, and the
// assertion holds with or without network access.
func TestPiAcceptsTheArgumentsWeBuild(t *testing.T) {
	runner := NewPiRunner("")
	if !runner.Available() {
		t.Skip("pi CLI not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	args := piCommandArgs(Request{
		Prompt: "say hi", Sandbox: SandboxReadOnly,
		Model: "openai/gpt-4o-mini", ReasoningEffort: "low",
	})
	// --no-session keeps the probe from leaving a stored session behind.
	args = append([]string{"--no-session", "--api-key", "onecatch-probe-not-a-key"}, args...)
	cmd := exec.CommandContext(ctx, "pi", args...)
	cmd.Dir = t.TempDir()
	output, _ := cmd.CombinedOutput()
	assertNoUsageRejection(t, "pi", string(output))
}

// TestGrokProbeAndRunShareOneLaunchShape guards against the two paths drifting:
// the model probe and a real run must build the same invocation, or a probe can
// succeed while every run fails.
func TestGrokProbeAndRunShareOneLaunchShape(t *testing.T) {
	command, err := grokCommand(Request{Sandbox: SandboxReadOnly})
	if err != nil {
		t.Fatalf("command: %v", err)
	}
	source, err := os.ReadFile("grok.go")
	if err != nil {
		t.Fatalf("read adapter: %v", err)
	}
	if strings.Count(string(source), `"agent"`) != 1 {
		t.Fatal("the launch shape is spelled more than once in grok.go; build it through grokCommand")
	}
	if command.args[0] != "agent" || command.args[len(command.args)-1] != "stdio" {
		t.Fatalf("unexpected launch shape %v", command.args)
	}
}
