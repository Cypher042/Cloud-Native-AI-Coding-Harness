package harness

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	ollama "github.com/ollama/ollama/api"
)

const maxToolOutput = 16 * 1024

func agentTools() ollama.Tools {
	return ollama.Tools{
		functionTool("list_files", "List entries in a project directory.", map[string]string{
			"path": "Relative directory path; use . for the project root.",
		}, "path"),
		functionTool("read_file", "Read a project file with line numbers.", map[string]string{
			"path": "Relative file path inside the project.",
		}, "path"),
		functionTool("write_file", "Create or replace a project file.", map[string]string{
			"path":    "Relative file path inside the project.",
			"content": "Complete new file contents.",
		}, "path", "content"),
		functionTool("run_go_tests", "Run `go test ./...` in the project directory.", nil),
	}
}

func functionTool(name, description string, propertyDescriptions map[string]string, required ...string) ollama.Tool {
	properties := ollama.NewToolPropertiesMap()
	for name, description := range propertyDescriptions {
		properties.Set(name, ollama.ToolProperty{
			Type:        ollama.PropertyType{"string"},
			Description: description,
		})
	}
	return ollama.Tool{
		Type: "function",
		Function: ollama.ToolFunction{
			Name:        name,
			Description: description,
			Parameters: ollama.ToolFunctionParameters{
				Type:       "object",
				Properties: properties,
				Required:   required,
			},
		},
	}
}

func executeTool(ctx context.Context, workspace string, call ollama.ToolCall) (string, error) {
	switch call.Function.Name {
	case "list_files":
		var input struct {
			Path string `json:"path"`
		}
		if err := decodeToolArguments(call.Function.Arguments, &input); err != nil {
			return "", fmt.Errorf("decode list_files arguments: %w", err)
		}
		if input.Path == "" {
			input.Path = "."
		}
		path, err := resolveWorkspacePath(workspace, input.Path, false)
		if err != nil {
			return "", err
		}
		entries, err := os.ReadDir(path)
		if err != nil {
			return "", fmt.Errorf("list directory: %w", err)
		}
		var output strings.Builder
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() {
				name += string(os.PathSeparator)
			}
			fmt.Fprintln(&output, name)
		}
		return truncate(output.String()), nil

	case "read_file":
		var input struct {
			Path string `json:"path"`
		}
		if err := decodeToolArguments(call.Function.Arguments, &input); err != nil {
			return "", fmt.Errorf("decode read_file arguments: %w", err)
		}
		path, err := resolveWorkspacePath(workspace, input.Path, false)
		if err != nil {
			return "", err
		}
		file, err := os.Open(path)
		if err != nil {
			return "", fmt.Errorf("read file: %w", err)
		}
		defer file.Close()

		var output strings.Builder
		scanner := bufio.NewScanner(io.LimitReader(file, maxToolOutput*4))
		scanner.Buffer(make([]byte, 4096), maxToolOutput*4)
		line := 1
		for scanner.Scan() {
			fmt.Fprintf(&output, "%4d  %s\n", line, scanner.Text())
			line++
			if output.Len() > maxToolOutput {
				return truncate(output.String()), nil
			}
		}
		if err := scanner.Err(); err != nil {
			return "", fmt.Errorf("read file contents: %w", err)
		}
		return truncate(output.String()), nil

	case "write_file":
		var input struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		if err := decodeToolArguments(call.Function.Arguments, &input); err != nil {
			return "", fmt.Errorf("decode write_file arguments: %w", err)
		}
		path, err := resolveWorkspacePath(workspace, input.Path, true)
		if err != nil {
			return "", err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", fmt.Errorf("create parent directories: %w", err)
		}
		if _, err := resolveWorkspacePath(workspace, input.Path, true); err != nil {
			return "", err
		}
		if err := os.WriteFile(path, []byte(input.Content), 0o644); err != nil {
			return "", fmt.Errorf("write file: %w", err)
		}
		return "file written", nil

	case "run_go_tests":
		testCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(testCtx, "go", "test", "./...")
		cmd.Dir = workspace
		output, err := cmd.CombinedOutput()
		text := truncate(string(output))
		if err != nil {
			return text, fmt.Errorf("go test failed: %w", err)
		}
		if text == "" {
			text = "go test ./... passed"
		}
		return text, nil

	default:
		return "", fmt.Errorf("unknown tool %q", call.Function.Name)
	}
}

func decodeToolArguments(arguments ollama.ToolCallFunctionArguments, target any) error {
	data, err := json.Marshal(arguments.ToMap())
	if err != nil {
		return fmt.Errorf("encode tool arguments: %w", err)
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("decode tool arguments: %w", err)
	}
	return nil
}

func truncate(value string) string {
	if len(value) <= maxToolOutput {
		return value
	}
	return value[:maxToolOutput] + "\n[output truncated]"
}
