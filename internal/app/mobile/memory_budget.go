package mobile

import (
	"os"
	"runtime/debug"
)

const defaultMobileMemoryLimit = 128 << 20

// configureMobileMemoryBudget bounds Go's retained heap on mobile devices so
// streaming transcripts and font parsing cannot push Android/iOS processes into
// swap thrashing or low-memory kills. An explicit GOMEMLIMIT always wins.
func configureMobileMemoryBudget() {
	if os.Getenv("GOMEMLIMIT") == "" {
		debug.SetMemoryLimit(defaultMobileMemoryLimit)
	}
}
