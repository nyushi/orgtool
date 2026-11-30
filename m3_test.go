package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestApplyTransaction(t *testing.T) {
	const original = "* Shapes\r\nmark oval\r\n* Scraps\r\npaper\r\n"
	const final = "* Shapes\r\nmark square\r\nlabel triangle\r\n"
	file := writeFixture(t, original)
	ops := filepath.Join(t.TempDir(), "ops.json")
	history := filepath.Join(t.TempDir(), "history")
	const first = `[{"op":"set-line","path":"Shapes","match":"^mark oval$","replace":"mark square"},
{"op":"append","path":"Shapes","unique-key":"^mark square$","text":"duplicate"},
{"op":"append","path":"Shapes","text":"label triangle"},`
	args := []string{"apply", file, ops, "--history-dir", history, "--keep", "5"}
	for _, tc := range []struct {
		name, last, want string
		code             int
	}{
		{"rollback", `{"op":"delete","path":"Missing"}]`, original, 1},
		{"commit", `{"op":"delete","path":"Scraps"}]`, final, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(ops, []byte(first+tc.last), 0600); err != nil {
				t.Fatal(err)
			}
			invokeWrite(t, tc.code, "", args...)
			checkWriteFixture(t, file, tc.want)
			if tc.code == 0 {
				checkHistory(t, history, original)
			} else if _, err := os.Stat(history); !os.IsNotExist(err) {
				t.Fatalf("history exists after rollback: %v", err)
			}
		})
	}
}

func TestValidateWrite(t *testing.T) {
	const original = "* Shapes\nmark oval\n"
	file := writeFixture(t, original)
	history := filepath.Join(t.TempDir(), "history")
	args := []string{"set-line", file, "Shapes", "--match", "^mark", "--replace", "mark square", "--history-dir", history, "--keep", "2", "--validate"}
	invokeWrite(t, 5, "", append(args, "exit 7")...)
	checkWriteFixture(t, file, original)
	if _, err := os.Stat(history); !os.IsNotExist(err) {
		t.Fatalf("history exists after rejection: %v", err)
	}
	invokeWrite(t, 0, "", append(args, `test "$(cat)" = "$(printf '* Shapes\nmark square')"`)...)
	checkWriteFixture(t, file, "* Shapes\nmark square\n")
	checkHistory(t, history, original)
}

func TestHistoryRetention(t *testing.T) {
	version := func(n int) string { return fmt.Sprintf("* Shapes\nmark %d\n", n) }
	file := writeFixture(t, version(0))
	history := t.TempDir()
	for n := 1; n <= 4; n++ {
		invokeWrite(t, 0, "", "set-line", file, "Shapes", "--match", "^mark", "--replace", fmt.Sprintf("mark %d", n), "--history-dir", history, "--keep", "2")
	}
	checkWriteFixture(t, file, version(4))
	checkHistory(t, history, version(2), version(3))
	invokeWrite(t, 0, "", "append", file, "Shapes", "--history-dir", history, "--keep", "0")
	checkHistory(t, history, version(2), version(3))
	invokeWrite(t, 0, "", "delete", file, "Shapes", "--history-dir", history, "--keep", "0")
	checkHistory(t, history)
}

func checkHistory(t *testing.T, dir string, want ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != len(want) {
		t.Fatalf("history entries = %v, want %d (%v)", entries, len(want), err)
	}
	for i, entry := range entries {
		got, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil || string(got) != want[i] {
			t.Fatalf("history %d = %q, want %q (%v)", i, got, want[i], err)
		}
	}
}

func TestApplySafetyOptions(t *testing.T) {
	const original = "* Shapes\n:PROPERTIES:\n:ID: shape-01\n:END:\nmark oval\n"
	file := writeFixture(t, original)
	ops := filepath.Join(t.TempDir(), "ops.json")
	history := filepath.Join(t.TempDir(), "history")
	writeOps := func(data string) {
		t.Helper()
		if err := os.WriteFile(ops, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"apply", file, ops, "--history-dir", history, "--keep", "2"}
	writeOps(`[{"op":"set-line","id":"shape-01","match":"^mark","replace":"mark square"}]`)
	invokeWrite(t, 4, "", append(args, "--expect-hash", "stale")...)
	if got := invokeWrite(t, 0, "", append(args, "--dry-run", "--validate", "exit 7")...); !strings.Contains(got, "+mark square\n") {
		t.Fatalf("preview = %q", got)
	}
	if got := invokeWrite(t, 5, "", append(args, "--format", "json", "--validate", "exit 7")...); !strings.Contains(got, `"error":"validation_rejected"`) {
		t.Fatalf("validation error = %q", got)
	}
	writeOps(`[{"op":"delete","path":"Shapes","id":"shape-01"}]`)
	invokeWrite(t, 2, "", args...)
	writeOps(`[{"op":"set-line","path":"Shapes","match":"^mark","replace":"mark square"},
{"op":"set-line","path":"Shapes","match":"^mark","replace":"mark oval"}]`)
	invokeWrite(t, 0, "", append(args, "--validate", "exit 7")...)
	checkWriteFixture(t, file, original)
	if _, err := os.Stat(history); !os.IsNotExist(err) {
		t.Fatalf("history exists without a replacement: %v", err)
	}
}
