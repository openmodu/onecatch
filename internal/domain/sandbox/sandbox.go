// Package sandbox resolves the access level shared by desktop and mobile sessions.
package sandbox

func Valid(value string) bool {
	return value == "read-only" || value == "workspace-write" || value == "full"
}

// Resolve uses the default only when starting a session without a choice.
// Remote filesystems and remote workers cannot provide full local access.
func Resolve(choice, defaultValue string, remote bool) string {
	if choice == "" {
		choice = defaultValue
	}
	if !Valid(choice) || (remote && choice == "full") {
		return "workspace-write"
	}
	return choice
}

// Limit preserves stricter permissions requested by an individual workflow step.
func Limit(step, session string) string {
	if session == "read-only" || (session == "workspace-write" && step == "full") {
		return session
	}
	return step
}
