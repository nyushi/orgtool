package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

type writeOptions struct {
	expectHash, match, replace, after string
	historyDir, validate              string
	lockDir                           string
	lockTimeout                       time.Duration
	keep                              int
	dryRun, create                    bool
}

func (options writeOptions) check(supplied map[string]bool) error {
	if supplied["lock-dir"] && options.lockDir == "" {
		return fmt.Errorf("--lock-dir requires a nonempty directory")
	}
	if options.lockTimeout < 0 {
		return fmt.Errorf("--lock-timeout must be nonnegative")
	}
	if supplied["history-dir"] != supplied["keep"] || (supplied["history-dir"] && (options.historyDir == "" || options.keep < 0)) {
		return fmt.Errorf("--history-dir DIR and --keep N must be used together with a nonempty DIR and nonnegative N")
	}
	if supplied["validate"] && strings.TrimSpace(options.validate) == "" {
		return fmt.Errorf("--validate requires a nonempty command")
	}
	return nil
}

type edit struct {
	command, path, id, replacement string
	pattern, after                 *regexp.Regexp
	input                          []byte
}

func writeCommand(out *output, stdin io.Reader, command, file string, address commandOptions, options writeOptions, supplied map[string]bool) error {
	if err := options.check(supplied); err != nil {
		return err
	}
	if command == "set-line" && (!supplied["match"] || !supplied["replace"]) {
		return fmt.Errorf("set-line requires --match REGEX and --replace TEXT")
	}
	operation := edit{command: command, path: address.section, id: address.id, replacement: options.replace}
	if err := operation.checkReplacement(); err != nil {
		return err
	}
	var err error
	if supplied["match"] || supplied["unique-key"] {
		operation.pattern, err = regexp.Compile(options.match)
		if err != nil {
			return err
		}
	}
	if command == "insert" {
		if !supplied["after"] {
			return fmt.Errorf("insert requires --after REGEX")
		}
		if err := operation.compileAfter(options.after); err != nil {
			return err
		}
	}
	if command == "append" || command == "insert" || command == "set-body" {
		operation.input, err = io.ReadAll(stdin)
		if err != nil {
			return err
		}
	}
	return writeEdits(out, file, options, supplied, []edit{operation})
}

func (edit *edit) compileAfter(pattern string) error {
	var err error
	edit.after, err = regexp.Compile(pattern)
	return err
}

func (edit edit) checkReplacement() error {
	if strings.ContainsAny(edit.replacement, "\r\n") {
		return fmt.Errorf("--replace must be a single line")
	}
	return nil
}

func putCommand(out *output, stdin io.Reader, file string, options writeOptions, supplied map[string]bool) error {
	if err := options.check(supplied); err != nil {
		return err
	}
	input, err := io.ReadAll(stdin)
	if err != nil {
		return err
	}
	return writeContent(out, file, options, supplied, func(_ []byte) ([]byte, error) {
		return input, nil
	})
}

func writeEdits(out *output, file string, options writeOptions, supplied map[string]bool, edits []edit) error {
	return writeContent(out, file, options, supplied, func(original []byte) ([]byte, error) {
		next := original
		for _, edit := range edits {
			var err error
			next, err = edit.apply(parseDocument(next))
			if err != nil {
				return nil, err
			}
		}
		if len(edits) > 1 && !bytes.Equal(original, next) {
			if err := checkTrailingNewline(original, next); err != nil {
				return nil, err
			}
		}
		return next, nil
	})
}

func resolveWriteTarget(file string, create bool) (string, error) {
	// Resolve symlinks so aliases share the same lock and rename updates
	// the target of the symlink.
	absolute := file
	if !filepath.IsAbs(absolute) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		// Keep any ".." components until symlink resolution.
		absolute = cwd + string(filepath.Separator) + file
	}
	target, err := filepath.EvalSymlinks(absolute)
	if !create || !errors.Is(err, os.ErrNotExist) {
		return target, err
	}

	// Resolve the parent before naming a missing target so concurrent
	// creation through different aliases uses the same lock.
	parent, name := filepath.Split(absolute)
	if name == "" || name == "." || name == ".." {
		return "", err
	}
	parent, err = filepath.EvalSymlinks(parent)
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, name), nil
}

func writeContent(out *output, file string, options writeOptions, supplied map[string]bool, candidate func([]byte) ([]byte, error)) error {
	target, err := resolveWriteTarget(file, options.create)
	if err != nil {
		return err
	}
	if !options.dryRun {
		lock, err := lockFile(target, options.lockDir, options.lockTimeout)
		if err != nil {
			return err
		}
		defer lock.Close()
	}

	stat := os.Stat
	if options.create {
		// In particular, refuse to replace a dangling symlink at a path
		// that could not be resolved before taking the lock.
		stat = os.Lstat
	}
	info, err := stat(target)
	missing := options.create && errors.Is(err, os.ErrNotExist)
	mode := os.FileMode(0600)
	var original []byte
	if !missing {
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", file)
		}
		mode = info.Mode()
		original, err = os.ReadFile(target)
		if err != nil {
			return err
		}
	}
	if supplied["expect-hash"] && (missing || options.expectHash != fmt.Sprintf("%x", sha256.Sum256(original))) {
		return &problem{"hash_mismatch", "file hash differs from --expect-hash", "Read the file again with get --json."}
	}
	next, err := candidate(original)
	if err != nil {
		return err
	}
	if !missing && bytes.Equal(original, next) {
		return nil
	}
	if options.dryRun {
		return writeDiff(out, file, original, next)
	}
	if err := validateContent(options.validate, next); err != nil {
		return err
	}
	if !missing && options.historyDir != "" {
		return replaceWithHistory(target, original, next, mode, options)
	}
	return replaceFile(target, next, mode)
}

func (edit edit) apply(doc *document) ([]byte, error) {
	matches := doc.selectHeadings(edit.path, edit.id, 0)
	if len(matches) == 0 {
		return nil, noMatch("no section matches the address", "Check the path or ID.")
	}
	if len(matches) > 1 {
		return nil, &problem{"ambiguous_address", "more than one section matches the address", "Use a unique path or ID."}
	}
	h := matches[0]
	var change splice
	var err error
	switch edit.command {
	case "set-line":
		change, err = setLine(doc.data, h, edit.pattern, edit.replacement)
	case "append":
		change = appendSection(doc.data, h, edit.input, edit.pattern)
	case "insert":
		change, err = insertAfter(doc.data, h, edit.input, edit.after, edit.pattern)
	case "set-body":
		change = replaceBody(doc.data, h, edit.input)
	case "delete":
		change = splice{start: h.start, end: h.end}
	}
	if err != nil {
		return nil, err
	}
	if bytes.Equal(doc.data[change.start:change.end], change.replacement) {
		return doc.data, nil
	}
	next := make([]byte, 0, len(doc.data)-(change.end-change.start)+len(change.replacement))
	next = append(next, doc.data[:change.start]...)
	next = append(next, change.replacement...)
	next = append(next, doc.data[change.end:]...)
	return next, checkTrailingNewline(doc.data, next)
}

type splice struct {
	start, end  int
	replacement []byte
}

func setLine(data []byte, h *heading, pattern *regexp.Regexp, replacement string) (splice, error) {
	var change splice
	matches := 0
	scanLines(data, h.body, h.end, func(start, _ int, line []byte) bool {
		if pattern.Match(line) {
			matches++
			change = splice{start, start + len(line), []byte(replacement)}
		}
		return matches < 2
	})
	switch matches {
	case 0:
		return splice{}, noMatch("no lines match --match", "Check the section and regular expression.")
	case 2:
		return splice{}, fmt.Errorf("--match matched more than one line")
	default:
		return change, nil
	}
}

func checkTrailingNewline(original, next []byte) error {
	if len(next) != 0 && hasFinalNewline(next) != hasFinalNewline(original) {
		return fmt.Errorf("edit cannot preserve the file's trailing newline state within the target range")
	}
	return nil
}

func hasFinalNewline(data []byte) bool {
	return len(data) != 0 && data[len(data)-1] == '\n'
}

func replaceBody(data []byte, h *heading, input []byte) splice {
	change := splice{start: h.body, end: h.end}
	if len(input) == 0 {
		return change
	}

	eol := insertionEOL(data, h.body)
	if h.end == len(data) && !hasFinalNewline(data) {
		for hasFinalNewline(input) {
			input = trimFinalLineEnding(input)
		}
		if len(input) > 0 && h.body == len(data) && h.body > h.start {
			// An unterminated heading needs a separator before its new body.
			input = append(append([]byte(nil), eol...), input...)
		}
	} else if !hasFinalNewline(input) {
		input = append(append([]byte(nil), input...), eol...)
	}
	change.replacement = input
	return change
}

func appendSection(data []byte, h *heading, input []byte, key *regexp.Regexp) splice {
	change := splice{start: h.end, end: h.end}
	if len(input) == 0 {
		return change
	}
	if containsMatchingLine(data, h.body, h.end, key) {
		return change
	}
	return insertText(data, h.end, input, insertionEOL(data, h.end))
}

func insertAfter(data []byte, h *heading, input []byte, after, key *regexp.Regexp) (splice, error) {
	if containsMatchingLine(data, h.start, h.end, key) {
		return splice{}, nil
	}

	position, matches := 0, 0
	scanLines(data, h.start, h.end, func(_, next int, line []byte) bool {
		if after.Match(line) {
			position = next
			matches++
		}
		return matches < 2
	})
	switch matches {
	case 0:
		return splice{}, noMatch("no lines match --after", "Check the section and regular expression.")
	case 2:
		return splice{}, fmt.Errorf("--after matched more than one line")
	}

	eol := insertionEOL(data, position)
	if len(eol) == 2 {
		input = bytes.ReplaceAll(bytes.ReplaceAll(input, eol, []byte("\n")), []byte("\n"), eol)
	}

	// insertText consumes one terminal line ending at unterminated EOF.
	// Consume extra terminal blank lines there to keep the last line unterminated.
	if position == len(data) && !hasFinalNewline(data) {
		for hasFinalNewline(trimFinalLineEnding(input)) {
			input = trimFinalLineEnding(input)
		}
	}
	return insertText(data, position, input, eol), nil
}

func containsMatchingLine(data []byte, start, end int, key *regexp.Regexp) bool {
	if key == nil {
		return false
	}
	exists := false
	scanLines(data, start, end, func(_, _ int, line []byte) bool {
		exists = key.Match(line)
		return !exists
	})
	return exists
}

func insertionEOL(data []byte, position int) []byte {
	eol := []byte("\n")
	i := bytes.LastIndexByte(data[:position], '\n')
	if i < 0 {
		if offset := bytes.IndexByte(data[position:], '\n'); offset >= 0 {
			i = position + offset
		}
	}
	if i > 0 && data[i-1] == '\r' {
		eol = []byte("\r\n")
	}
	return eol
}

func trimFinalLineEnding(input []byte) []byte {
	if hasFinalNewline(input) {
		return bytes.TrimSuffix(input[:len(input)-1], []byte("\r"))
	}
	return input
}

func insertText(data []byte, position int, input, eol []byte) splice {
	change := splice{start: position, end: position}
	if len(input) == 0 {
		return change
	}
	if position == len(data) && !hasFinalNewline(data) {
		input = trimFinalLineEnding(input)
		if len(input) == 0 {
			return change
		}
		if position > 0 {
			change.replacement = append(change.replacement, eol...)
		}
		change.replacement = append(change.replacement, input...)
	} else {
		change.replacement = append(change.replacement, input...)
		if !hasFinalNewline(input) {
			change.replacement = append(change.replacement, eol...)
		}
	}
	return change
}

const defaultLockTimeout = 2 * time.Second

func lockFile(target, dir string, timeout time.Duration) (*os.File, error) {
	if dir == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			return nil, fmt.Errorf("locate user cache for locks (use --lock-dir to override): %w", err)
		}
		dir = filepath.Join(cache, "orgtool", "locks")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create lock directory %q: %w", dir, err)
	}

	// The lock inode stays in place across target renames and lock releases.
	path := filepath.Join(dir, fmt.Sprintf("%x.lock", sha256.Sum256([]byte(target))))
	lock, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open lock file %q: %w", path, err)
	}
	info, err := lock.Stat()
	if err != nil {
		lock.Close()
		return nil, fmt.Errorf("inspect lock file %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		lock.Close()
		return nil, fmt.Errorf("lock file %q must be a regular file", path)
	}
	deadline := time.Now().Add(timeout)
	for {
		err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return lock, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EINTR) {
			lock.Close()
			return nil, fmt.Errorf("acquire lock %q: %w", path, err)
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			lock.Close()
			return nil, &problem{"lock_timeout", "timed out waiting for the file lock", "Retry after the other writer finishes."}
		}
		time.Sleep(min(remaining, 20*time.Millisecond))
	}
}

func replaceFile(target string, data []byte, mode os.FileMode) error {
	temp, err := os.CreateTemp(filepath.Dir(target), ".orgtool-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	if _, err := temp.Write(data); err != nil {
		return err
	}
	if err := temp.Chmod(mode); err != nil {
		return err
	}
	if err := temp.Sync(); err != nil {
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), target)
}
