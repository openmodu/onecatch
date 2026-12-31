package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"

	domain "github.com/openmodu/onecatch/internal/domain/team"
	"github.com/openmodu/onecatch/internal/service/teamengine"
	"github.com/openmodu/onecatch/pkg/localfile"
)

func (a *Service) TeamHosts(ctx context.Context) ([]domain.TeamHost, error) {
	c, err := teamengine.New(a.DataRoot()).Connection()
	if err != nil {
		return nil, err
	}
	data, err := c.View(ctx, "status")
	if err != nil {
		return nil, err
	}
	var status struct {
		Hosts []struct {
			Host, OS, Arch string
			CLIs           []string
			Running        []json.RawMessage
		}
	}
	if err = json.Unmarshal(data, &status); err != nil {
		return nil, err
	}
	var result []domain.TeamHost
	for _, h := range status.Hosts {
		result = append(result, domain.TeamHost{ID: h.Host, Name: h.Host, OS: h.OS, Arch: h.Arch, Online: true, Available: len(h.CLIs) > 0, Active: len(h.Running), Runtimes: h.CLIs})
	}
	return result, nil
}

func (a *Service) UpdateTeamPolicy(ctx context.Context, p teamengine.PolicyPatch) error {
	patch := map[string]any{}
	if p.Autonomy != nil {
		if !slices.Contains([]string{"onboarding", "assisted", "autonomous"}, *p.Autonomy) {
			return errors.New("无效的团队自主等级")
		}
		patch["autonomy"] = map[string]string{"level": *p.Autonomy}
	}
	if p.MaxActive != nil {
		if *p.MaxActive < 1 {
			return errors.New("并发数必须大于零")
		}
		patch["host"] = map[string]int{"max_parallel": *p.MaxActive}
	}
	if p.Judge != nil {
		patch["judge"] = map[string]bool{"enabled": *p.Judge}
	}
	c, err := teamengine.New(a.DataRoot()).Connection()
	if err != nil {
		return err
	}
	return c.SaveSettings(ctx, patch)
}

// A zero limit stops this host from claiming more work. Restore the previous
// value (including Team Hub's automatic capacity) after a process restart.
func (a *Service) PauseTeam(ctx context.Context, paused bool) error {
	e := teamengine.New(a.DataRoot())
	c, err := e.Connection()
	if err != nil {
		return err
	}
	cfg, err := c.Settings(ctx)
	if err != nil {
		return err
	}
	current := cfg.Effective.MaxParallel
	if paused == (current != nil && *current == 0) {
		return nil
	}
	path := filepath.Join(e.Home, "resume-limit.json")
	var next *int
	if paused {
		if err = localfile.WriteJSONAtomic(path, current); err != nil {
			return err
		}
		n := 0
		next = &n
	} else {
		if err = localfile.ReadJSON(path, &next); err != nil || next != nil && *next < 1 {
			return errors.New("请在团队设置中指定并发数后恢复")
		}
	}
	return c.SaveSettings(ctx, map[string]any{"host": map[string]any{"max_parallel": next}})
}
func (a *Service) TeamRoutines(ctx context.Context) ([]teamengine.Routine, error) {
	c, err := teamengine.New(a.DataRoot()).Connection()
	if err != nil {
		return nil, err
	}
	cfg, err := c.Settings(ctx)
	return cfg.Effective.Routines, err
}
func (a *Service) PatchTeamRoutine(ctx context.Context, name, every string, on *bool) error {
	c, err := teamengine.New(a.DataRoot()).Connection()
	if err != nil {
		return err
	}
	rows, err := a.TeamRoutines(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(rows, func(r teamengine.Routine) bool { return r.Name == name }) {
		return fmt.Errorf("没有名为 %s 的团队例行任务", name)
	}
	patch := map[string]any{}
	if on != nil {
		patch["enabled"] = *on
	}
	if every != "" {
		if err := teamengine.ValidateEvery(every); err != nil {
			return err
		}
		patch["every"] = every
	}
	if len(patch) == 0 {
		return errors.New("请指定频率或启用状态")
	}
	return c.SaveSettings(ctx, map[string]any{"routines": map[string]any{name: patch}})
}

func (a *Service) SaveTeamMemberIf(ctx context.Context, m, previous domain.Member) error {
	if m.ID == "" || previous.ID != m.ID || m.Model != previous.Model || m.Name != previous.Name || m.Profile != previous.Profile || m.Enabled != previous.Enabled || !slices.Contains([]string{"codex", "claude"}, m.Harness) {
		return errManagedByHub
	}
	c, err := teamengine.New(a.DataRoot()).Connection()
	if err != nil {
		return err
	}
	cfg, err := c.Settings(ctx)
	if err != nil {
		return err
	}
	for _, agent := range cfg.Effective.Agents {
		if agent.ID != m.ID {
			continue
		}
		if len(agent.CLIs) == 0 || agent.CLIs[0] != previous.Harness {
			return errors.New("成员设置已更新，请刷新")
		}
		return c.SaveSettings(ctx, map[string]any{"clis": map[string]any{"agents": map[string][]string{m.ID: {m.Harness}}}})
	}
	return errManagedByHub
}

var errManagedByHub = errors.New("请在团队服务中管理此项设置")
