package main

import (
	"flag"
	"fmt"
	"io"
	"slices"
	"strings"
)

const version = "0.1.0"

var commandUsages = map[string]string{
	"outline":  "outline FILE",
	"get":      "get FILE (PATH | --id ID)",
	"keys":     "keys FILE",
	"find":     "find FILE... [--section PATH | --id ID] --match REGEX",
	"set-line": "set-line FILE (PATH | --id ID) --match REGEX --replace TEXT",
	"append":   "append FILE (PATH | --id ID)",
	"insert":   "insert FILE (PATH | --id ID) --after REGEX [--unique-key REGEX]",
	"set-body": "set-body FILE (PATH | --id ID)",
	"delete":   "delete FILE (PATH | --id ID)",
	"put":      "put FILE [--create]",
	"apply":    "apply FILE OPS.json",
	"version":  "version",
	"help":     "help [COMMAND]",
}

func printHelp(w io.Writer, command string, flags *flag.FlagSet) error {
	var help strings.Builder
	if command == "" {
		help.WriteString("Usage: orgtool [--format FORMAT] COMMAND [OPTIONS]\n\nCommands:\n")
		names := make([]string, 0, len(commandUsages))
		for name := range commandUsages {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			fmt.Fprintf(&help, "  %s\n", commandUsages[name])
		}
		help.WriteString("\nOptions:\n  --format FORMAT    Output format (text, json, or tsv)\n  --version          Print the version\n")
	} else {
		fmt.Fprintf(&help, "Usage: orgtool %s\n\nOptions:\n", commandUsages[command])
		if command != "help" && command != "version" {
			flags.VisitAll(func(f *flag.Flag) {
				name, description := flag.UnquoteUsage(f)
				fmt.Fprintf(&help, "  --%-17s %s\n", strings.TrimSpace(f.Name+" "+name), description)
			})
		}
	}
	help.WriteString("  --help, -h, help   Show help\n")
	if command == "insert" {
		help.WriteString("\nSearch the full section, including descendants. No anchor match exits 1.\nMultiple anchor matches exit 2. A matching unique key skips the edit.\n")
	}
	if command == "set-body" {
		help.WriteString("\nReplace the body with stdin, including empty input. The opening heading\nstays in place. Child headings are part of the replaced body.\n")
	}
	switch command {
	case "put":
		help.WriteString("\nReplace the entire file with stdin bytes, including empty input.\n")
	case "", "get", "find", "set-line", "append", "insert", "set-body", "delete", "apply":
		help.WriteString("\nEach path segment matches full sibling titles first. If none match,\n" +
			"orgtool removes a leading all-uppercase word and trailing :tags:\n" +
			"from heading titles and compares again. Output uses full titles.\n")
	}
	_, err := io.WriteString(w, help.String())
	return err
}
