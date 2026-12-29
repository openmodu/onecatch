// Package sandbox resolves the access level shared by desktop and mobile sessions.
package sandbox

func Valid(value string) bool {
	return value == "read-only" || value == "workspace-write" || value == "full"
}

// Allowed reports whether a session can use this choice on its execution target.
func Allowed(value string, remote bool) bool {
	return Valid(value) && !(remote && value == "full")
}

// Resolve uses the default only when starting a session without a choice.
// Remote filesystems and remote workers cannot provide full local access.
func Resolve(choice, defaultValue string, remote bool) string {
	if choice == "" {
		choice = defaultValue
	}
	if !Allowed(choice, remote) {
		return "workspace-write"
	}
	return choice
}

// ResolveStep uses only the saved step and session. The current default
// belongs to new sessions, even when a legacy record lacks both values.
func ResolveStep(step, session string, remote bool) string {
	return Limit(Resolve(step, session, remote), session)
}

// Limit preserves stricter permissions requested by an individual workflow step.
func Limit(step, session string) string {
	if session == "read-only" || (session == "workspace-write" && step == "full") {
		return session
	}
	return step
}
