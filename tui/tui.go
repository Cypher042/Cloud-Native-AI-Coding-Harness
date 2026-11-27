package tui

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Cypher042/Cloud-Native-AI-Coding-Harness/harness"
)

// Run starts the interactive terminal interface.
func Run(input io.Reader, output io.Writer) error {
	workspace, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("get working directory: %w", err)
	}
	workspace, err = filepath.EvalSymlinks(workspace)
	if err != nil {
		return fmt.Errorf("resolve working directory: %w", err)
	}

	model := os.Getenv("OLLAMA_MODEL")
	if model == "" {
		model = harness.DefaultModel
	}
	fmt.Fprintf(output, "\033[1;36mCoding Harness\033[0m  \033[2m%s · %s\033[0m\n", workspace, model)
	fmt.Fprintln(output, "Enter a task; /help lists commands.")

	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	for {
		fmt.Fprint(output, "\n\033[1;32m> \033[0m")
		if !scanner.Scan() {
			break
		}
		prompt := strings.TrimSpace(scanner.Text())
		switch prompt {
		case "":
			continue
		case "/quit", "/exit":
			fmt.Fprintln(output, "Goodbye.")
			return nil
		case "/help":
			fmt.Fprintln(output, "/help  show commands\n/clear clear the screen\n/quit  exit")
			continue
		case "/clear":
			fmt.Fprint(output, "\033[2J\033[H")
			continue
		}

		fmt.Fprintln(output, "\033[1;35mHarness\033[0m")
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		err := harness.Run(ctx, prompt, output)
		cancel()
		if err != nil {
			fmt.Fprintf(output, "\n\033[1;31mError:\033[0m %v\n", err)
		} else {
			fmt.Fprintln(output)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("read terminal input: %w", err)
	}
	return nil
}
