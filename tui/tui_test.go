package tui

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunHelpAndQuitWithoutCallingAgent(t *testing.T) {
	var output bytes.Buffer
	if err := Run(strings.NewReader("/help\n/quit\n"), &output); err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	for _, expected := range []string{"Coding Harness", "/help", "/clear", "Goodbye."} {
		if !strings.Contains(output.String(), expected) {
			t.Errorf("output missing %q: %q", expected, output.String())
		}
	}
}
