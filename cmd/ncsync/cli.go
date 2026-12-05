package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"unicode"

	"ncsync/internal/config"
	"ncsync/internal/volume"
)

const usage = `Usage: ncsync <command> [--config PATH]

Commands:
  serve       Run continuously with polling, full enumeration and optional push
  sync-once   Run one synchronization pass and report durable pending work
  status      Show guarded reconciliation and audit coverage status
  check       Validate configuration without changing data
  enroll      Enroll an empty service volume

Configuration precedence: built-in defaults, JSON file, then explicit NC_* overrides.
`

func runCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "__ncsync-lock-probe" {
		if len(args) != 2 {
			return 2
		}
		if err := volume.RunDirectoryLockProbeHelper(args[1]); err != nil {
			return 1
		}
		return 0
	}
	return runCLIWithDependencies(args, stdout, stderr, config.LoadGeneration, volume.Check, volume.Enroll)
}

func runCLIWithLoader(args []string, stdout, stderr io.Writer, load func(string) (config.Generation, error)) int {
	return runCLIWithDependencies(args, stdout, stderr, load, volume.Check, volume.Enroll)
}

func runCLIWithDependencies(
	args []string,
	stdout, stderr io.Writer,
	load func(string) (config.Generation, error),
	checkVolume func(config.Generation) error,
	enrollVolume func(config.Generation) error,
) int {
	return runCLIWithRuntime(args, stdout, stderr, load, checkVolume, enrollVolume, runRuntimeCommand)
}

func runCLIWithRuntime(
	args []string,
	stdout, stderr io.Writer,
	load func(string) (config.Generation, error),
	checkVolume func(config.Generation) error,
	enrollVolume func(config.Generation) error,
	runtime runtimeCommand,
) int {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		if _, err := io.WriteString(stdout, usage); err != nil {
			return 1
		}
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	command := args[0]
	switch command {
	case "serve", "sync-once", "status", "check", "enroll":
	default:
		return report(stderr, 2, "unknown command %q\n%s", command, usage)
	}

	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "", "path to versioned JSON configuration")
	readiness := flags.Bool("readiness", false, "perform supported read-only readiness checks")
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		return report(stderr, 2, "unexpected argument %q\n", flags.Arg(0))
	}
	if *readiness && command != "check" {
		return report(stderr, 2, "--readiness is only valid with check\n")
	}

	generation, err := load(*configPath)
	if err != nil {
		return report(stderr, 2, "configuration error: %s\n", safeConfigError(err))
	}
	if command == "check" {
		if *readiness {
			if err := checkVolume(generation); err != nil {
				return reportVolumeError(stderr, "readiness check", err)
			}
			return report(stderr, 3, "volume identity and enrollment verified; storage_assurance=%s; remaining runtime readiness checks are unavailable (remote credentials and repository recovery are not checked by this read-only command)\n",
				storageAssurance(generation.Storage().Mode))
		}
		return report(stdout, 0, "configuration valid; no enrollment or readiness mutation performed\n")
	}
	if command == "enroll" {
		if err := enrollVolume(generation); err != nil {
			return reportVolumeError(stderr, "enroll", err)
		}
		return report(stdout, 0, "volume enrolled; storage_assurance=%s; mirror and private control directories are bound to this source and configured root\n",
			storageAssurance(generation.Storage().Mode))
	}
	result, err := runtime(context.Background(), command, generation)
	if err != nil {
		return report(stderr, 3, "%s", renderRuntimeFailure(err))
	}
	if result.Message != "" {
		writer := stdout
		if result.ExitCode != 0 {
			writer = stderr
		}
		return report(writer, result.ExitCode, "%s", result.Message)
	}
	return result.ExitCode
}

func reportVolumeError(w io.Writer, operation string, err error) int {
	code := 1
	switch {
	case errors.Is(err, volume.ErrIdentity):
		code = 2
	case errors.Is(err, volume.ErrNotEnrolled), errors.Is(err, volume.ErrUnsupported), errors.Is(err, volume.ErrUnsupportedMode), errors.Is(err, volume.ErrLocked):
		code = 3
	}
	return report(w, code, "%s unavailable: %s\n", operation, safeConfigError(err))
}

func report(w io.Writer, exitCode int, format string, args ...any) int {
	if _, err := fmt.Fprintf(w, format, args...); err != nil {
		return 1
	}
	return exitCode
}

func safeConfigError(err error) string {
	// Config decoding and validation errors identify fields, not values. Keep
	// diagnostics bounded and single-line if a future error wraps external text.
	message := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, strings.TrimSpace(err.Error()))
	if len(message) > 2048 {
		message = message[:2048]
	}
	return message
}
