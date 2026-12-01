package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type entry struct {
	key, value string
}

type heading struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Depth      int    `json:"depth"`
	Line       int    `json:"line"`
	Characters int    `json:"characters"`

	start, body, end int
	startCharacters  int
	properties       []entry
	children         []*heading
}

type document struct {
	data     []byte
	preamble heading
	headings []*heading
	roots    []*heading
	keywords []entry
}

// scanLines retains byte offsets and supplies the line without its terminator.
func scanLines(data []byte, start, end int, visit func(start, next int, line []byte) bool) {
	for start < end {
		next := end
		line := data[start:end]
		if i := bytes.IndexByte(line, '\n'); i >= 0 {
			next = start + i + 1
			line = bytes.TrimSuffix(line[:i], []byte{'\r'})
		}
		if !visit(start, next, line) {
			return
		}
		start = next
	}
}

var pathEscaper = strings.NewReplacer(`\`, `\\`, "/", `\/`)

func validatePath(path string) error {
	_, err := parsePath(path)
	return err
}

func parsePath(path string) ([]string, error) {
	if path == "" {
		return nil, nil
	}
	var segments []string
	var segment strings.Builder
	for i := 0; i < len(path); i++ {
		switch path[i] {
		case '\\':
			i++
			if i == len(path) || (path[i] != '\\' && path[i] != '/') {
				return nil, fmt.Errorf("invalid escape in path %q", path)
			}
			segment.WriteByte(path[i])
		case '/':
			if segment.Len() == 0 {
				return nil, fmt.Errorf("empty component in path %q", path)
			}
			segments = append(segments, segment.String())
			segment.Reset()
		default:
			segment.WriteByte(path[i])
		}
	}
	if segment.Len() == 0 {
		return nil, fmt.Errorf("empty component in path %q", path)
	}
	return append(segments, segment.String()), nil
}

func readDocument(file string) (*document, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return parseDocument(data), nil
}

func readInputDocument(file string, stdin io.Reader) (*document, error) {
	if file != "-" {
		return readDocument(file)
	}
	data, err := io.ReadAll(stdin)
	if err != nil {
		return nil, fmt.Errorf("read stdin: %w", err)
	}
	return parseDocument(data), nil
}

func blockMarker(trimmed string) string {
	marker, _, _ := strings.Cut(trimmed, " ")
	marker, _, _ = strings.Cut(marker, "\t")
	return strings.ToUpper(marker)
}

func parseDocument(data []byte) *document {
	// The last end marker for each name tells us whether a matching marker
	// exists after any given begin marker.
	lastBlockEnd := make(map[string]int)
	scanLines(data, 0, len(data), func(start, _ int, raw []byte) bool {
		if name, ok := strings.CutPrefix(blockMarker(strings.TrimSpace(string(raw))), "#+END_"); ok && name != "" {
			lastBlockEnd[name] = start
		}
		return true
	})

	doc := &document{data: data, preamble: heading{end: len(data)}, headings: []*heading{}}
	var stack []*heading
	var drawer []entry
	var inDrawer bool
	var block string
	var lineNumber, characters int

	closeHeadings := func(depth, end int) {
		for len(stack) > 0 && stack[len(stack)-1].Depth >= depth {
			h := stack[len(stack)-1]
			h.end = end
			h.Characters = characters - h.startCharacters
			stack = stack[:len(stack)-1]
		}
	}

	scanLines(data, 0, len(data), func(start, next int, raw []byte) bool {
		lineNumber++
		defer func() { characters += utf8.RuneCount(data[start:next]) }()
		trimmed := strings.TrimSpace(string(raw))
		marker := blockMarker(trimmed)
		if block != "" {
			if marker == "#+END_"+block {
				block = ""
			}
			return true
		}
		if name, ok := strings.CutPrefix(marker, "#+BEGIN_"); ok && lastBlockEnd[name] > start {
			block = name
			return true
		}
		depth := 0
		for depth < len(raw) && raw[depth] == '*' {
			depth++
		}
		if depth > 0 && depth < len(raw) && (raw[depth] == ' ' || raw[depth] == '\t') {
			name := strings.TrimSpace(string(raw[depth:]))
			closeHeadings(depth, start)
			path := pathEscaper.Replace(name)
			if len(stack) > 0 {
				path = stack[len(stack)-1].Path + "/" + path
			}
			h := &heading{Name: name, Path: path, Depth: depth, Line: lineNumber,
				start: start, body: next, startCharacters: characters}
			if len(doc.headings) == 0 {
				doc.preamble.end = start
			}
			if len(stack) == 0 {
				doc.roots = append(doc.roots, h)
			} else {
				parent := stack[len(stack)-1]
				parent.children = append(parent.children, h)
			}
			doc.headings = append(doc.headings, h)
			stack = append(stack, h)
			inDrawer, drawer = false, nil
		} else if len(stack) == 0 {
			if rest, ok := strings.CutPrefix(trimmed, "#+"); ok {
				if key, value, ok := splitEntry(rest); ok {
					doc.keywords = append(doc.keywords, entry{key, value})
				}
			}
		} else {
			switch {
			case strings.EqualFold(trimmed, ":PROPERTIES:"):
				inDrawer, drawer = true, nil
			case inDrawer && strings.EqualFold(trimmed, ":END:"):
				h := stack[len(stack)-1]
				h.properties = append(h.properties, drawer...)
				inDrawer, drawer = false, nil
			case inDrawer:
				if rest, ok := strings.CutPrefix(trimmed, ":"); ok {
					if key, value, ok := splitEntry(rest); ok {
						drawer = append(drawer, entry{key, value})
					}
				}
			}
		}
		return true
	})
	closeHeadings(0, len(data))
	return doc
}

func splitEntry(line string) (key, value string, ok bool) {
	key, value, ok = strings.Cut(line, ":")
	return key, strings.TrimSpace(value), ok && key != "" && !strings.ContainsAny(key, " \t")
}

func (h *heading) hasProperty(key, value string) bool {
	for _, property := range h.properties {
		if strings.EqualFold(property.key, key) && property.value == value {
			return true
		}
	}
	return false
}

func (doc *document) selectHeadings(path, id string, nth int) []*heading {
	if path == "" && id == "" {
		if nth <= 1 {
			return []*heading{&doc.preamble}
		}
		return nil
	}
	var matches []*heading
	if id != "" {
		for _, h := range doc.headings {
			if h.hasProperty("ID", id) {
				matches = append(matches, h)
			}
		}
	} else {
		segments, err := parsePath(path)
		if err != nil {
			return nil
		}
		matches = matchSiblings(nil, doc.roots, segments[0])
		for _, segment := range segments[1:] {
			var next []*heading
			for _, parent := range matches {
				next = matchSiblings(next, parent.children, segment)
			}
			matches = next
		}
	}
	if nth == 0 {
		return matches
	}
	if nth > len(matches) {
		return nil
	}
	return matches[nth-1 : nth]
}

func matchSiblings(matches, siblings []*heading, segment string) []*heading {
	before := len(matches)
	for _, h := range siblings {
		if h.Name == segment {
			matches = append(matches, h)
		}
	}
	if len(matches) == before {
		for _, h := range siblings {
			if strippedTitle(h.Name) == segment {
				matches = append(matches, h)
			}
		}
	}
	return matches
}

var (
	leadingState = regexp.MustCompile(`^\p{Lu}+`)
	trailingTags = regexp.MustCompile(`^:(?:[\p{L}\p{N}_@#%]+:)+$`)
)

func strippedTitle(title string) string {
	if state := leadingState.FindString(title); state != "" {
		next, _ := utf8.DecodeRuneInString(title[len(state):])
		if unicode.IsSpace(next) {
			title = title[len(state):]
		}
	}
	if i := strings.LastIndexFunc(title, unicode.IsSpace); i >= 0 {
		_, width := utf8.DecodeRuneInString(title[i:])
		if trailingTags.MatchString(title[i+width:]) {
			title = title[:i]
		}
	}
	return strings.TrimSpace(title)
}
