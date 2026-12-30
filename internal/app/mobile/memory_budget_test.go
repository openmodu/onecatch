package mobile

import (
	"runtime/debug"
	"testing"
)

func TestConfigureMobileMemoryBudget(t *testing.T) {
	old := debug.SetMemoryLimit(256 << 20)
	defer debug.SetMemoryLimit(old)

	t.Setenv("GOMEMLIMIT", "256MiB")
	configureMobileMemoryBudget()
	if got := debug.SetMemoryLimit(-1); got != 256<<20 {
		t.Fatalf("explicit GOMEMLIMIT was overwritten: got %d, want %d", got, 256<<20)
	}

	t.Setenv("GOMEMLIMIT", "")
	configureMobileMemoryBudget()
	if got := debug.SetMemoryLimit(-1); got != defaultMobileMemoryLimit {
		t.Fatalf("default mobile memory limit = %d, want %d", got, defaultMobileMemoryLimit)
	}
}
