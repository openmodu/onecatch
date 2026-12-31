package githubwait

import (
	"errors"
	"regexp"
	"time"
)

// WaitCondition is data, never an agent-authored shell command.
type WaitCondition struct {
	Minutes    int       `json:"minutes,omitempty"`
	Until      time.Time `json:"until,omitzero"`
	Checkpoint string    `json:"checkpoint,omitempty"`
	Kind       string    `json:"kind"`
	URL        string    `json:"url"`
}

var githubRunURL = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)/actions/runs/([0-9]+)$`)

var githubPullURL = regexp.MustCompile(`^https://github\.com/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)/pull/([0-9]+)$`)
var githubDeploymentURL = regexp.MustCompile(`^https://api\.github\.com/repos/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)/deployments/([0-9]+)$`)

func ValidateWait(w *WaitCondition) error { _, err := GitHubRunEndpoint(w); return err }

func GitHubRunEndpoint(w *WaitCondition) (string, error) {
	if w == nil {
		return "", errors.New("missing wait condition")
	}
	var pattern *regexp.Regexp
	var path, suffix string
	switch w.Kind {
	case "github-actions":
		pattern = githubRunURL
		path = "actions/runs/"
	case "github-pull":
		pattern = githubPullURL
		path = "pulls/"
	case "github-deployment":
		pattern = githubDeploymentURL
		path = "deployments/"
		suffix = "/statuses"
	default:
		return "", errors.New("unsupported wait condition")
	}
	m := pattern.FindStringSubmatch(w.URL)
	if len(m) != 4 || m[1] == "." || m[1] == ".." || m[2] == "." || m[2] == ".." {
		return "", errors.New("invalid GitHub wait URL")
	}
	return "repos/" + m[1] + "/" + m[2] + "/" + path + m[3] + suffix, nil
}
