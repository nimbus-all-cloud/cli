// Command nimbus is the Nimbus CLI: an ephemeral test runner (`nimbus test`),
// a stale-state reaper (`nimbus reap`), state-pod sharing (`nimbus pod`),
// licensing (`nimbus license`), and a version reporter.
//
// Subcommands self-register via registerCommand in their own files (init),
// so new subcommands never need to edit this dispatcher.
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	"github.com/nimbus-all-cloud/emulator/pkg/app"
	buildversion "github.com/nimbus-all-cloud/emulator/pkg/version"
)

// version is the CLI build version.
var version = buildversion.Current

type command struct {
	usage string
	fn    func(args []string) int
}

var commands = map[string]command{}

// registerCommand adds a subcommand. Called from init() in each subcommand's
// file.
func registerCommand(name, usage string, fn func(args []string) int) {
	commands[name] = command{usage: usage, fn: fn}
}

func main() {
	if filepath.Base(os.Args[0]) == "nimbus-server" {
		os.Exit(app.RunMain())
	}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	if args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		usage(stdout)
		return 0
	}
	cmd, ok := commands[args[0]]
	if !ok {
		fmt.Fprintf(stderr, "nimbus: unknown command %q\n\n", args[0])
		usage(stderr)
		return 2
	}
	return cmd.fn(args[1:])
}

func usage(w io.Writer) {
	fmt.Fprint(w, "nimbus — cloud emulator CLI\n\nUsage:\n")
	names := make([]string, 0, len(commands))
	for name := range commands {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(w, "  %s\n", commands[name].usage)
	}
}

func init() {
	registerCommand("version", "nimbus version\n      Print the CLI version.",
		func(args []string) int {
			fmt.Fprintf(os.Stdout, "nimbus %s\n", version)
			return 0
		})
}
