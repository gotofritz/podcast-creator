package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigInitCmd_IsRegisteredWithRoot(t *testing.T) {
	var found bool
	for _, c := range rootCmd.Commands() {
		if c.Use == "config" {
			found = true
			var hasInit bool
			for _, sub := range c.Commands() {
				if sub.Use == "init" {
					hasInit = true
					break
				}
			}
			if !hasInit {
				t.Error("config command has no 'init' subcommand")
			}
			break
		}
	}
	if !found {
		t.Error("configCmd is not registered with rootCmd")
	}
}

func TestRunConfigInit_WritesFile(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	err := runConfigInitTo(os.Stdin, dest, false, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("could not read written config: %v", err)
	}
	if !strings.Contains(string(data), "podcast:") {
		t.Error("config file missing 'podcast:' section")
	}
	if !strings.Contains(string(data), "JOPLIN_API_TOKEN") {
		t.Error("config file should mention JOPLIN_API_TOKEN")
	}
}

func TestRunConfigInit_RefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(dest, []byte("existing"), 0644); err != nil {
		t.Fatal(err)
	}

	err := runConfigInitTo(os.Stdin, dest, false, false)
	if err == nil {
		t.Fatal("expected error when file already exists")
	}
}

func TestRunConfigInit_ForceOverwrites(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(dest, []byte("old content"), 0644); err != nil {
		t.Fatal(err)
	}

	err := runConfigInitTo(os.Stdin, dest, false, true)
	if err != nil {
		t.Fatalf("unexpected error with --force: %v", err)
	}

	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) == "old content" {
		t.Error("file was not overwritten with --force")
	}
}

func TestRunConfigInit_CreatesParentDir(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "nested", "dir", "config.yaml")

	err := runConfigInitTo(os.Stdin, dest, false, false)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := os.Stat(dest); err != nil {
		t.Errorf("config file not created: %v", err)
	}
}

func TestRunConfigInit_Interactive(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	// Provide answers for the interactive prompts via a temp file used as stdin.
	inputs := "My Tech Show\nTech stuff I like\nJane Doe\njane@example.com\nen\nhttps://jane.github.io/pod\nhttps://jane.github.io/pod/art.png\nSamantha\n150\n./audio\nmain\n"
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	w.Close()

	err = runConfigInitTo(r, dest, true, false)
	r.Close()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	content := string(data)
	if !strings.Contains(content, "My Tech Show") {
		t.Error("interactive title not written")
	}
	if !strings.Contains(content, "jane@example.com") {
		t.Error("interactive email not written")
	}
	if !strings.Contains(content, "Samantha") {
		t.Error("interactive TTS voice not written")
	}
}

func TestRunConfigInit_InteractiveKeepsDefaultOnBlankInput(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "config.yaml")

	// Send only newlines — every field should keep its placeholder.
	inputs := strings.Repeat("\n", len(configFields))
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(inputs); err != nil {
		t.Fatal(err)
	}
	w.Close()

	err = runConfigInitTo(r, dest, true, false)
	r.Close()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"My Reading List"`) {
		t.Error("default title should be preserved when input is blank")
	}
}
