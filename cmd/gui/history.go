package main

import (
	"context"

	"github.com/LuisPalacios/gitbox/pkg/config"
	"github.com/LuisPalacios/gitbox/pkg/git"
	"github.com/LuisPalacios/gitbox/pkg/status"
)

// GetRepoHistory returns one page of a clone's history graph (#548): ""
// asks for the first page, and a page's Next for the one after it. It only
// reads the clone, on the host that holds it.
func (a *sessionAPI) GetRepoHistory(sourceKey, repoKey, cursor string) (git.HistoryPage, error) {
	return a.be().GetRepoHistory(sourceKey, repoKey, cursor)
}

// getRepoHistoryLocal is the local backend's GetRepoHistory.
func (s *localSession) getRepoHistoryLocal(sourceKey, repoKey, cursor string) (git.HistoryPage, error) {
	s.mu.Lock()
	src, ok := s.cfg.Sources[sourceKey]
	repo, found := src.Repos[repoKey]
	if !ok || !found {
		s.mu.Unlock()
		return git.HistoryPage{}, config.ErrNotFound
	}
	path := status.RepoPath(s.cfg, sourceKey, repoKey, repo)
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(s.refreshContext(), statusTimeout)
	defer cancel()
	return git.ReadHistory(ctx, path, cursor)
}
