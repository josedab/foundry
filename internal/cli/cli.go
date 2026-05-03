// Package cli provides the command-line interface for Foundry.
package cli

import (
	"fmt"
	"os"
	"strings"
)

// Command represents a CLI subcommand.
type Command struct {
	Name        string
	Description string
	Usage       string
	Run         func(args []string) error
	SubCommands map[string]*Command
}

// Root is the top-level CLI command.
var Root = &Command{
	Name:        "foundry",
	Description: "Foundry — AI workflow orchestrator",
	SubCommands: make(map[string]*Command),
}

// Register adds a subcommand to the root.
func Register(cmd *Command) {
	Root.SubCommands[cmd.Name] = cmd
}

// Execute runs the CLI with the given arguments.
func Execute(args []string) int {
	if len(args) < 2 {
		printUsage(Root)
		return 0
	}

	name := args[1]

	// Handle global flags
	switch name {
	case "--help", "-h", "help":
		printUsage(Root)
		return 0
	case "--version", "-v", "version":
		fmt.Println(Version)
		return 0
	}

	cmd, ok := Root.SubCommands[name]
	if !ok {
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", name)
		printUsage(Root)
		return 1
	}

	// Check for sub-subcommands
	if len(args) > 2 && cmd.SubCommands != nil {
		if sub, ok := cmd.SubCommands[args[2]]; ok {
			if err := sub.Run(args[3:]); err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				return 1
			}
			return 0
		}
	}

	if cmd.Run == nil {
		printCommandUsage(cmd)
		return 0
	}

	if err := cmd.Run(args[2:]); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	return 0
}

// Version is set at build time.
var Version = "dev"

func printUsage(root *Command) {
	fmt.Printf("Foundry — AI workflow orchestrator (v%s)\n\n", Version)
	fmt.Println("Usage: foundry <command> [arguments]")
	fmt.Println()
	fmt.Println("Commands:")

	// Fixed-width command listing
	maxLen := 0
	for name := range root.SubCommands {
		if len(name) > maxLen {
			maxLen = len(name)
		}
	}

	order := []string{"init", "validate", "run", "test", "deploy", "serve", "logs", "cost", "migrate", "version"}
	printed := make(map[string]bool)
	for _, name := range order {
		if cmd, ok := root.SubCommands[name]; ok {
			fmt.Printf("  %-*s  %s\n", maxLen+2, name, cmd.Description)
			printed[name] = true
		}
	}
	for name, cmd := range root.SubCommands {
		if !printed[name] {
			fmt.Printf("  %-*s  %s\n", maxLen+2, name, cmd.Description)
		}
	}

	fmt.Println()
	fmt.Println("Use \"foundry <command> --help\" for more information about a command.")
}

func printCommandUsage(cmd *Command) {
	fmt.Printf("Usage: foundry %s", cmd.Name)
	if cmd.Usage != "" {
		fmt.Printf(" %s", cmd.Usage)
	}
	fmt.Println()
	if cmd.Description != "" {
		fmt.Printf("\n%s\n", cmd.Description)
	}
	if len(cmd.SubCommands) > 0 {
		fmt.Println("\nSubcommands:")
		for name, sub := range cmd.SubCommands {
			fmt.Printf("  %-16s %s\n", name, sub.Description)
		}
	}
}

// ParseFlag extracts a flag value from args. Returns value and remaining args.
func ParseFlag(args []string, flag string) (string, []string) {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			remaining := make([]string, 0, len(args)-2)
			remaining = append(remaining, args[:i]...)
			remaining = append(remaining, args[i+2:]...)
			return args[i+1], remaining
		}
		if strings.HasPrefix(a, flag+"=") {
			val := strings.TrimPrefix(a, flag+"=")
			remaining := make([]string, 0, len(args)-1)
			remaining = append(remaining, args[:i]...)
			remaining = append(remaining, args[i+1:]...)
			return val, remaining
		}
	}
	return "", args
}

// HasFlag checks if a flag is present in args.
func HasFlag(args []string, flags ...string) bool {
	for _, a := range args {
		for _, f := range flags {
			if a == f {
				return true
			}
		}
	}
	return false
}
