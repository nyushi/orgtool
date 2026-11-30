package main

import (
	"crypto/sha256"
	"encoding/json"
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
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.StringVar(&out.format, "format", "text", "")
	options := commandOptions{}
	writes := writeOptions{}
	switch command {
	case "set-line", "append", "delete", "apply":
		if command != "apply" {
			flags.StringVar(&options.id, "id", "", "")
		}
		flags.StringVar(&writes.historyDir, "history-dir", "", "")
		flags.IntVar(&writes.keep, "keep", 0, "")
		flags.StringVar(&writes.validate, "validate", "", "")
		flags.StringVar(&writes.expectHash, "expect-hash", "", "")
		flags.BoolVar(&writes.dryRun, "dry-run", false, "")
		switch command {
		case "set-line":
			flags.StringVar(&writes.match, "match", "", "")
			flags.StringVar(&writes.replace, "replace", "", "")
		case "append":
			flags.StringVar(&writes.match, "unique-key", "", "")
		}
	case "get":
		flags.StringVar(&options.id, "id", "", "")
		flags.BoolVar(&options.bodyOnly, "body-only", false, "")
		flags.BoolVar(&options.json, "json", false, "")
		flags.IntVar(&options.nth, "nth", 0, "")
	case "find":
		flags.StringVar(&options.section, "section", "", "")
		flags.StringVar(&options.id, "id", "", "")
		flags.StringVar(&options.pattern, "match", "", "")
		flags.StringVar(&options.property, "prop", "", "")
		flags.StringVar(&options.fields, "fields", "file,section,line", "")
		flags.IntVar(&options.limit, "limit", 0, "")
		flags.IntVar(&options.nth, "nth", 0, "")
	}
	files, err := parseArgs(optionArgs, flags)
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

	supplied := make(map[string]bool)
	flags.Visit(func(f *flag.Flag) { supplied[f.Name] = true })
	if supplied["id"] && options.id == "" {
		return fmt.Errorf("--id must be nonempty")
	}
	if supplied["nth"] && options.nth < 1 {
		return fmt.Errorf("--nth must be positive")
	}
	if command == "find" {
		if len(files) == 0 || supplied["section"] == supplied["id"] || !supplied["match"] {
			return fmt.Errorf("usage: find FILE... (--section PATH | --id ID) --match REGEX")
		}
		if supplied["prop"] {
			key, _, ok := strings.Cut(options.property, "=")
			if !ok || key == "" {
				return fmt.Errorf("--prop requires KEY=VALUE")
			}
		}
		return find(out, files, options)
	}
	switch command {
	case "apply":
		if len(files) != 2 {
			return fmt.Errorf("usage: apply FILE OPS.json")
		}
	case "outline", "keys":
		if len(files) != 1 {
			return fmt.Errorf("usage: %s FILE", command)
		}
	case "get", "set-line", "append", "delete":
		if (supplied["id"] && len(files) != 1) || (!supplied["id"] && len(files) != 2) {
			return fmt.Errorf("usage: %s FILE (PATH | --id ID)", command)
		}
		if len(files) == 2 {
			options.section = files[1]
			if err := validatePath(options.section); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("expected one of outline, get, keys, find, set-line, append, delete, or apply")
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
	case "set-line", "append", "delete":
		return writeCommand(out, stdin, command, files[0], options, writes, supplied)
	}
	doc, err := readDocument(files[0])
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

func find(out *output, files []string, options commandOptions) error {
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
		doc, err := readDocument(file)
		if err != nil {
			return err
		}
		for _, h := range doc.selectHeadings(options.section, options.id, options.nth) {
			if (options.limit > 0 && matches == options.limit) || (hasProperty && !h.hasProperty(propKey, propValue)) {
				continue
			}
			scanLines(doc.data, h.body, h.end, func(_, _ int, line []byte) bool {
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
