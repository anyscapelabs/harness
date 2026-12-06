package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunSandboxPipelineRealExec(t *testing.T) {
	dir := t.TempDir()
	csv := "product,price\nWidget,10\nGadget,25\nWidget,10\n"
	if err := os.WriteFile(filepath.Join(dir, "input.csv"), []byte(csv), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := runSandboxPipeline(context.Background(), dir, `cut -d, -f1 input.csv | sort | uniq -c`, "input.csv")
	if err != nil {
		t.Fatalf("pipeline failed: %v", err)
	}
	if !strings.Contains(out, "2 Widget") || !strings.Contains(out, "1 Gadget") {
		t.Fatalf("unexpected pipeline output: %q", out)
	}

	out, err = runSandboxPipeline(context.Background(), dir, `grep -c Widget`, "input.csv")
	if err != nil {
		t.Fatalf("grep failed: %v", err)
	}
	if strings.TrimSpace(out) != "2" {
		t.Fatalf("grep count = %q", out)
	}
}

func TestRunSandboxPipelineRejectsUnknownBinary(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "input.csv"), []byte("a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runSandboxPipeline(context.Background(), dir, "curl http://evil.example", "input.csv"); err == nil {
		t.Fatal("expected unknown binary to be rejected")
	}
}
