package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildUniversalInstallPromptExportsBundleAndIncludesPaths(t *testing.T) {
	dataDir := t.TempDir()
	prompt, err := BuildUniversalInstallPrompt(dataDir)
	if err != nil {
		t.Fatalf("BuildUniversalInstallPrompt: %v", err)
	}
	skillDir := filepath.Join(dataDir, "skills", "mornstack")
	skillDoc := filepath.Join(skillDir, "SKILL.md")
	scriptPath := filepath.Join(skillDir, "scripts", "mornstack.py")

	for _, p := range []string{skillDoc, scriptPath} {
		info, err := os.Stat(p)
		if err != nil || info.Size() == 0 {
			t.Fatalf("expected exported skill file %s to exist and be non-empty: %v", p, err)
		}
	}
	for _, want := range []string{skillDir, skillDoc, scriptPath, "projects", "--pr", "--note"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("expected universal install prompt to contain %q, got:\n%s", want, prompt)
		}
	}
}
