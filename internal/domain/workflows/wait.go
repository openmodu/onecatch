package workflows

import "github.com/openmodu/onecatch/internal/domain/githubwait"

type WaitCondition = githubwait.WaitCondition

func ValidateWait(w *WaitCondition) error                { return githubwait.ValidateWait(w) }
func GitHubRunEndpoint(w *WaitCondition) (string, error) { return githubwait.GitHubRunEndpoint(w) }
