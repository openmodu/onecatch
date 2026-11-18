package team

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/repo/workspacelock"
	"github.com/openmodu/onecatch/pkg/localfile"
)

type Store struct {
	root  string
	mu    sync.Mutex
	locks *workspacelock.Manager
}

func New(root string) *Store {
	return &Store{root: root, locks: workspacelock.New(filepath.Join(root, "locks"))}
}
func (s *Store) Lock(ctx context.Context) (func(), error) {
	s.mu.Lock()
	release, err := s.locks.Acquire(ctx, "team-scheduler", s.root, "team-transaction")
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	return func() { _ = release(); s.mu.Unlock() }, nil
}
func (s *Store) Load() (domain.State, error) {
	state := domain.State{Version: 1, Jobs: []domain.Job{}, Autonomy: "onboarding", MaxActive: 2, Members: domain.DefaultMembers()}
	err := localfile.ReadJSON(filepath.Join(s.root, "team.json"), &state)
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err == nil && state.Version != 1 {
		return state, errors.New("unsupported team state version")
	}
	return state, err
}
func (s *Store) Save(state domain.State) error {
	return localfile.WriteJSONAtomic(filepath.Join(s.root, "team.json"), state)
}
