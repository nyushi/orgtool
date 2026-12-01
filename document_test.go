package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestBlockHeadingRecognition(t *testing.T) {
	for _, tc := range []struct {
		name, input, outline, section, content string
	}{
		{"unclosed", "* A\n#+BEGIN_SRC\n* x\nno end\n* B\n",
			"1\t1\t16\tA\n1\t3\t11\tx\n1\t5\t4\tB\n", "B", "* B\n"},
		{"closed", "* A\n#+BEGIN_SRC\n* x\n#+END_SRC\n* B\n",
			"1\t1\t30\tA\n1\t5\t4\tB\n", "A", "* A\n#+BEGIN_SRC\n* x\n#+END_SRC\n"},
		{"lowercase unclosed", "* A\n#+begin_src\n* B\n",
			"1\t1\t16\tA\n1\t3\t4\tB\n", "B", "* B\n"},
		{"unclosed outer", "* A\n#+BEGIN_SRC\n#+begin_example\n* x\n#+END_EXAMPLE\n* B\n",
			"1\t1\t50\tA\n1\t6\t4\tB\n", "A", "* A\n#+BEGIN_SRC\n#+begin_example\n* x\n#+END_EXAMPLE\n"},
		{"unclosed at EOF", "* A\r\n* B\r\n#+BEGIN_SRC",
			"1\t1\t5\tA\n1\t2\t16\tB\n", "B", "* B\r\n#+BEGIN_SRC"},
		{"closed outer", "* A\n#+begin_src\n#+BEGIN_EXAMPLE\n* x\n#+END_OTHER\n#+END_\n#+END_SRC\n* B\n",
			"1\t1\t65\tA\n1\t8\t4\tB\n", "A", "* A\n#+begin_src\n#+BEGIN_EXAMPLE\n* x\n#+END_OTHER\n#+END_\n#+END_SRC\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, check := range []struct {
				args []string
				want string
			}{
				{[]string{"outline", "-"}, tc.outline},
				{[]string{"get", "-", tc.section}, tc.content},
			} {
				var stdout, stderr bytes.Buffer
				code := runWithInput(check.args, strings.NewReader(tc.input), &stdout, &stderr)
				if code != 0 || stdout.String() != check.want || stderr.Len() != 0 {
					t.Errorf("%v: code %d, stdout %q, stderr %q; want code 0 and stdout %q", check.args, code, &stdout, &stderr, check.want)
				}
			}
		})
	}
}
