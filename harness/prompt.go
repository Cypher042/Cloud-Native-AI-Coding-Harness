package harness

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// ReadPrompt reads a task from command-line arguments or standard input.
func ReadPrompt(args []string, stdin io.Reader) (string, error) {
	if len(args) > 0 {
		prompt := strings.TrimSpace(strings.Join(args, " "))
		if prompt == "" {
			return "", errors.New("task prompt cannot be empty")
		}
		return prompt, nil
	}
	if file, ok := stdin.(*os.File); ok {
		info, err := file.Stat()
		if err != nil {
			return "", fmt.Errorf("inspect stdin: %w", err)
		}
		if info.Mode()&os.ModeCharDevice != 0 {
			return "", errors.New("provide a task as arguments or pipe it on stdin")
		}
	}
	content, err := io.ReadAll(stdin)
	if err != nil {
		return "", fmt.Errorf("read task from stdin: %w", err)
	}
	prompt := strings.TrimSpace(string(content))
	if prompt == "" {
		return "", errors.New("task prompt cannot be empty")
	}
	return prompt, nil
}
