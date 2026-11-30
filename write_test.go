package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func writeFixture(t *testing.T, content string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "paper.org")
	if err := os.WriteFile(file, []byte(content), 0640); err != nil {
		t.Fatal(err)
	}
	return file
}

func checkWriteFixture(t *testing.T, file, want string) {
	t.Helper()
	got, err := os.ReadFile(file)
	if err != nil || string(got) != want {
		t.Fatalf("file = %q, want %q (%v)", got, want, err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0640 {
		t.Fatalf("mode = %o, want 640", info.Mode().Perm())
	}
}

func invokeWrite(t *testing.T, code int, input string, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if got := runWithInput(args, strings.NewReader(input), &stdout, &stderr); got != code {
		t.Fatalf("%v: code %d, want %d; stdout %q; stderr %q", args, got, code, &stdout, &stderr)
	}
	return stdout.String()
}

func TestWriteRanges(t *testing.T) {
	const prefix = "#+title: Paper  \r\n\r\n"
	const section = "* Shapes\r\n:PROPERTIES:\r\n:ID: shapes-01\r\n:END:\r\nmark oval  \r\n** Fold\ncrease\r\n"
	const suffix = "* Scraps\nuntouched  "
	tests := []struct {
		name, input, original, want string
		args                        []string
	}{
		{"set-line", "", prefix + section + suffix,
			prefix + strings.Replace(section, "mark oval  ", "mark $square", 1) + suffix,
			[]string{"--id", "shapes-01", "--match", "^mark", "--replace", "mark $square"}},
		{"append", "mark triangle", prefix + section + suffix, prefix + section + "mark triangle\r\n" + suffix,
			[]string{"Shapes"}},
		{"delete", "", prefix + section + suffix, prefix + suffix, []string{"Shapes"}},
		{"append-preamble", "paper", suffix, "paper\n" + suffix, []string{""}},
		{"delete-preamble", "", prefix + suffix, suffix, []string{""}},
		{"append-unterminated", "label\n", suffix, suffix + "\nlabel", []string{"Scraps"}},
		{"append-empty", "paper\n", "", "paper", []string{""}},
		{"delete-all", "", "* Shapes\nmark oval\n", "", []string{"Shapes"}},
		{"delete-eof-newline-conflict", "", prefix + suffix, prefix + suffix, []string{"Scraps"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := writeFixture(t, tt.original)
			command, _, _ := strings.Cut(tt.name, "-")
			if tt.name == "set-line" {
				command = tt.name
			}
			code := 0
			if tt.name == "delete-eof-newline-conflict" {
				code = 2
			}
			invokeWrite(t, code, tt.input, append([]string{command, file}, tt.args...)...)
			checkWriteFixture(t, file, tt.want)
		})
	}
}

func TestWriteRefusals(t *testing.T) {
	const original = "* Shapes\nmark oval\nmark circle\n* Scraps\n* Scraps\n"
	file := writeFixture(t, original)
	for _, command := range []string{"set-line", "append", "delete"} {
		options := []string{}
		if command == "set-line" {
			options = []string{"--match", "^mark", "--replace", "mark square"}
		}
		invokeWrite(t, 3, "paper\n", append([]string{command, file, "Scraps"}, options...)...)
		checkWriteFixture(t, file, original)
		invokeWrite(t, 4, "paper\n", append([]string{command, file, "Shapes", "--expect-hash", strings.Repeat("0", 64)}, options...)...)
		checkWriteFixture(t, file, original)
	}
	invokeWrite(t, 1, "", "set-line", file, "Shapes", "--match", "^missing", "--replace", "mark square")
	invokeWrite(t, 2, "", "set-line", file, "Shapes", "--match", "^mark", "--replace", "mark square")
	invokeWrite(t, 2, "", "set-line", file, "Shapes", "--match", "^mark oval", "--replace", "one\ntwo")
	checkWriteFixture(t, file, original)
}

func TestWriteUniqueKeyAndHash(t *testing.T) {
	const original = "* Shapes\nmark oval\n* Scraps\nlabel triangle\n"
	const want = "* Shapes\nmark oval\nlabel triangle\n* Scraps\nlabel triangle\n"
	file := writeFixture(t, original)
	args := []string{"append", file, "Shapes", "--unique-key", "^label triangle$"}
	invokeWrite(t, 0, "label triangle\n", args...)
	checkWriteFixture(t, file, want)
	before, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	invokeWrite(t, 0, "label triangle\n", args...)
	checkWriteFixture(t, file, want)
	after, err := os.Stat(file)
	if err != nil || !os.SameFile(before, after) {
		t.Fatalf("idempotent append replaced the file: %v", err)
	}
	invokeWrite(t, 0, "", "set-line", file, "Shapes", "--match", "^mark", "--replace=", "--expect-hash", fmt.Sprintf("%x", sha256.Sum256([]byte(want))))
	checkWriteFixture(t, file, strings.Replace(want, "mark oval", "", 1))
}

func TestWriteDryRun(t *testing.T) {
	const original = "* Shapes\nmark oval"
	file := writeFixture(t, original)
	got := invokeWrite(t, 0, "", "set-line", file, "Shapes", "--match", "^mark", "--replace", "mark square", "--dry-run")
	want := fmt.Sprintf("--- %s\n+++ %s\n@@ -2,1 +2,1 @@\n-mark oval\n\\ No newline at end of file\n+mark square\n\\ No newline at end of file\n", file, file)
	if got != want {
		t.Fatalf("diff = %q, want %q", got, want)
	}
	checkWriteFixture(t, file, original)
	entries, err := os.ReadDir(filepath.Dir(file))
	if err != nil || len(entries) != 1 {
		t.Fatalf("dry run created files: %v (%v)", entries, err)
	}
}

func TestWriteLock(t *testing.T) {
	const original = "* Shapes\n"
	file := writeFixture(t, original)
	lock, err := os.OpenFile(file+".orgtool.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}

	t.Run("timeout", func(t *testing.T) {
		cmd := writeProcess(file, "blocked\n")
		output, err := cmd.CombinedOutput()
		if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 6 {
			t.Fatalf("lock timeout: %v (%s)", err, output)
		}
		checkWriteFixture(t, file, original)
	})

	t.Run("concurrent", func(t *testing.T) {
		var commands []*exec.Cmd
		for _, line := range []string{"fold square\n", "mark circle\n"} {
			cmd := writeProcess(file, line)
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if cmd.ProcessState == nil {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
				}
			})
			commands = append(commands, cmd)
		}
		time.Sleep(100 * time.Millisecond)
		checkWriteFixture(t, file, original)
		if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_UN); err != nil {
			t.Fatal(err)
		}
		for _, cmd := range commands {
			if err := cmd.Wait(); err != nil {
				t.Fatal(err)
			}
		}
		got, err := os.ReadFile(file)
		if err != nil || (string(got) != original+"fold square\nmark circle\n" &&
			string(got) != original+"mark circle\nfold square\n") {
			t.Fatalf("concurrent file = %q (%v)", got, err)
		}
	})
}

func writeProcess(file, input string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^TestWriteProcess$", "--", "append", file, "Shapes")
	cmd.Stdin = strings.NewReader(input)
	return cmd
}

func TestWriteProcess(t *testing.T) {
	for i, arg := range os.Args {
		if arg == "--" {
			os.Exit(runWithInput(os.Args[i+1:], os.Stdin, io.Discard, os.Stderr))
		}
	}
	t.Skip("subprocess entry point")
}
