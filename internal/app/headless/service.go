// Package headless assembles local services for commands without a window.
package headless

import (
	"context"

	gitrepo "github.com/openmodu/onecatch/internal/repo/git"
	"github.com/openmodu/onecatch/internal/repo/localstore"
	"github.com/openmodu/onecatch/internal/repo/workspacelock"
	"github.com/openmodu/onecatch/internal/service/desktop"
	workflow "github.com/openmodu/onecatch/internal/usecase/workflows"
)

// Open takes ownership of store, including on initialization failure.
func Open(ctx context.Context, store *localstore.Store) (*desktop.Service, error) {
	runtimes, err := desktop.NewRuntimeRegistry(store.Data.Paths.Root)
	if err != nil {
		store.Close()
		return nil, err
	}
	git := gitrepo.New("")
	engine := workflow.NewUsecase(store.Repos.Tasks, store.Repos.Workflows, runtimes, workspacelock.New(store.Data.Paths.Locks), git)
	service := desktop.NewService(store, engine, runtimes, git)

	if err := service.InitializeSettings(ctx); err != nil {
		service.Close()
		return nil, err
	}
	if err := service.EnsureBuiltinDefinitions(ctx); err != nil {
		service.Close()
		return nil, err
	}
	return service, nil
}
