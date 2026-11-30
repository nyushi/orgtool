package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

func validateContent(command string, content []byte) error {
	if command == "" {
		return nil
	}
	validator := exec.Command("/bin/sh", "-c", command)
	validator.Stdin = bytes.NewReader(content)
	if err := validator.Run(); err != nil {
		return &problem{"validation_rejected", fmt.Sprintf("validator failed: %v", err), "Check --validate and the proposed content."}
	}
	return nil
}

func replaceWithHistory(target string, original, next []byte, mode os.FileMode, options writeOptions) error {
	dir := options.historyDir
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}

	// The resolved target identifies the history stream even when several
	// files with the same basename share a directory.
	prefix := fmt.Sprintf("orgtool-%x-", sha256.Sum256([]byte(target)))
	var versions []string
	var latest uint64
	for _, entry := range entries {
		sequence, ok := strings.CutPrefix(entry.Name(), prefix)
		if !ok || len(sequence) != 20 {
			continue
		}
		number, err := strconv.ParseUint(sequence, 10, 64)
		if err != nil || fmt.Sprintf("%020d", number) != sequence {
			continue
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("history entry %q is not a regular file", entry.Name())
		}
		latest = number
		versions = append(versions, filepath.Join(dir, entry.Name()))
	}
	if latest == ^uint64(0) {
		return fmt.Errorf("history sequence exhausted")
	}
	snapshot := filepath.Join(dir, fmt.Sprintf("%s%020d", prefix, latest+1))
	if err := replaceFile(snapshot, original, 0600); err != nil {
		return fmt.Errorf("save history: %w", err)
	}
	if err := replaceFile(target, next, mode); err != nil {
		return errors.Join(err, os.Remove(snapshot))
	}

	versions = append(versions, snapshot)
	var pruneError error
	for _, version := range versions[:max(0, len(versions)-options.keep)] {
		if err := os.Remove(version); err != nil && !os.IsNotExist(err) {
			pruneError = errors.Join(pruneError, err)
		}
	}
	if pruneError != nil {
		return fmt.Errorf("file replaced but history pruning failed: %w", pruneError)
	}
	return nil
}
