package app

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/i9wa4/tmux-panepals/internal/cli"
)

type exitCoder interface {
	ExitCode() int
}

func splitCommand(args []string) (string, []string, bool) {
	if len(args) == 0 {
		return "", nil, false
	}
	return args[0], args[1:], true
}

// Main runs the public CLI, including its process exit and stream contract.
func Main() {
	// Top-level flags
	fs := flag.NewFlagSet("panepals", flag.ContinueOnError)
	showVersion := fs.Bool("version", false, "show version")
	showHelp := fs.Bool("help", false, "show help")
	configPath := fs.String("config", "", "path to config file (auto-detect from XDG_CONFIG_HOME if not specified)")

	fs.Usage = func() {
		printUsage(os.Stderr)
	}

	if err := cli.ValidateFlagDuplicates(fs, os.Args[1:]); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := fs.Parse(os.Args[1:]); err != nil {
		if err == flag.ErrHelp {
			return
		}
		os.Exit(1)
	}

	if *showVersion {
		_ = cli.RunVersion(os.Stdout, nil)
		return
	}

	if *showHelp {
		printUsage(os.Stdout)
		return
	}

	command, args, ok := splitCommand(fs.Args())
	if !ok {
		fs.Usage()
		return
	}

	configProvided := false
	fs.Visit(func(option *flag.Flag) {
		if option.Name == "config" {
			configProvided = true
		}
	})
	result := cli.Dispatch(command, args, cli.Config{ConfigPath: *configPath, ConfigProvided: configProvided}, cli.Handlers{
		Resources:    cli.RunResources,
		Skill:        cli.RunSkill,
		LaunchAgents: cli.RunLaunchAgents, ChannelSync: cli.RunWorkspaceChannelSync, GithubSync: cli.RunWorkspaceGithubSync, ChannelReport: cli.RunWorkspaceChannelReport, ChannelReportHeredoc: cli.RunWorkspaceChannelReportHeredoc,
		Pop: cli.RunWorkspacePop, GetSessionStatus: cli.RunWorkspaceGetStatus,
		GetStatusOneline: cli.RunWorkspaceGetStatusOneline, RefreshStatus: cli.RunWorkspaceRefreshStatus,
		ExecuteHeredoc: cli.RunWorkspaceExecuteHeredoc, SendHeredoc: cli.RunWorkspaceSendHeredoc, Execute: cli.RunWorkspaceExecute, Send: cli.RunWorkspaceSend,
		Heartbeat: cli.RunWorkspaceHeartbeat, ScheduleNext: cli.RunScheduleNext, Daemon: cli.RunDaemon,
		ApproveExecution: cli.RunWorkspaceApproveExecution, DeclineExecution: cli.RunWorkspaceDeclineExecution,
		Version: func(args []string) error { return cli.RunVersion(os.Stdout, args) }, Help: cli.RunHelp,
	})
	if result.Err != nil {
		if reported, ok := result.Err.(interface{ Reported() bool }); !ok || !reported.Reported() {
			fmt.Fprintf(os.Stderr, "%s: %v\n", result.Label, result.Err)
		}
		if result.ShowUsage {
			fs.Usage()
		}
		if err, ok := result.Err.(exitCoder); ok {
			os.Exit(err.ExitCode())
		}
		os.Exit(1)
	}
	if result.ShowUsage {
		fs.Usage()
	}
}

func printUsage(w io.Writer) {
	if err := cli.WriteHelp(w, w, nil); err != nil {
		_, _ = fmt.Fprintf(w, "failed to render help: %v\n", err)
	}
}
