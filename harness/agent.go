package harness

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	ollama "github.com/ollama/ollama/api"
)

// Run executes one coding task and writes assistant and tool progress to output.
func Run(ctx context.Context, prompt string, output io.Writer) error {
	if strings.TrimSpace(prompt) == "" {
		return errors.New("task prompt cannot be empty")
	}
	if output == nil {
		return errors.New("output writer is required")
	}
	client, err := ollama.ClientFromEnvironment()
	if err != nil {
		return fmt.Errorf("create Ollama client: %w", err)
	}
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
		model = DefaultModel
	}

	messages := []ollama.Message{
		{
			Role: "system",
			Content: "You are a coding agent working only in the current project directory. " +
				"Use the provided tools to inspect and modify files, and run Go tests when useful. " +
				"Do not claim a change or test succeeded unless the corresponding tool confirms it.",
		},
		{Role: "user", Content: prompt},
	}

	stream := false
	for turn := 0; turn < maxTurns; turn++ {
		var response ollama.ChatResponse
		err := client.Chat(ctx, &ollama.ChatRequest{
			Model:    model,
			Messages: messages,
			Tools:    agentTools(),
			Stream:   &stream,
		}, func(chunk ollama.ChatResponse) error {
			response = chunk
			return nil
		})
		if err != nil {
			return fmt.Errorf("Ollama chat: %w", err)
		}
		if response.Message.Role == "" {
			return errors.New("Ollama returned an empty response")
		}
		messages = append(messages, response.Message)
		if response.Message.Content != "" {
			fmt.Fprint(output, response.Message.Content)
		}
		if len(response.Message.ToolCalls) == 0 {
			return nil
		}

		for _, call := range response.Message.ToolCalls {
			fmt.Fprintf(output, "\n[tool: %s]\n", call.Function.Name)
			result, err := executeTool(ctx, workspace, call)
			if err != nil {
				result = "error: " + err.Error()
			}
			messages = append(messages, ollama.Message{
				Role:     "tool",
				ToolName: call.Function.Name,
				Content:  result,
			})
		}
	}
	return fmt.Errorf("agent stopped after reaching the %d-turn limit", maxTurns)
}
