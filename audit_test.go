package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestAuditHelp(t *testing.T) {
	for _, command := range []string{"", "outline", "get", "keys", "find", "set-line", "append", "delete", "apply", "version", "help"} {
		t.Run(command, func(t *testing.T) {
			for _, alias := range []string{"--help", "-h", "help"} {
				args := []string{alias}
				if command != "" {
					args = []string{command, alias}
				}
				var stdout, stderr bytes.Buffer
				code := runWithInput(args, strings.NewReader(""), &stdout, &stderr)
				if code != 0 || stderr.Len() != 0 || !strings.Contains(stdout.String(), "Usage: orgtool "+command) {
					t.Errorf("%v: code %d, stdout %q, stderr %q", args, code, &stdout, &stderr)
				}
				if command != "" && command != "version" && command != "help" && !strings.Contains(stdout.String(), "--format") {
					t.Errorf("%v: missing format option", args)
				}
				if command == "" {
					for _, name := range []string{"outline", "get", "keys", "find", "set-line", "append", "delete", "apply", "version", "help"} {
						if !strings.Contains(stdout.String(), name) {
							t.Errorf("%v: missing %s", args, name)
						}
					}
				}
			}
		})
	}
	var stdout, stderr, help bytes.Buffer
	run([]string{"--help"}, &help, &stderr)
	stderr.Reset()
	if code := run(nil, &stdout, &stderr); code != 2 || stdout.Len() != 0 || stderr.Len() == 0 || stderr.String() != help.String() {
		t.Errorf("bare run: code %d, stdout %q, stderr %q", code, &stdout, &stderr)
	}
}

func TestAuditVersion(t *testing.T) {
	for _, arg := range []string{"--version", "version"} {
		var stdout, stderr bytes.Buffer
		if code := run([]string{arg}, &stdout, &stderr); code != 0 || stdout.String() != "orgtool 0.1.0\n" || stderr.Len() != 0 {
			t.Errorf("%s: code %d, stdout %q, stderr %q", arg, code, &stdout, &stderr)
		}
	}
}

func TestAuditRead(t *testing.T) {
	const input = "#+title: Ink\nmark preamble\n* mark Parent\nmark parent\n** Child\nmark child\n#+BEGIN_EXAMPLE\n* mark Opaque\n#+END_EXAMPLE\n* Sibling\nmark sibling\n"
	for _, tc := range []struct {
		name string
		args []string
		want string
		code int
	}{
		{"outline", []string{"outline", "-"}, "1\t3\t90\tmark Parent\n2\t5\t64\tmark Parent/Child\n1\t10\t23\tSibling\n", 0},
		{"get", []string{"get", "-", "Sibling"}, "* Sibling\nmark sibling\n", 0},
		{"keys", []string{"keys", "-"}, "keyword\t\ttitle\tInk\n", 0},
		{"find", []string{"find", "-", "--match", "mark"}, "-\t\tmark preamble\n-\tmark Parent\t* mark Parent\n-\tmark Parent\tmark parent\n-\tmark Parent/Child\tmark child\n-\tmark Parent/Child\t* mark Opaque\n-\tSibling\tmark sibling\n", 0},
		{"find no match", []string{"find", "-", "--match", "missing"}, "", 1},
		{"find section", []string{"find", "-", "--section", "mark Parent", "--match", "^mark"}, "-\tmark Parent\tmark parent\n-\tmark Parent\tmark child\n", 0},
		{"find preamble", []string{"find", "-", "--section", "", "--match", "mark"}, "-\t\tmark preamble\n", 0},
		{"find multiple", []string{"find", "testdata/workshop.org", "-", "testdata/workshop.org", "--match", "^mark (blue|preamble)$"}, "testdata/workshop.org\tModels/Fold\\/Map\\\\Draft\tmark blue\n-\t\tmark preamble\ntestdata/workshop.org\tModels/Fold\\/Map\\\\Draft\tmark blue\n", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runWithInput(tc.args, strings.NewReader(input), &stdout, &stderr)
			if code != tc.code || stdout.String() != tc.want || (code == 0 && stderr.Len() != 0) {
				t.Errorf("code %d, stdout %q, stderr %q", code, &stdout, &stderr)
			}
		})
	}
}

func TestAuditWriteRejectsStdin(t *testing.T) {
	for _, args := range [][]string{
		{"set-line", "-", "Shapes", "--match", "mark", "--replace", "label"},
		{"append", "-", "Shapes"},
		{"delete", "-", "Shapes"},
		{"apply", "-", "missing.json"},
	} {
		t.Run(args[0], func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runWithInput(args, strings.NewReader(""), &stdout, &stderr)
			if code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "stdin") {
				t.Errorf("code %d, stdout %q, stderr %q", code, &stdout, &stderr)
			}
		})
	}
}
