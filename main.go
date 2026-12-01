package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

type problem struct {
	Kind    string `json:"error"`
	Message string `json:"message"`
	Hint    string `json:"hint"`
}

func (p *problem) Error() string { return p.Message }

func noMatch(message, hint string) error {
	return &problem{"no_match", message, hint}
}

type output struct {
	format string
	writer io.Writer
}

var tsvEscaper = strings.NewReplacer("\\", `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`)

func (out output) row(fields ...string) error {
	if out.format == "tsv" {
		for i := range fields {
			fields[i] = tsvEscaper.Replace(fields[i])
		}
	}
	_, err := fmt.Fprintln(out.writer, strings.Join(fields, "\t"))
	return err
}

func (out output) json(value any) error {
	return json.NewEncoder(out.writer).Encode(value)
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	return runWithInput(args, os.Stdin, stdout, stderr)
}

func runWithInput(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printHelp(stderr, "", nil)
		return 2
	}
	out := output{"text", stdout}
	err := execute(args, stdin, &out)
	if err == nil {
		return 0
	}
	p, ok := err.(*problem)
	code := 2
	if !ok {
		p = &problem{"invalid_input", err.Error(), "Check the arguments, input files, and output destination."}
	} else {
		switch p.Kind {
		case "no_match":
			code = 1
		case "ambiguous_address":
			code = 3
		case "hash_mismatch":
			code = 4
		case "validation_rejected":
			code = 5
		case "lock_timeout":
			code = 6
		}
	}
	if out.format == "json" {
		_ = out.json(p)
	} else {
		fmt.Fprintf(stderr, "%s: %s\n%s\n", p.Kind, p.Message, p.Hint)
	}
	return code
}

// parseArgs accepts options before or after positional arguments. Continue
// parsing after an error so a later --format can still select error output.
func parseArgs(args []string, flags *flag.FlagSet) ([]string, error) {
	var positional []string
	var firstError error
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if arg == "--help" || arg == "-h" {
			return nil, flag.ErrHelp
		}
		if !strings.HasPrefix(arg, "--") {
			positional = append(positional, arg)
			continue
		}
		name, value, hasValue := strings.Cut(arg[2:], "=")
		option := flags.Lookup(name)
		var err error
		switch {
		case option == nil:
			err = fmt.Errorf("unknown option --%s", name)
		case hasValue:
			err = flags.Set(name, value)
		default:
			if boolean, ok := option.Value.(interface{ IsBoolFlag() bool }); ok && boolean.IsBoolFlag() {
				err = flags.Set(name, "true")
			} else if i+1 < len(args) && !strings.HasPrefix(args[i+1], "--") {
				i++
				err = flags.Set(name, args[i])
			} else {
				err = fmt.Errorf("--%s requires a value", name)
			}
		}
		if firstError == nil {
			firstError = err
		}
	}
	return positional, firstError
}

func execute(args []string, stdin io.Reader, out *output) error {
	// Recognize the global format option before the command as well.
	commandIndex := 0
	for commandIndex < len(args) {
		arg := args[commandIndex]
		if arg == "--format" && commandIndex+1 < len(args) {
			commandIndex += 2
		} else if strings.HasPrefix(arg, "--format=") {
			commandIndex++
		} else {
			break
		}
	}

	var command string
	optionArgs := args
	if commandIndex < len(args) {
		command = args[commandIndex]
		optionArgs = append(append([]string(nil), args[:commandIndex]...), args[commandIndex+1:]...)
	}
	switch command {
	case "--help", "-h":
		return printHelp(out.writer, "", nil)
	case "help":
		helpArgs := args[commandIndex+1:]
		if len(helpArgs) == 0 {
			return printHelp(out.writer, "", nil)
		}
		if len(helpArgs) != 1 {
			return fmt.Errorf("usage: help [COMMAND]")
		}
		switch helpArgs[0] {
		case "--help", "-h":
			command = "help"
		default:
			command = helpArgs[0]
		}
		optionArgs = []string{"--help"}
	case "--version":
		command = "version"
	}
	usage, known := commandUsages[command]
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.StringVar(&out.format, "format", "text", "Output format (text, json, or tsv)")
	options := commandOptions{}
	writes := writeOptions{}
	switch command {
	case "set-line", "append", "insert", "set-body", "delete", "apply", "put":
		if command != "apply" && command != "put" {
			flags.StringVar(&options.id, "id", "", "Select by ID")
		}
		flags.StringVar(&writes.lockDir, "lock-dir", "", "Store lock files in `DIR` (default: orgtool/locks under the user cache directory)")
		flags.DurationVar(&writes.lockTimeout, "lock-timeout", defaultLockTimeout, "Wait up to `DURATION` for the lock (Go duration, default: 2s)")
		flags.StringVar(&writes.historyDir, "history-dir", "", "Save previous versions in DIR")
		flags.IntVar(&writes.keep, "keep", 0, "Retain N previous versions")
		flags.StringVar(&writes.validate, "validate", "", "Run CMD against the proposed file")
		flags.StringVar(&writes.expectHash, "expect-hash", "", "Require the current SHA-256 hash to match HASH")
		flags.BoolVar(&writes.dryRun, "dry-run", false, "Preview the edit as a diff")
		switch command {
		case "put":
			flags.BoolVar(&writes.create, "create", false, "Allow creating a missing file with mode 0600")
		case "set-line":
			flags.StringVar(&writes.match, "match", "", "Match lines using REGEX")
			flags.StringVar(&writes.replace, "replace", "", "Replace the matching line with literal TEXT")
		case "insert":
			flags.StringVar(&writes.after, "after", "", "Insert stdin after the line matching REGEX")
			flags.StringVar(&writes.match, "unique-key", "", "Skip the insert if REGEX already matches")
		case "append":
			flags.StringVar(&writes.match, "unique-key", "", "Skip the append if REGEX already matches")
		}
	case "get":
		flags.StringVar(&options.id, "id", "", "Select by ID")
		flags.BoolVar(&options.bodyOnly, "body-only", false, "Omit the opening heading line")
		flags.BoolVar(&options.json, "json", false, "Use JSON output")
		flags.IntVar(&options.nth, "nth", 0, "Select occurrence N within each file")
	case "find":
		flags.StringVar(&options.section, "section", "", "Search the selected heading path")
		flags.StringVar(&options.id, "id", "", "Select by ID")
		flags.StringVar(&options.pattern, "match", "", "Match lines using REGEX")
		flags.StringVar(&options.property, "prop", "", "Filter by KEY=VALUE")
		flags.StringVar(&options.fields, "fields", "file,section,line", "Select comma-separated output fields")
		flags.IntVar(&options.limit, "limit", 0, "Return at most N matches (0 means unlimited)")
		flags.IntVar(&options.nth, "nth", 0, "Select occurrence N within each file")
	}
	if known && commandIndex+2 == len(args) && args[commandIndex+1] == "help" {
		return printHelp(out.writer, command, flags)
	}
	files, err := parseArgs(optionArgs, flags)
	if errors.Is(err, flag.ErrHelp) {
		if !known {
			return fmt.Errorf("unknown command %q (see orgtool --help)", command)
		}
		return printHelp(out.writer, command, flags)
	}
	if options.json {
		out.format = "json"
	}
	if err != nil {
		return err
	}
	switch out.format {
	case "text", "json", "tsv":
	default:
		return fmt.Errorf("unknown format %q", out.format)
	}

	if command == "version" {
		if len(files) != 0 {
			return fmt.Errorf("usage: %s", usage)
		}
		_, err := fmt.Fprintln(out.writer, "orgtool "+version)
		return err
	}
	supplied := make(map[string]bool)
	flags.Visit(func(f *flag.Flag) { supplied[f.Name] = true })
	if supplied["id"] && options.id == "" {
		return fmt.Errorf("--id must be nonempty")
	}
	if supplied["nth"] && options.nth < 1 {
		return fmt.Errorf("--nth must be positive")
	}
	if command == "find" {
		if len(files) == 0 || (supplied["section"] && supplied["id"]) || !supplied["match"] {
			return fmt.Errorf("usage: %s", usage)
		}
		if supplied["prop"] {
			key, _, ok := strings.Cut(options.property, "=")
			if !ok || key == "" {
				return fmt.Errorf("--prop requires KEY=VALUE")
			}
		}
		wholeFile := !supplied["section"] && !supplied["id"]
		if wholeFile && supplied["nth"] {
			return fmt.Errorf("--nth requires --section or --id")
		}
		return find(out, stdin, files, options, wholeFile)
	}
	switch command {
	case "apply":
		if len(files) != 2 {
			return fmt.Errorf("usage: %s", usage)
		}
	case "outline", "keys", "put":
		if len(files) != 1 {
			return fmt.Errorf("usage: %s", usage)
		}
	case "get", "set-line", "append", "insert", "set-body", "delete":
		if (supplied["id"] && len(files) != 1) || (!supplied["id"] && len(files) != 2) {
			return fmt.Errorf("usage: %s", usage)
		}
		if len(files) == 2 {
			options.section = files[1]
			if err := validatePath(options.section); err != nil {
				return err
			}
		}
	default:
		if known {
			return fmt.Errorf("usage: %s", usage)
		}
		return fmt.Errorf("unknown command %q (see orgtool --help)", command)
	}
	switch command {
	case "set-line", "append", "insert", "set-body", "delete", "apply", "put":
		if files[0] == "-" {
			return fmt.Errorf("%s requires a writable file path; stdin (-) is unsupported", command)
		}
	}
	switch command {
	case "apply":
		if err := writes.check(supplied); err != nil {
			return err
		}
		edits, err := readOperations(files[1])
		if err != nil {
			return err
		}
		return writeEdits(out, files[0], writes, supplied, edits)
	case "put":
		return putCommand(out, stdin, files[0], writes, supplied)
	case "set-line", "append", "insert", "set-body", "delete":
		return writeCommand(out, stdin, command, files[0], options, writes, supplied)
	}
	doc, err := readInputDocument(files[0], stdin)
	if err != nil {
		return err
	}
	switch command {
	case "outline":
		return outline(out, doc)
	case "keys":
		return keys(out, doc)
	default:
		return get(out, doc, options)
	}
}

type commandOptions struct {
	id, section, pattern, property, fields string
	nth, limit                             int
	bodyOnly, json                         bool
}

func outline(out *output, doc *document) error {
	if out.format == "json" {
		return out.json(doc.headings)
	}
	for _, h := range doc.headings {
		if err := out.row(strconv.Itoa(h.Depth), strconv.Itoa(h.Line), strconv.Itoa(h.Characters), h.Path); err != nil {
			return err
		}
	}
	return nil
}

type sectionResult struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Content string `json:"content"`
}

func get(out *output, doc *document, options commandOptions) error {
	headings := doc.selectHeadings(options.section, options.id, options.nth)
	if len(headings) == 0 {
		return noMatch("no section matches the address", "Check the path, ID, or --nth value.")
	}
	results := make([]sectionResult, 0, len(headings))
	for _, h := range headings {
		start := h.start
		if options.bodyOnly {
			start = h.body
		}
		content := doc.data[start:h.end]
		switch out.format {
		case "text":
			if _, err := out.writer.Write(content); err != nil {
				return err
			}
		case "tsv":
			if err := out.row(h.Path, strconv.Itoa(h.Line), string(content)); err != nil {
				return err
			}
		case "json":
			results = append(results, sectionResult{h.Path, h.Line, string(content)})
		}
	}
	if out.format == "json" {
		return out.json(struct {
			Hash     string          `json:"hash"`
			Sections []sectionResult `json:"sections"`
		}{fmt.Sprintf("%x", sha256.Sum256(doc.data)), results})
	}
	return nil
}

type keyResult struct {
	Kind  string `json:"kind"`
	Path  string `json:"path"`
	Key   string `json:"key"`
	Value string `json:"value"`
}

func keys(out *output, doc *document) error {
	rows := []keyResult{}
	for _, keyword := range doc.keywords {
		rows = append(rows, keyResult{"keyword", "", keyword.key, keyword.value})
	}
	for _, h := range doc.headings {
		for _, property := range h.properties {
			rows = append(rows, keyResult{"property", h.Path, property.key, property.value})
		}
	}
	if out.format == "json" {
		return out.json(rows)
	}
	for _, row := range rows {
		if err := out.row(row.Kind, row.Path, row.Key, row.Value); err != nil {
			return err
		}
	}
	return nil
}

func find(out *output, stdin io.Reader, files []string, options commandOptions, wholeFile bool) error {
	if err := validatePath(options.section); err != nil {
		return err
	}
	pattern, err := regexp.Compile(options.pattern)
	if err != nil {
		return err
	}
	if options.limit < 0 {
		return fmt.Errorf("--limit must be nonnegative")
	}
	propKey, propValue, hasProperty := strings.Cut(options.property, "=")
	fields := strings.Split(options.fields, ",")
	for i, field := range fields {
		field = strings.TrimSpace(field)
		switch field {
		case "file", "section", "line":
			fields[i] = field
		default:
			return fmt.Errorf("unknown find field %q", field)
		}
	}

	matches := 0
	var results []map[string]string
	for _, file := range files {
		doc, err := readInputDocument(file, stdin)
		if file == "-" {
			stdin = strings.NewReader("")
		}
		if err != nil {
			return err
		}
		var headings []*heading
		if wholeFile {
			headings = append([]*heading{&doc.preamble}, doc.headings...)
		} else {
			headings = doc.selectHeadings(options.section, options.id, options.nth)
		}
		for i, h := range headings {
			if (options.limit > 0 && matches == options.limit) || (hasProperty && !h.hasProperty(propKey, propValue)) {
				continue
			}
			start, end := h.body, h.end
			if wholeFile {
				start, end = h.start, len(doc.data)
				if i+1 < len(headings) {
					end = headings[i+1].start
				}
			}
			scanLines(doc.data, start, end, func(_, _ int, line []byte) bool {
				if pattern.Match(line) {
					values := map[string]string{"file": file, "section": h.Path, "line": string(line)}
					row := make(map[string]string, len(fields))
					for _, field := range fields {
						row[field] = values[field]
					}
					results = append(results, row)
					matches++
				}
				return options.limit == 0 || matches < options.limit
			})
		}
	}
	if matches == 0 {
		return noMatch("no lines match", "Check the section, regular expression, and property filter.")
	}
	if out.format == "json" {
		return out.json(results)
	}
	for _, result := range results {
		row := make([]string, len(fields))
		for i, field := range fields {
			row[i] = result[field]
		}
		if err := out.row(row...); err != nil {
			return err
		}
	}
	return nil
}
