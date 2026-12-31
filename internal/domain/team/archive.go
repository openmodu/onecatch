package team

import "strings"

// IsTeamWorkflow identifies legacy definitions that must stay out of the workbench.
func IsTeamWorkflow(id string) bool {
	return id == "team_goal" ||
		id == "team_lead" ||
		id == "team_chief_of_staff" ||
		id == "team_judge" ||
		strings.HasPrefix(id, "team-goal-") ||
		strings.HasPrefix(id, "team-lead-") ||
		strings.HasPrefix(id, "team-cos-")
}
