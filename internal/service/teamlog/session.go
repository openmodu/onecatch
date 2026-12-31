// Package teamlog holds conversation data shared by Team Hub and the read-only
// archive of earlier team sessions.
package teamlog

import (
	"time"

	"github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/usecase/agentrun"
)

type Session struct {
	ID, JobID, Title, Goal          string
	WorkspaceID                     string
	Host                            string `json:",omitempty"`
	Branch                          string `json:",omitempty"`
	Policy, Harness, Model, Sandbox string
	Status, Summary                 string
	Attempt                         int
	Usage                           agentrun.Usage  `json:",omitempty"`
	History                         []team.FeedItem `json:",omitempty"`
	Created, Updated                time.Time
}

type Record struct {
	Turn  int
	Owner bool
	Event agentrun.Event
}
