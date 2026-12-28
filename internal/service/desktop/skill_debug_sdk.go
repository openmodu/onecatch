//go:build !onecatch_worker

package desktop

import "github.com/openmodu/onecatch/internal/usecase/agentrun"

func skillDebugRunner(configPath, agentDir string) agentrun.Runner {
	return agentrun.NewModuSDKRunner(agentrun.ModuSDKOptions{ConfigPath: configPath, AgentDir: agentDir})
}
