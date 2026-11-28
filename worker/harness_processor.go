package worker

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Cypher042/Cloud-Native-AI-Coding-Harness/harness"
	"github.com/Cypher042/Cloud-Native-AI-Coding-Harness/queue"
	"github.com/Cypher042/Cloud-Native-AI-Coding-Harness/repostore"
)

type HarnessProcessor struct {
	RepositoryStore repostore.Store
}

type TaskPayload struct {
	Prompt        string `json:"prompt"`
	WorkspaceBlob string `json:"workspace_blob"`
}

type TaskResult struct {
	Output        string `json:"output"`
	WorkspaceBlob string `json:"workspace_blob"`
}

func (p HarnessProcessor) Process(ctx context.Context, run *queue.Run) (json.RawMessage, error) {
	if p.RepositoryStore == nil {
		return nil, errors.New("repository store is required")
	}
	var task TaskPayload
	if err := json.Unmarshal(run.Payload, &task); err != nil {
		return nil, fmt.Errorf("decode run payload: %w", err)
	}
	if strings.TrimSpace(task.Prompt) == "" {
		return nil, errors.New("task prompt is required")
	}
	if task.WorkspaceBlob == "" {
		return nil, errors.New("workspace_blob is required")
	}
	archive, err := p.RepositoryStore.Download(ctx, task.WorkspaceBlob)
	if err != nil {
		return nil, err
	}
	workspace, err := os.MkdirTemp("", "harness-run-")
	if err != nil {
		return nil, fmt.Errorf("create task workspace: %w", err)
	}
	defer func() {
		_ = os.RemoveAll(workspace)
	}()
	if err := extractWorkspace(archive, workspace); err != nil {
		return nil, fmt.Errorf("extract task workspace: %w", err)
	}
	var output bytes.Buffer
	if err := harness.RunInWorkspace(ctx, task.Prompt, &output, workspace); err != nil {
		return nil, fmt.Errorf("run harness: %w", err)
	}
	resultArchive, err := archiveWorkspace(workspace)
	if err != nil {
		return nil, fmt.Errorf("archive task result: %w", err)
	}
	resultKey := "runs/" + run.ID + "/workspace-result.tar"
	if err := p.RepositoryStore.Upload(ctx, resultKey, resultArchive); err != nil {
		return nil, fmt.Errorf("upload task result: %w", err)
	}
	result, err := json.Marshal(TaskResult{Output: output.String(), WorkspaceBlob: resultKey})
	if err != nil {
		return nil, fmt.Errorf("encode task result: %w", err)
	}
	return result, nil
}

func extractWorkspace(archive []byte, destination string) error {
	reader := tar.NewReader(bytes.NewReader(archive))
	root, err := filepath.Abs(destination)
	if err != nil {
		return fmt.Errorf("resolve workspace directory: %w", err)
	}
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Clean(header.Name)
		if name == "." && header.Typeflag == tar.TypeDir {
			continue
		}
		if name == "." || path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") {
			return fmt.Errorf("unsafe archive path %q", header.Name)
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA && header.Typeflag != tar.TypeDir {
			return fmt.Errorf("unsupported archive entry type for %q", header.Name)
		}
		target := filepath.Join(root, filepath.FromSlash(name))
		relative, err := filepath.Rel(root, target)
		if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
			return fmt.Errorf("archive path escapes workspace: %q", header.Name)
		}
		if header.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		mode := os.FileMode(header.Mode) & 0o777
		file, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		if _, err := io.CopyN(file, reader, header.Size); err != nil {
			_ = file.Close()
			return err
		}
		if err := file.Close(); err != nil {
			return err
		}
	}
}

func archiveWorkspace(root string) ([]byte, error) {
	var archive bytes.Buffer
	writer := tar.NewWriter(&archive)
	err := filepath.WalkDir(root, func(filePath string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, filePath)
		if err != nil {
			return err
		}
		if relative == "." {
			return nil
		}
		if !info.Mode().IsRegular() && !info.IsDir() {
			return fmt.Errorf("unsupported workspace file type: %s", relative)
		}
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(relative)
		if err := writer.WriteHeader(header); err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		file, err := os.Open(filePath)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(writer, file)
		closeErr := file.Close()
		return errors.Join(copyErr, closeErr)
	})
	if err != nil {
		_ = writer.Close()
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return archive.Bytes(), nil
}
