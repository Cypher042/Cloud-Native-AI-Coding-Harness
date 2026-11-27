package main

import (
	"context"
	"log"
	"os"
	"time"

	"github.com/Cypher042/Cloud-Native-AI-Coding-Harness/harness"
	"github.com/Cypher042/Cloud-Native-AI-Coding-Harness/tui"
)

func main() {
	if len(os.Args) == 1 {
		if err := tui.Run(os.Stdin, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}

	prompt, err := harness.ReadPrompt(os.Args[1:], os.Stdin)
	if err != nil {
		log.Fatal(err)
	}

	ctx, stop := context.WithTimeout(context.Background(), 10*time.Minute)
	defer stop()

	if err := harness.Run(ctx, prompt, os.Stdout); err != nil {
		log.Fatal(err)
	}
}
