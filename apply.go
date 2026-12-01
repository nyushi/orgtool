package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
)

type operation struct {
	Op        string          `json:"op"`
	Path      *string         `json:"path"`
	ID        *string         `json:"id"`
	After     json.RawMessage `json:"after"`
	Match     *string         `json:"match"`
	Replace   *string         `json:"replace"`
	Text      *string         `json:"text"`
	UniqueKey *string         `json:"unique-key"`
}

func readOperations(file string) ([]edit, error) {
	input, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer input.Close()

	decoder := json.NewDecoder(input)
	decoder.DisallowUnknownFields()
	var operations []operation
	if err := decoder.Decode(&operations); err != nil {
		return nil, err
	}
	if operations == nil {
		return nil, fmt.Errorf("operations must be a JSON array")
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, fmt.Errorf("expected only one JSON value in operations file")
	}

	edits := make([]edit, 0, len(operations))
	for index, op := range operations {
		if op.After != nil && op.Op != "insert" {
			return nil, fmt.Errorf("json: unknown field %q", "after")
		}
		edit, err := op.toEdit()
		if err != nil {
			return nil, fmt.Errorf("operation %d: %w", index+1, err)
		}
		edits = append(edits, edit)
	}
	return edits, nil
}

func (op operation) toEdit() (edit, error) {
	result := edit{command: op.Op}
	switch {
	case (op.Path == nil) == (op.ID == nil):
		return edit{}, fmt.Errorf("specify exactly one of path or id")
	case op.ID != nil:
		if *op.ID == "" {
			return edit{}, fmt.Errorf("id must be nonempty")
		}
		result.id = *op.ID
	default:
		if err := validatePath(*op.Path); err != nil {
			return edit{}, err
		}
		result.path = *op.Path
	}

	var pattern *string
	switch op.Op {
	case "set-line":
		if op.Match == nil || op.Replace == nil || op.Text != nil || op.UniqueKey != nil {
			return edit{}, fmt.Errorf("set-line requires match and replace and accepts neither text nor unique-key")
		}
		result.replacement = *op.Replace
		pattern = op.Match
	case "append":
		if op.Text == nil || op.Match != nil || op.Replace != nil {
			return edit{}, fmt.Errorf("append requires text and accepts neither match nor replace")
		}
		result.input = []byte(*op.Text)
		pattern = op.UniqueKey
	case "insert":
		if op.After == nil || op.Text == nil || op.Match != nil || op.Replace != nil {
			return edit{}, fmt.Errorf("insert requires after and text and accepts neither match nor replace")
		}
		var after *string
		if err := json.Unmarshal(op.After, &after); err != nil {
			return edit{}, err
		}
		if after == nil {
			return edit{}, fmt.Errorf("insert requires a string for after")
		}
		if err := result.compileAfter(*after); err != nil {
			return edit{}, err
		}
		result.input = []byte(*op.Text)
		pattern = op.UniqueKey
	case "set-body":
		if op.Text == nil || op.Match != nil || op.Replace != nil || op.UniqueKey != nil {
			return edit{}, fmt.Errorf("set-body requires text and accepts only op, text, and the address")
		}
		result.input = []byte(*op.Text)
	case "delete":
		if op.Match != nil || op.Replace != nil || op.Text != nil || op.UniqueKey != nil {
			return edit{}, fmt.Errorf("delete accepts only op and the address")
		}
	default:
		return edit{}, fmt.Errorf("unknown operation %q", op.Op)
	}
	if pattern != nil {
		compiled, err := regexp.Compile(*pattern)
		if err != nil {
			return edit{}, err
		}
		result.pattern = compiled
	}
	if err := result.checkReplacement(); err != nil {
		return edit{}, err
	}
	return result, nil
}
