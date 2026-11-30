package main

import (
	"bytes"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// writeDiff emits a zero-context unified hunk for the changed lines.
func writeDiff(out *output, file string, before, after []byte) error {
	oldLines := diffLines(before)
	newLines := diffLines(after)
	first := 0
	for first < len(oldLines) && first < len(newLines) && bytes.Equal(oldLines[first], newLines[first]) {
		first++
	}
	oldLines, newLines = oldLines[first:], newLines[first:]
	for len(oldLines) > 0 && len(newLines) > 0 && bytes.Equal(oldLines[len(oldLines)-1], newLines[len(newLines)-1]) {
		oldLines = oldLines[:len(oldLines)-1]
		newLines = newLines[:len(newLines)-1]
	}
	if strings.ContainsAny(file, "\t\r\n\\\"") {
		file = strconv.Quote(file)
	}
	var diff bytes.Buffer
	fmt.Fprintf(&diff, "--- %s\n+++ %s\n@@ -%d,%d +%d,%d @@\n", file, file,
		hunkStart(first, len(oldLines)), len(oldLines), hunkStart(first, len(newLines)), len(newLines))
	diffSide(&diff, '-', oldLines)
	diffSide(&diff, '+', newLines)
	switch out.format {
	case "json":
		return out.json(struct {
			Diff string `json:"diff"`
		}{diff.String()})
	case "tsv":
		return out.row(diff.String())
	default:
		_, err := io.Copy(out.writer, &diff)
		return err
	}
}

func diffLines(data []byte) [][]byte {
	var lines [][]byte
	scanLines(data, 0, len(data), func(start, next int, _ []byte) bool {
		lines = append(lines, data[start:next])
		return true
	})
	return lines
}

func hunkStart(first, count int) int {
	if count == 0 {
		return first
	}
	return first + 1
}

func diffSide(diff *bytes.Buffer, prefix byte, lines [][]byte) {
	for _, line := range lines {
		diff.WriteByte(prefix)
		diff.Write(line)
		if !hasFinalNewline(line) {
			diff.WriteString("\n\\ No newline at end of file\n")
		}
	}
}
