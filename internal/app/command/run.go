// Package command dispatches process roles before desktop startup.
package command

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/openmodu/onecatch/internal/app/askpass"
	"github.com/openmodu/onecatch/internal/app/phonehost"
	"github.com/openmodu/onecatch/internal/app/project"
	"github.com/openmodu/onecatch/internal/app/shell"
	"github.com/openmodu/onecatch/internal/app/teamcli"
	"github.com/openmodu/onecatch/internal/app/teamdaemon"
	"github.com/openmodu/onecatch/internal/app/updatehelper"
	"github.com/openmodu/onecatch/internal/app/worker"
	"github.com/openmodu/onecatch/internal/platform/processmode"
)

// Run returns false only for a normal desktop launch.
func Run() bool {
	processmode.Register()
	mode := os.Getenv(processmode.Env)
	_ = os.Unsetenv(processmode.Env)
	if mode != "" {
		switch mode {
		case "shell":
			shell.Run()
		case "askpass":
			askpass.Run()
		case "updater":
			updatehelper.Run()
		default:
			fmt.Fprintln(os.Stderr, "onecatch: unknown internal mode:", mode)
			os.Exit(2)
		}
		return true
	}
	if len(os.Args) < 2 {
		return false
	}
	switch os.Args[1] {
	case "project", "config":
		attachConsole()
		run := project.Run
		if os.Args[1] == "config" {
			run = project.Config
		}
		if err := run(context.Background(), os.Args[2:], os.Stdin, os.Stdout, os.Stderr); err != nil && !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "serve", "team", "team-daemon", "team-doctor", "team-agent":
		attachConsole()
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		var err error
		switch os.Args[1] {
		case "serve":
			err = phonehost.Run(ctx, os.Args[2:], os.Stdout, os.Stderr)
		case "team":
			err = teamcli.Run(ctx, os.Args[2:], os.Stdout, os.Stderr)
		case "team-agent":
			err = teamcli.RunAgent(ctx, os.Args[2:], os.Stdin, os.Stdout, os.Stderr)
		case "team-doctor":
			err = teamdaemon.Doctor(ctx, os.Args[2:], os.Stdout, os.Stderr)
		case "team-daemon":
			err = teamdaemon.Run(ctx, os.Args[2:], os.Stderr)
		}
		if err != nil && !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "worker":
		attachConsole()
		os.Args = append([]string{os.Args[0]}, os.Args[2:]...)
		worker.Run()
	case "--help", "-h":
		attachConsole()
		fmt.Fprintln(os.Stdout, "Usage: onecatch [config | project | serve | worker | team | team-daemon | team-doctor] [options]\n\nonecatch config          Configure permissions and default Agent\nonecatch project --help  Add, list or remove projects\nonecatch team --help     Configure the autonomous team, members, goals and routines\nonecatch serve --help    Phone access to the workbench and the autonomous team\nonecatch worker --help   Remote execution")
	default:
		return false
	}
	return true
}
