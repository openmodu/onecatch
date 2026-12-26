package agentrun

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

func TestAgyAccountUsageReadsQuotaAndLocalTranscripts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fixture")
	}
	home := t.TempDir()
	transcriptDir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", "conv-1", ".system_generated", "logs")
	if err := os.MkdirAll(transcriptDir, 0755); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 12, 26, 11, 17, 49, 0, time.UTC).Format(time.RFC3339)
	transcript := `{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"` + day + `","input_tokens":16000,"cache_read_tokens":4000,"output_tokens":500}` + "\n" +
		`{"step_index":2,"type":"USER_INPUT","created_at":"` + day + `","content":"ignored"}` + "\n"
	if err := os.WriteFile(filepath.Join(transcriptDir, "transcript.jsonl"), []byte(transcript), 0644); err != nil {
		t.Fatal(err)
	}

	stub := filepath.Join(home, "agy")
	script := `#!/bin/sh
if [ "$1" = "usage" ] && [ "$2" = "--json" ]; then
  cat <<'EOF'
{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"id":"gemini-weekly","window":"weekly","remaining_fraction":0.90,"reset_time":"2027-01-01T03:57:09Z"},{"id":"gemini-5h","window":"5h","remaining_fraction":0.97,"reset_time":"2026-12-26T16:17:49Z"}]},{"name":"Claude and GPT models","buckets":[{"id":"3p-weekly","window":"weekly","remaining_fraction":1},{"id":"3p-5h","window":"5h","remaining_fraction":0.75}]}]}}}
EOF
  exit 0
fi
exit 1
`
	if err := os.WriteFile(stub, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}

	usage, err := NewAgyRunner(stub).ReadAccountUsage(context.Background(), home, []string{"HOME=" + home})
	if err != nil {
		t.Fatalf("ReadAccountUsage: %v", err)
	}
	if usage.Runtime != RuntimeAgy || usage.Scope != AccountUsageScopeMixed || usage.DailyUsageScope != AccountUsageScopeDevice {
		t.Fatalf("unexpected usage metadata: %+v", usage)
	}
	if len(usage.DailyUsage) != 1 || usage.DailyUsage[0].Tokens != 20500 {
		t.Fatalf("unexpected daily usage: %+v", usage.DailyUsage)
	}
	if len(usage.RateLimits) != 2 {
		t.Fatalf("expected 2 quota groups, got %+v", usage.RateLimits)
	}
	gemini := usage.RateLimits[0]
	if gemini.Name != "Gemini Models" || gemini.Primary == nil || gemini.Primary.UsedPercent != 3 || gemini.Primary.WindowDurationMins != 300 {
		t.Fatalf("unexpected gemini primary bucket: %+v", gemini)
	}
	if gemini.Secondary == nil || gemini.Secondary.UsedPercent != 10 || gemini.Secondary.WindowDurationMins != 10080 {
		t.Fatalf("unexpected gemini secondary bucket: %+v", gemini)
	}
}

func TestDshAccountUsageReadsZstdSessions(t *testing.T) {
	home := t.TempDir()
	sessionDir := filepath.Join(home, ".dsh", "sessions", "--repo--", "session-1")
	if err := os.MkdirAll(sessionDir, 0755); err != nil {
		t.Fatal(err)
	}
	ts := time.Date(2026, 12, 26, 10, 0, 0, 0, time.Local).UnixMilli()
	payload := `{"type":"system/message","seq":1,"time":` + formatInt64(ts) + `,"data":{}}` + "\n" +
		`{"type":"assistant/message","seq":2,"time":` + formatInt64(ts) + `,"data":{"message":{"id":"m1"},"usage":{"inputTokens":2672,"outputTokens":189,"totalTokens":12205,"cacheReadTokens":9344}}}` + "\n" +
		`{"type":"assistant/message","seq":3,"time":` + formatInt64(ts) + `,"data":{"message":{"id":"m1"},"usage":{"inputTokens":2672,"outputTokens":189,"totalTokens":12205,"cacheReadTokens":9344}}}` + "\n"

	f, err := os.Create(filepath.Join(sessionDir, "session.v4.jsonl.zstd"))
	if err != nil {
		t.Fatal(err)
	}
	enc, err := zstd.NewWriter(f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := enc.Write([]byte(payload)); err != nil {
		t.Fatal(err)
	}
	if err := enc.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	usage, err := NewDshRunner("").ReadAccountUsage(context.Background(), home, []string{"HOME=" + home})
	if err != nil {
		t.Fatalf("ReadAccountUsage: %v", err)
	}
	if usage.Runtime != RuntimeDsh || usage.Scope != AccountUsageScopeDevice {
		t.Fatalf("unexpected dsh usage metadata: %+v", usage)
	}
	// Duplicate m1 record must be deduplicated cleanly.
	if len(usage.DailyUsage) != 1 || usage.DailyUsage[0].Tokens != 12205 {
		t.Fatalf("unexpected dsh daily usage: %+v", usage.DailyUsage)
	}
}

func formatInt64(v int64) string {
	if v == 0 {
		return "0"
	}
	var buf [24]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
