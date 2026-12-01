package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInsertRange(t *testing.T) {
	const prefix = "#+title: Paper  \n"
	const section = "* TODO Shapes :fold:\n** Triangle\n- 状態: drafted  \ncrease\n"
	const suffix = "* Scraps\n- 状態: discarded\n"
	const input = "- Note: fold twice"
	file := writeFixture(t, prefix+section+suffix)
	invokeWrite(t, 0, input, "insert", file, "Shapes", "--after", "^- 状態:")
	checkWriteFixture(t, file, prefix+strings.Replace(section, "crease", input+"\ncrease", 1)+suffix)
}

func TestInsertMatchCounts(t *testing.T) {
	const original = "* Shapes\nmark oval\n** Folds\nmark square\n* Scraps\nmark triangle\n"
	for _, tc := range []struct {
		pattern string
		code    int
	}{{"^mark triangle$", 1}, {"^mark ", 2}} {
		t.Run(tc.pattern, func(t *testing.T) {
			file := writeFixture(t, original)
			invokeWrite(t, tc.code, "new", "insert", file, "Shapes", "--after", tc.pattern)
			checkWriteFixture(t, file, original)
		})
	}
}

func TestInsertUniqueKey(t *testing.T) {
	const original = "* Shapes\nmark oval\n"
	const input = "note"
	file := writeFixture(t, original)
	history := filepath.Join(t.TempDir(), "history")
	args := []string{"insert", file, "Shapes", "--unique-key", "^note$", "--history-dir", history, "--keep", "3"}
	invokeWrite(t, 0, input, append(args, "--after", "^mark ")...)
	for _, pattern := range []string{"^mark ", "^missing$", ".*"} {
		invokeWrite(t, 0, input, append(args, "--after", pattern, "--validate", "exit 1")...)
		checkWriteFixture(t, file, original+"note\n")
	}
	entries, err := os.ReadDir(history)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one snapshot, got %v (%v)", entries, err)
	}
}

func TestInsertLineEndings(t *testing.T) {
	for _, tc := range []struct {
		name, original, input, want string
	}{
		{"CRLF interior", "* Shapes\r\nanchor\r\nnext\r\n", "one\ntwo\r\n", "* Shapes\r\nanchor\r\none\r\ntwo\r\nnext\r\n"},
		{"CRLF EOF", "* Shapes\r\nanchor", "one\ntwo\n", "* Shapes\r\nanchor\r\none\r\ntwo"},
		{"LF EOF", "* Shapes\nanchor", "one\n\n", "* Shapes\nanchor\none"},
		{"LF terminated EOF", "* Shapes\nanchor\n", "one", "* Shapes\nanchor\none\n"},
		{"empty input", "* Shapes\nanchor", "", "* Shapes\nanchor"},
		{"blank input at unterminated EOF", "* Shapes\nanchor", "\r\n", "* Shapes\nanchor"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := writeFixture(t, tc.original)
			invokeWrite(t, 0, tc.input, "insert", file, "Shapes", "--after", "^anchor$")
			checkWriteFixture(t, file, tc.want)
		})
	}
}

func TestInsertOpeningHeading(t *testing.T) {
	file := writeFixture(t, "* Shapes\nanchor\n")
	invokeWrite(t, 0, "new", "insert", file, "Shapes", "--after", "^\\* Shapes$")
	checkWriteFixture(t, file, "* Shapes\nnew\nanchor\n")
}

func TestApplyInsert(t *testing.T) {
	const original = "* Shapes\n:PROPERTIES:\n:ID: shapes-01\n:END:\nanchor\n"
	const want = original + "one\ntwo\n"
	ops := filepath.Join(t.TempDir(), "ops.json")
	if err := os.WriteFile(ops, []byte(`[{"op":"insert","id":"shapes-01","after":"^anchor$","text":"one\ntwo","unique-key":"^one$"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Run("CLI", func(t *testing.T) {
		file := writeFixture(t, original)
		invokeWrite(t, 0, "one\ntwo", "insert", file, "--id", "shapes-01", "--after", "^anchor$", "--unique-key", "^one$")
		checkWriteFixture(t, file, want)
	})
	t.Run("apply", func(t *testing.T) {
		file := writeFixture(t, original)
		invokeWrite(t, 0, "", "apply", file, ops)
		invokeWrite(t, 0, "", "apply", file, ops, "--validate", "exit 1")
		checkWriteFixture(t, file, want)
	})
}
