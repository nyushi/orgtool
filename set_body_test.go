package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSetBodyRanges(t *testing.T) {
	for _, tc := range []struct {
		name, original, path, input, want string
		code                              int
	}{
		{"only body", "#+title: Paper  \r\n* Prior\nmark oval  \n* TODO Shapes :fold:\r\nold\r\n* Scraps\nuntouched  ", "Shapes", "new", "#+title: Paper  \r\n* Prior\nmark oval  \n* TODO Shapes :fold:\r\nnew\r\n* Scraps\nuntouched  ", 0},
		{"children", "* Shapes\nold\n** Triangle\ncrease\n*** Detail\nfold\n* Scraps\npaper\n", "Shapes", "** Square\nnew\n", "* Shapes\n** Square\nnew\n* Scraps\npaper\n", 0},
		{"empty stdin", "* Shapes\nold\n** Triangle\ncrease\n* Scraps\npaper\n", "Shapes", "", "* Shapes\n* Scraps\npaper\n", 0},
		{"terminated EOF", "* Shapes\nold\n", "Shapes", "new", "* Shapes\nnew\n", 0},
		{"empty terminated EOF", "* Shapes\r\nold\r\n", "Shapes", "", "* Shapes\r\n", 0},
		{"unterminated EOF", "* Shapes\nold", "Shapes", "new", "* Shapes\nnew", 0},
		{"strip multiple terminators at EOF", "* Shapes\r\nold", "Shapes", "new\r\n\n", "* Shapes\r\nnew", 0},
		{"keep supplied line endings", "* Shapes\r\nold\r\n", "Shapes", "one\ntwo\r\n", "* Shapes\r\none\ntwo\r\n", 0},
		{"unterminated heading", "* Shapes", "Shapes", "new", "* Shapes\nnew", 0},
		{"empty unterminated EOF conflict", "* Shapes\r\nold", "Shapes", "", "* Shapes\r\nold", 2},
		{"preamble", "#+title: Old\n* Shapes\nold\n", "", "#+title: New", "#+title: New\n* Shapes\nold\n", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := writeFixture(t, tc.original)
			invokeWrite(t, tc.code, tc.input, "set-body", file, tc.path)
			checkWriteFixture(t, file, tc.want)
		})
	}
}

func TestSetBodyAddressErrors(t *testing.T) {
	const original = "* TODO Shapes :fold:\nold\n* NEXT Shapes :cut:\n"
	file := writeFixture(t, original)
	invokeWrite(t, 3, "new", "set-body", file, "Shapes")
	invokeWrite(t, 1, "new", "set-body", file, "Missing")
	invokeWrite(t, 2, "new", "set-body", "-", "Shapes")
	checkWriteFixture(t, file, original)
}

func TestSetBodyNoOp(t *testing.T) {
	const original = "* Shapes\nold\n"
	file := writeFixture(t, original)
	history := filepath.Join(t.TempDir(), "history")
	output := invokeWrite(t, 0, "old", "set-body", file, "Shapes", "--validate", "exit 1", "--history-dir", history, "--keep", "2")
	if output != "" {
		t.Fatalf("unexpected output %q", output)
	}
	if _, err := os.Stat(history); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("history directory should not exist, stat error: %v", err)
	}
	checkWriteFixture(t, file, original)
}

func TestApplySetBody(t *testing.T) {
	const original = "* Shapes\n:PROPERTIES:\n:ID: shapes-01\n:END:\nold\n* Scraps\npaper"
	for _, tc := range []struct {
		name, address, ops, input, want string
	}{
		{"id", "shapes-01", `[{"op":"set-body","id":"shapes-01","text":"new"}]`, "new", "* Shapes\nnew\n* Scraps\npaper"},
		{"empty text", "shapes-01", `[{"op":"set-body","path":"Shapes","text":""}]`, "", "* Shapes\n* Scraps\npaper"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := writeFixture(t, original)
			invokeWrite(t, 0, tc.input, "set-body", file, "--id", tc.address)
			checkWriteFixture(t, file, tc.want)
			if err := os.WriteFile(file, []byte(original), 0640); err != nil {
				t.Fatal(err)
			}
			ops := filepath.Join(t.TempDir(), "ops.json")
			if err := os.WriteFile(ops, []byte(tc.ops), 0600); err != nil {
				t.Fatal(err)
			}
			invokeWrite(t, 0, "", "apply", file, ops)
			checkWriteFixture(t, file, tc.want)
		})
	}
}
