package mobile

import (
	"context"
	"slices"
	"strings"

	domainteam "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/worker"
	"github.com/openmodu/onecatch/pkg/localfile"
)

func (s *Service) loadTeamCache() {
	if s.teamCachePath == "" {
		return
	}
	var cached map[string]worker.TeamSnapshot
	if err := localfile.ReadJSON(s.teamCachePath, &cached); err != nil || cached == nil {
		return
	}
	s.mu.Lock()
	s.teamCache = cached
	s.mu.Unlock()
}

func (s *Service) persistTeamCacheLocked() {
	if s.teamCachePath == "" {
		return
	}
	_ = localfile.WriteJSONAtomic(s.teamCachePath, s.teamCache)
}

func (s *Service) CachedTeamSnapshot(workerID string) (worker.TeamSnapshot, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	snap, ok := s.teamCache[strings.TrimSpace(workerID)]
	return snap, ok
}

func (s *Service) TeamSnapshot(ctx context.Context, workerID string) (worker.TeamSnapshot, error) {
	config, err := s.enabledWorker(ctx, workerID)
	if err != nil {
		return worker.TeamSnapshot{}, err
	}
	snap, err := s.client.TeamSnapshot(ctx, config)
	if err != nil {
		return worker.TeamSnapshot{}, err
	}
	s.mu.Lock()
	if s.teamCache == nil {
		s.teamCache = make(map[string]worker.TeamSnapshot)
	}
	// Read receipts belong to this installation, independent of the host and other phones.
	read := map[string]bool{}
	previous := s.teamCache[config.ID].State
	for _, item := range previous.Feed {
		if item.ID != "" && item.Read {
			id := item.ID
			// An upgrade changed the engine namespace, not the hub event ID.
			if previous.Engine != "" && previous.Engine != snap.State.Engine && snap.State.Engine == domainteam.HubEngine {
				if raw, ok := strings.CutPrefix(id, previous.Engine+"/"); ok {
					id = domainteam.HubEngine + "/" + raw
				}
			}
			read[id] = true
		}
	}
	for i, item := range snap.State.Feed {
		if item.ID != "" {
			snap.State.Feed[i].Read = item.Kind == "owner" || read[item.ID]
		}
	}
	s.teamCache[config.ID] = snap
	s.persistTeamCacheLocked()
	s.mu.Unlock()
	return snap, nil
}

func (s *Service) TeamChat(ctx context.Context, workerID string, input worker.TeamChatInput) (domainteam.BrainReply, error) {
	config, err := s.enabledWorker(ctx, workerID)
	if err != nil {
		return domainteam.BrainReply{}, err
	}
	return s.client.TeamChat(ctx, config, input)
}

func (s *Service) AnswerTeamDecision(ctx context.Context, workerID, decisionID, answer string, unlockGates bool) error {
	config, err := s.enabledWorker(ctx, workerID)
	if err != nil {
		return err
	}
	return s.client.AnswerTeamDecision(ctx, config, decisionID, answer, unlockGates)
}

func (s *Service) CreateTeamJob(ctx context.Context, workerID string, job domainteam.Job) (domainteam.Job, error) {
	config, err := s.enabledWorker(ctx, workerID)
	if err != nil {
		return domainteam.Job{}, err
	}
	return s.client.CreateTeamJob(ctx, config, job)
}

func (s *Service) TeamJobAction(ctx context.Context, workerID, jobID string, input worker.TeamJobActionInput) error {
	config, err := s.enabledWorker(ctx, workerID)
	if err != nil {
		return err
	}
	return s.client.SubmitTeamJobAction(ctx, config, jobID, input)
}

func (s *Service) SubmitTeamJobMessage(ctx context.Context, workerID, taskID, text string, images ...worker.UploadedImage) error {
	config, err := s.enabledWorker(ctx, workerID)
	if err != nil {
		return err
	}
	return s.client.SubmitTeamJobMessage(ctx, config, taskID, text, images...)
}

func (s *Service) TeamSession(ctx context.Context, workerID, taskID string, offset int64) (worker.TeamSessionView, error) {
	config, err := s.enabledWorker(ctx, workerID)
	if err != nil {
		return worker.TeamSessionView{}, err
	}
	return s.client.TeamSession(ctx, config, taskID, offset)
}

func (s *Service) TeamBriefingFeedback(ctx context.Context, workerID, feedID string, useful bool) error {
	config, err := s.enabledWorker(ctx, workerID)
	if err != nil {
		return err
	}
	return s.client.TeamBriefingFeedback(ctx, config, feedID, useful)
}

func (s *Service) RequestTeamBriefing(ctx context.Context, workerID, workspaceID string) (domainteam.Job, error) {
	config, err := s.enabledWorker(ctx, workerID)
	if err != nil {
		return domainteam.Job{}, err
	}
	return s.client.RequestTeamBriefing(ctx, config, workspaceID)
}

func (s *Service) MarkTeamFeedRead(ctx context.Context, workerID, channelSlug string) error {
	config, err := s.enabledWorker(ctx, workerID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	snap, ok := s.teamCache[config.ID]
	if !ok {
		return nil
	}
	snap.State.Feed = slices.Clone(snap.State.Feed)
	for i, item := range snap.State.Feed {
		if channelSlug == "" || slices.Contains(item.Channels, channelSlug) {
			snap.State.Feed[i].Read = true
		}
	}
	s.teamCache[config.ID] = snap
	s.persistTeamCacheLocked()
	return nil
}

func (s *Service) PauseTeam(ctx context.Context, workerID string, paused bool) error {
	config, err := s.enabledWorker(ctx, workerID)
	if err != nil {
		return err
	}
	return s.client.PauseTeam(ctx, config, paused)
}

func (s *Service) WatchTeam(ctx context.Context, workerID string, changed func()) error {
	config, err := s.enabledWorker(ctx, workerID)
	if err != nil {
		return err
	}
	return s.client.WatchTeam(ctx, config, changed)
}
func (s *Service) TeamMedia(ctx context.Context, workerID string, ref string) ([]byte, error) {
	config, err := s.enabledWorker(ctx, workerID)
	if err != nil {
		return nil, err
	}
	return s.client.TeamMedia(ctx, config, ref)
}

func (s *Service) TeamConsole(ctx context.Context, workerID string, r domainteam.ConsoleRequest) (domainteam.ConsoleResult, error) {
	config, err := s.enabledWorker(ctx, workerID)
	if err != nil {
		return domainteam.ConsoleResult{}, err
	}
	return s.client.TeamConsole(ctx, config, r)
}
