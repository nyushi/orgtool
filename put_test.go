package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPutVerbatim(t *testing.T) {
	for _, input := range []string{"* Shapes", "* Shapes\r\n\x00\xff\r\n", ""} {
		file := writeFixture(t, "* Scraps\n")
		var stdout, stderr bytes.Buffer
		if code := runWithInput([]string{"put", file}, strings.NewReader(input), &stdout, &stderr); code != 0 || stdout.Len() != 0 || stderr.Len() != 0 {
			t.Fatalf("put exited %d with stdout %q and stderr %q", code, &stdout, &stderr)
		}
		checkWriteFixture(t, file, input)
	}
}

func TestPutHistoryAndNoOp(t *testing.T) {
	const original = "* Scraps\n"
	const input = "* Shapes\r\n\x00"
	file := writeFixture(t, original)
	history := t.TempDir()
	args := []string{"put", file, "--history-dir", history, "--keep", "3"}
	expected := filepath.Join(filepath.Dir(file), "candidate")
	if err := os.WriteFile(expected, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORGTOOL_EXPECTED_CANDIDATE", expected)
	invokeWrite(t, 0, input, append(args, "--validate", `cmp - "$ORGTOOL_EXPECTED_CANDIDATE"`)...)
	invokeWrite(t, 0, input, append(args, "--validate", "exit 1")...)
	entries, err := os.ReadDir(history)
	if err != nil || len(entries) != 1 {
		t.Fatalf("expected one snapshot, got %v (%v)", entries, err)
	}
	snapshot, err := os.ReadFile(filepath.Join(history, entries[0].Name()))
	if err != nil || string(snapshot) != original {
		t.Fatalf("snapshot = %q, want %q (%v)", snapshot, original, err)
	}
}

func TestPutCreate(t *testing.T) {
	for _, input := range []string{"* Shapes\r\n", ""} {
		dir := t.TempDir()
		file := filepath.Join(dir, "new.org")
		args := []string{"put", file, "--lock-dir", filepath.Join(dir, "locks")}
		invokeWrite(t, 2, input, args...)
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatalf("expected missing file, got %v", err)
		}
		history := filepath.Join(dir, "history")
		invokeWrite(t, 0, input, append(args, "--create", "--history-dir", history, "--keep", "1")...)
		got, err := os.ReadFile(file)
		if err != nil || string(got) != input {
			t.Fatalf("created file = %q, want %q (%v)", got, input, err)
		}
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("created mode = %o, want 600", info.Mode().Perm())
		}
		if _, err := os.Stat(history); !os.IsNotExist(err) {
			t.Fatalf("expected no history directory on creation, got %v", err)
		}
	}
	invokeWrite(t, 2, "content", "put", "-", "--create")
}

func TestPutRefusalsAndDryRun(t *testing.T) {
	const original = "* Scraps\n"
	const input = "* Shapes\n"
	file := writeFixture(t, original)
	invokeWrite(t, 5, input, "put", file, "--validate", "exit 1")
	checkWriteFixture(t, file, original)
	invokeWrite(t, 4, input, "put", file, "--expect-hash", strings.Repeat("0", 64))
	checkWriteFixture(t, file, original)
	got := invokeWrite(t, 0, input, "put", file, "--dry-run", "--validate", "exit 1")
	want := fmt.Sprintf("--- %[1]s\n+++ %[1]s\n@@ -1,1 +1,1 @@\n-* Scraps\n+* Shapes\n", file)
	if got != want {
		t.Fatalf("diff = %q, want %q", got, want)
	}
	checkWriteFixture(t, file, original)
}

func TestPutConcurrent(t *testing.T) {
	file := writeFixture(t, "* Scraps\n")
	binary := filepath.Join(t.TempDir(), "orgtool")
	if output, err := exec.Command("go", "build", "-o", binary, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	type writer struct {
		cmd    *exec.Cmd
		output bytes.Buffer
	}
	writers := make([]writer, 30)
	inputs := make(map[string]bool, len(writers))
	for i := range writers {
		w := &writers[i]
		input := strings.Repeat(fmt.Sprintf("* Shape %02d\r\n\x00\xff", i), 1024)
		inputs[input] = true
		w.cmd = exec.Command(binary, "put", file, "--lock-timeout", "10s")
		w.cmd.Stdin = strings.NewReader(input)
		w.cmd.Stdout, w.cmd.Stderr = &w.output, &w.output
		if err := w.cmd.Start(); err != nil {
			t.Error(err)
		}
	}
	for i := range writers {
		w := &writers[i]
		if w.cmd.Process != nil {
			if err := w.cmd.Wait(); err != nil || w.output.Len() != 0 {
				t.Errorf("put %d: %v, output %q", i, err, &w.output)
			}
		}
	}
	got, err := os.ReadFile(file)
	if err != nil || !inputs[string(got)] {
		t.Fatalf("final file (%d bytes) did not match any input: %v", len(got), err)
	}
}
