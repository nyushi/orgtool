package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTitleFallbackReads(t *testing.T) {
	const decorated = "* TODO Task one :tag:\nmark red\n"
	const plain = "* Task one\nmark blue\n"
	const done = "* DONE Task one\nmark green\n"
	tests := []struct {
		name, input, path, want string
		code                    int
		args                    []string
	}{
		{"stripped", decorated, "Task one", decorated, 0, nil},
		{"full", decorated, "TODO Task one :tag:", decorated, 0, nil},
		{"exact wins", plain + "* TODO Task one\nmark red\n", "Task one", plain, 0, nil},
		{"exact state", plain + "* TODO Task one\nmark red\n", "TODO Task one", "* TODO Task one\nmark red\n", 0, nil},
		{"duplicates", decorated + done, "Task one", decorated + done, 0, nil},
		{"nth", decorated + done, "Task one", done, 0, []string{"--nth", "2"}},
		{"hierarchy", "* Projects\n*" + decorated, "Projects/Task one", "*" + decorated, 0, nil},
		{"fallback at both levels", "* TODO Projects :team:\n*" + decorated, "Projects/Task one", "*" + decorated, 0, nil},
		{"exact parent wins even without child", "* Projects\n* TODO Projects\n*" + decorated, "Projects/Task one", "", 1, nil},
		{"exact child wins", "* Projects\n*" + decorated + "*" + plain, "Projects/Task one", "*" + plain, 0, nil},
		{"separate sibling groups", "* Projects\n*" + plain + "* Projects\n*" + decorated, "Projects/Task one", "*" + plain + "*" + decorated, 0, nil},
		{"lowercase", "* todo x\n", "x", "", 1, nil},
		{"mixed case", "* Todo x\n", "x", "", 1, nil},
		{"incomplete tag", "* Task :notatag\n", "Task", "", 1, nil},
		{"literal query", decorated, " Task one ", "", 1, nil},
		{"escaped", "* WAITING\tFold/Map\\Draft\t:a_1:b@#%:\n", `Fold\/Map\\Draft`, "* WAITING\tFold/Map\\Draft\t:a_1:b@#%:\n", 0, nil},
		{"id", "* TODO Task one :tag:\n:PROPERTIES:\n:ID: fixture-id\n:END:\n", "--id", "* TODO Task one :tag:\n:PROPERTIES:\n:ID: fixture-id\n:END:\n", 0, []string{"fixture-id"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := invokeWrite(t, tt.code, tt.input, append([]string{"get", "-", tt.path}, tt.args...)...)
			if got != tt.want {
				t.Fatalf("get = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestTitleFallbackFind(t *testing.T) {
	const input = "* TODO Task one :tag:\nmark red\n* DONE Task one\nmark green\n"
	const want = "TODO Task one :tag:\tmark red\nDONE Task one\tmark green\n"
	args := []string{"find", "-", "--section", "Task one", "--match", "^mark", "--fields", "section,line"}
	if got := invokeWrite(t, 0, input, args...); got != want {
		t.Errorf("find = %q, want %q", got, want)
	}
	if got := invokeWrite(t, 0, input, append(args, "--nth", "2")...); got != "DONE Task one\tmark green\n" {
		t.Errorf("find --nth 2 = %q", got)
	}
}

func TestTitleFallbackWrites(t *testing.T) {
	const heading = "* TODO Task one :tag:\n"
	const original = heading + "mark red\n"
	const ambiguous = original + "* DONE Task one\nmark green\n"
	tests := []struct {
		command, input, want string
		options              []string
	}{
		{"set-line", "", heading + "mark blue\n", []string{"--match", "^mark red$", "--replace", "mark blue"}},
		{"append", "mark blue\n", original + "mark blue\n", nil},
		{"delete", "", "", nil},
		{"apply", "", heading + "mark blue\n", nil},
	}
	for _, tt := range tests {
		for _, fixture := range []struct {
			name, address, original, want string
			code                          int
		}{
			{"stripped", "Task one", original, tt.want, 0},
			{"full", "TODO Task one :tag:", original, tt.want, 0},
			{"ambiguous", "Task one", ambiguous, ambiguous, 3},
		} {
			t.Run(tt.command+"/"+fixture.name, func(t *testing.T) {
				file := writeFixture(t, fixture.original)
				address := fixture.address
				if tt.command == "apply" {
					address = filepath.Join(t.TempDir(), "ops.json")
					data := `[{"op":"set-line","path":"` + fixture.address + `","match":"^mark red$","replace":"mark blue"}]`
					if err := os.WriteFile(address, []byte(data), 0600); err != nil {
						t.Fatal(err)
					}
				}
				invokeWrite(t, fixture.code, tt.input, append([]string{tt.command, file, address}, tt.options...)...)
				checkWriteFixture(t, file, fixture.want)
			})
		}
	}
}
