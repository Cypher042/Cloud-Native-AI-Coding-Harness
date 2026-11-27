package harness

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ollama "github.com/ollama/ollama/api"
)

func TestResolveWorkspacePathRejectsEscapesAndSymlinks(t *testing.T) {
	workspace := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := resolveWorkspacePath(workspace, "../outside.txt", false); err == nil {
		t.Fatal("expected parent traversal to be rejected")
	}

	link := filepath.Join(workspace, "linked.txt")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}
	if _, err := resolveWorkspacePath(workspace, "linked.txt", false); err == nil {
		t.Fatal("expected symbolic link to be rejected")
	}
}

func TestExecuteToolWritesAndReadsInsideWorkspace(t *testing.T) {
	workspace := t.TempDir()
	write := makeToolCall("write_file", map[string]any{
		"path":    "nested/example.txt",
		"content": "first line\nsecond line\n",
	})
	if result, err := executeTool(context.Background(), workspace, write); err != nil || result != "file written" {
		t.Fatalf("write_file = %q, %v; want file written, nil", result, err)
	}

	read := makeToolCall("read_file", map[string]any{"path": "nested/example.txt"})
	result, err := executeTool(context.Background(), workspace, read)
	if err != nil {
		t.Fatalf("read_file returned error: %v", err)
	}
	if !strings.Contains(result, "   1  first line") || !strings.Contains(result, "   2  second line") {
		t.Fatalf("read_file output missing numbered lines: %q", result)
	}
}

func TestUserPromptReadsPipedInput(t *testing.T) {
	prompt, err := ReadPrompt(nil, strings.NewReader("  fix the bug  \n"))
	if err != nil {
		t.Fatalf("ReadPrompt returned error: %v", err)
	}
	if prompt != "fix the bug" {
		t.Fatalf("ReadPrompt = %q, want %q", prompt, "fix the bug")
	}
}

func makeToolCall(name string, arguments map[string]any) ollama.ToolCall {
	args := ollama.NewToolCallFunctionArguments()
	for key, value := range arguments {
		args.Set(key, value)
	}
	return ollama.ToolCall{
		Function: ollama.ToolCallFunction{
			Name:      name,
			Arguments: args,
		},
	}
}
