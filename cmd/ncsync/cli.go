package main

import (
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
  serve       Run continuously (currently unavailable)
  sync-once   Run one synchronization (currently unavailable)
  status      Show runtime status (currently unavailable)
  check       Validate configuration without changing data
  enroll      Enroll a volume (currently unavailable)

Configuration precedence: built-in defaults, JSON file, then explicit NC_* overrides.
`

func runCLI(args []string, stdout, stderr io.Writer) int {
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
			return report(stderr, 3, "volume identity and enrollment verified; remaining runtime readiness checks are unavailable\n")
		}
		return report(stdout, 0, "configuration valid; no enrollment or readiness mutation performed\n")
	}
	if command == "enroll" {
		if err := enrollVolume(generation); err != nil {
			return reportVolumeError(stderr, "enroll", err)
		}
		return report(stdout, 0, "volume enrolled; mirror and private control directories are bound to this source and volume\n")
	}

	reason := map[string]string{
		"serve":     "volume guard, storage and controller are not connected",
		"sync-once": "volume guard and replacement synchronization engine are not connected",
		"status":    "bounded runtime status is not connected",
	}[command]
	return report(stderr, 3, "%s unavailable: %s\n", command, reason)
}

func reportVolumeError(w io.Writer, operation string, err error) int {
	code := 1
	switch {
	case errors.Is(err, volume.ErrIdentity):
		code = 2
	case errors.Is(err, volume.ErrNotEnrolled), errors.Is(err, volume.ErrUnsupported), errors.Is(err, volume.ErrLocked):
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
