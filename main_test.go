package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const workshop = "testdata/workshop.org"
const draft = `Models/Fold\/Map\\Draft`

func invoke(t *testing.T, code int, args ...string) (string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if got := run(args, &stdout, &stderr); got != code {
		t.Fatalf("%v: code %d, want %d; stdout %q; stderr %q", args, got, code, &stdout, &stderr)
	}
	return stdout.String(), stderr.String()
}

func TestRoundTrip(t *testing.T) {
	files, err := os.ReadDir("testdata")
	if err != nil || len(files) == 0 {
		t.Fatalf("fixtures: %v", err)
	}
	for _, file := range files {
		t.Run(file.Name(), func(t *testing.T) {
			path := filepath.Join("testdata", file.Name())
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := readDocument(path)
			if err != nil {
				t.Fatal(err)
			}
			output := filepath.Join(t.TempDir(), file.Name())
			if err := os.WriteFile(output, doc.data, 0600); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(output)
			if err != nil || !bytes.Equal(got, original) {
				t.Fatalf("round trip changed bytes: %v", err)
			}
		})
	}
}

func TestOutline(t *testing.T) {
	out, _ := invoke(t, 0, "outline", workshop, "--format", "tsv")
	rows := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(rows) != 4 || !strings.HasPrefix(rows[1], "2\t9\t") || !strings.HasSuffix(rows[1], `Models/Fold\\/Map\\\\Draft`) {
		t.Fatalf("outline: %q", out)
	}
	out, _ = invoke(t, 0, "--format=json", "outline", "testdata/sketch.org")
	var headings []struct {
		Line       int
		Characters int
	}
	if err := json.Unmarshal([]byte(out), &headings); err != nil || len(headings) != 2 ||
		headings[0].Line != 3 || headings[1].Characters != len("** Shapes\r\nmark oval") {
		t.Fatalf("outline JSON: %q (%v)", out, err)
	}
}

func TestGet(t *testing.T) {
	out, _ := invoke(t, 0, "get", workshop, draft)
	if strings.Count(out, "** Fold/Map") != 2 || !strings.Contains(out, "* sample heading") {
		t.Fatalf("get duplicates: %q", out)
	}
	out, _ = invoke(t, 0, "get", workshop, draft, "--nth", "2", "--body-only")
	if out != ":PROPERTIES:\n:STATE: waiting\n:END:\nmark green\n" {
		t.Fatalf("get body: %q", out)
	}
	out, _ = invoke(t, 0, "get", workshop, "--id=models-01", "--json")
	data, err := os.ReadFile(workshop)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Hash     string
		Sections []struct{ Content string }
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil || result.Hash != fmt.Sprintf("%x", sha256.Sum256(data)) ||
		len(result.Sections) != 1 || !strings.HasPrefix(result.Sections[0].Content, "* Models\n") {
		t.Fatalf("get JSON: %q (%v)", out, err)
	}
	out, _ = invoke(t, 0, "get", "testdata/preamble.org", "")
	if out != "#+title: Paper scraps\nLoose sheets" {
		t.Fatalf("preamble: %q", out)
	}
	invoke(t, 0, "get", "testdata/empty.org", "")
	invoke(t, 1, "get", workshop, draft, "--nth", "3")
}

func TestKeys(t *testing.T) {
	out, _ := invoke(t, 0, "keys", workshop, "--format=json")
	var rows []struct{ Kind, Path, Key, Value string }
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != 6 ||
		rows[0].Key != "title" || rows[2].Value != "paper" ||
		rows[3].Kind != "property" || rows[5].Path != draft {
		t.Fatalf("keys: %q (%v)", out, err)
	}
}

func TestFind(t *testing.T) {
	out, _ := invoke(t, 0, "find", workshop, "testdata/sketch.org", "--section", draft,
		"--match", "^mark", "--prop", "state=waiting", "--fields", "line,file", "--format", "tsv")
	if out != "mark green\t"+workshop+"\n" {
		t.Fatalf("find property and fields: %q", out)
	}
	out, _ = invoke(t, 0, "find", workshop, "--section", draft, "--match", "^mark", "--limit=1")
	if !strings.Contains(out, "mark blue") || strings.Contains(out, "mark green") {
		t.Fatalf("find limit: %q", out)
	}
	out, _ = invoke(t, 0, "find", workshop, "--section", draft, "--match", "^mark")
	if strings.Count(out, "mark ") != 2 {
		t.Fatalf("find duplicates: %q", out)
	}
	invoke(t, 1, "find", workshop, "--section", draft, "--match", "^missing")
	out, _ = invoke(t, 0, "find", "testdata/sketch.org", "testdata/sketch.org",
		"--section", "雲/Shapes", "--match", "^mark oval$", "--fields", "line")
	if out != "mark oval\nmark oval\n" {
		t.Fatalf("find across files and unterminated lines: %q", out)
	}
}

func TestErrors(t *testing.T) {
	out, _ := invoke(t, 2, "get", workshop, `Models/bad\escape`, "--format=json")
	var problem map[string]string
	if err := json.Unmarshal([]byte(out), &problem); err != nil || len(problem) != 3 ||
		problem["error"] == "" || problem["message"] == "" || problem["hint"] == "" {
		t.Fatalf("error JSON: %q (%v)", out, err)
	}
	invoke(t, 2, "find", workshop, "--section", draft, "--match", "[")
	invoke(t, 2, "find", workshop, "--section", draft, "--match", ".", "--fields", "unknown")
	invoke(t, 2, "get", workshop, draft, "--id", "models-01")
	invoke(t, 2, "outline", "testdata/missing.org")
	invoke(t, 2, "find", workshop, "--section", draft, "--match", ".", "--prop=")
	invoke(t, 1, "get", workshop, "missing")
}
