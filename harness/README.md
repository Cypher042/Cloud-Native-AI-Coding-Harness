# Harness

A minimal Ollama-powered coding agent. Run the command from the project
directory so file tools stay scoped to that workspace:

Start Ollama locally and pull the default model first:

```sh
ollama pull deepseek-r1:7b
```

```sh
go run ./cmd/harness
```

Pass a task directly for one-shot mode:

```sh
go run ./cmd/harness "Add a health check endpoint"
```

The task can also be piped on standard input. Set `OLLAMA_MODEL` to override the
default `deepseek-r1:7b` model. The Ollama client connects to the local server
by default; set `OLLAMA_HOST` only if you intend to use another Ollama server.
The agent can list, read, and write project files and run `go test ./...`;
arbitrary shell commands are not exposed.
