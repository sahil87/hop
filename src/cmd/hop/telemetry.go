package main

import (
	"strings"

	"github.com/sahil87/shll/src/telemetry"
)

// telemetryTool is hop's name in the toolkit's shared telemetry contract
// (github.com/sahil87/shll/src/telemetry, contract-v1.md). The collector
// allowlists tool names, so this is exactly "hop".
const telemetryTool = "hop"

// The two spellings of hop's version probe. Cobra adds the -v shorthand to the
// root command alongside --version (see rootCmd.Version in main); the
// telemetry library only knows the long one.
const (
	versionShorthand = "-v"
	versionFlag      = "--version"
)

// runWithPing wraps one hop invocation in the toolkit's usage ping: it starts
// the ping (which returns at once), runs the command, then gives the ping its
// bounded wait (at most 300 ms) before handing back the exit code. Every path
// that ends the process goes through here, so the wait is never skipped.
//
// The library owns every rule — once per UTC day, nothing from development
// builds or CI, the opt-outs, the one-time stderr notice, and which
// invocations are housekeeping. It writes nothing to stdout and returns no
// error, so the command behaves the same whether or not a ping went out. hop
// only says who is asking (telemetryTool, version) and what was typed.
func runWithPing(osArgs []string, run func() int) int {
	ping := telemetry.Start(telemetryTool, version, pingArgs(osArgs))
	code := run()
	ping.Wait()
	return code
}

// selectionWord stands in for the user's selection in the words handed to the
// telemetry library. A repo, worktree or group can be called anything,
// including a word the library treats as housekeeping when it comes first
// ("version"), so the selection's own spelling is never passed on.
const selectionWord = "<selection>"

// pingArgs returns the words the telemetry library classifies this invocation
// by; the library skips housekeeping (shell-init, completion, help, --version,
// update, ...). A nil result means hop has already decided the invocation is
// use. osArgs is os.Args (osArgs[0] is the binary name).
//
// A --shim-plan call is the shell shim asking, on the user's behalf, how to
// dispatch the words the user typed, so it is classified by those words and
// not by its own argv: `hop shell-init zsh` re-sourced through the shim stays
// housekeeping, and `hop webapp` is a person jumping to a repo.
//
// The words follow hop's grammar:
//
//   - No words, a leading flag, a subcommand or a completion entrypoint: the
//     words are hop's own, and the library's list applies to them as typed.
//   - A selection whose action the shim carries out (a jump, `cd`, tool-form
//     such as `hop webapp ls -h`): use. The --shim-plan call is the only time
//     the binary runs, and a -h there belongs to the command the shim runs.
//   - A selection whose action the binary parses itself (`where`, `open`, a
//     batch verb, or anything on a direct call): the action's words are passed
//     on, so `hop webapp where --help` is still a request for hop's help.
func pingArgs(osArgs []string) []string {
	if len(osArgs) == 0 {
		return nil
	}
	words, viaShim := extractShimPlan(osArgs)
	if !viaShim {
		words = osArgs[1:]
	}
	words = spellOutVersionFlag(words)
	if len(words) == 0 || strings.HasPrefix(words[0], "-") || isCompletionToken(words[0]) || isKnownSubcommand(words[0]) {
		return words
	}
	action := words[1:]
	if viaShim && (len(action) == 0 || !isBinaryVerb(action[0])) {
		return nil
	}
	return append([]string{selectionWord}, action...)
}

// spellOutVersionFlag returns words with hop's -v shorthand written as
// --version, the only spelling of the version probe the telemetry library
// knows. Like the library's own scan, it stops at a "--" separator.
func spellOutVersionFlag(words []string) []string {
	out := make([]string, len(words))
	copy(out, words)
	for i, word := range out {
		if word == "--" {
			break
		}
		if word == versionShorthand {
			out[i] = versionFlag
		}
	}
	return out
}
