package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExecute_NoArgs(t *testing.T) {
	// Save original SubCommands
	orig := Root.SubCommands
	Root.SubCommands = make(map[string]*Command)
	defer func() { Root.SubCommands = orig }()

	code := Execute([]string{"foundry"})
	if code != 0 {
		t.Errorf("expected exit 0, got %d", code)
	}
}

func TestExecute_Help(t *testing.T) {
	orig := Root.SubCommands
	Root.SubCommands = make(map[string]*Command)
	defer func() { Root.SubCommands = orig }()

	for _, flag := range []string{"--help", "-h", "help"} {
		code := Execute([]string{"foundry", flag})
		if code != 0 {
			t.Errorf("Execute(%s) = %d, want 0", flag, code)
		}
	}
}

func TestExecute_Version(t *testing.T) {
	orig := Root.SubCommands
	Root.SubCommands = make(map[string]*Command)
	defer func() { Root.SubCommands = orig }()

	for _, flag := range []string{"--version", "-v", "version"} {
		code := Execute([]string{"foundry", flag})
		if code != 0 {
			t.Errorf("Execute(%s) = %d, want 0", flag, code)
		}
	}
}

func TestExecute_UnknownCommand(t *testing.T) {
	orig := Root.SubCommands
	Root.SubCommands = make(map[string]*Command)
	defer func() { Root.SubCommands = orig }()

	code := Execute([]string{"foundry", "nonexistent"})
	if code != 1 {
		t.Errorf("expected exit 1, got %d", code)
	}
}

func TestExecute_CommandRun(t *testing.T) {
	orig := Root.SubCommands
	Root.SubCommands = make(map[string]*Command)
	defer func() { Root.SubCommands = orig }()

	called := false
	Root.SubCommands["test-cmd"] = &Command{
		Name: "test-cmd",
		Run: func(args []string) error {
			called = true
			return nil
		},
	}

	code := Execute([]string{"foundry", "test-cmd"})
	if code != 0 {
		t.Errorf("expected exit 0, got %d", code)
	}
	if !called {
		t.Error("command Run was not called")
	}
}

func TestExecute_CommandError(t *testing.T) {
	orig := Root.SubCommands
	Root.SubCommands = make(map[string]*Command)
	defer func() { Root.SubCommands = orig }()

	Root.SubCommands["err-cmd"] = &Command{
		Name: "err-cmd",
		Run: func(args []string) error {
			return os.ErrNotExist
		},
	}

	code := Execute([]string{"foundry", "err-cmd"})
	if code != 1 {
		t.Errorf("expected exit 1, got %d", code)
	}
}

func TestExecute_NilRun(t *testing.T) {
	orig := Root.SubCommands
	Root.SubCommands = make(map[string]*Command)
	defer func() { Root.SubCommands = orig }()

	Root.SubCommands["nil-cmd"] = &Command{
		Name:        "nil-cmd",
		Description: "has no run",
	}

	code := Execute([]string{"foundry", "nil-cmd"})
	if code != 0 {
		t.Errorf("expected exit 0 for nil Run, got %d", code)
	}
}

func TestExecute_SubCommand(t *testing.T) {
	orig := Root.SubCommands
	Root.SubCommands = make(map[string]*Command)
	defer func() { Root.SubCommands = orig }()

	subCalled := false
	Root.SubCommands["parent"] = &Command{
		Name: "parent",
		SubCommands: map[string]*Command{
			"child": {
				Name: "child",
				Run: func(args []string) error {
					subCalled = true
					return nil
				},
			},
		},
	}

	code := Execute([]string{"foundry", "parent", "child"})
	if code != 0 {
		t.Errorf("expected exit 0, got %d", code)
	}
	if !subCalled {
		t.Error("subcommand was not called")
	}
}

func TestParseFlag(t *testing.T) {
	tests := []struct {
		name      string
		args      []string
		flag      string
		wantVal   string
		wantLen   int
	}{
		{"separate", []string{"--output", "/tmp"}, "--output", "/tmp", 0},
		{"equals", []string{"--output=/tmp"}, "--output", "/tmp", 0},
		{"not found", []string{"--other", "val"}, "--output", "", 2},
		{"empty", []string{}, "--output", "", 0},
		{"flag at end no value", []string{"--output"}, "--output", "", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			val, remaining := ParseFlag(tt.args, tt.flag)
			if val != tt.wantVal {
				t.Errorf("value = %q, want %q", val, tt.wantVal)
			}
			if len(remaining) != tt.wantLen {
				t.Errorf("remaining len = %d, want %d", len(remaining), tt.wantLen)
			}
		})
	}
}

func TestHasFlag(t *testing.T) {
	if !HasFlag([]string{"--verbose", "--debug"}, "--verbose") {
		t.Error("expected true for present flag")
	}
	if HasFlag([]string{"--verbose"}, "--debug") {
		t.Error("expected false for absent flag")
	}
	if HasFlag([]string{}, "--debug") {
		t.Error("expected false for empty args")
	}
	if !HasFlag([]string{"-v", "--debug"}, "-v", "--verbose") {
		t.Error("expected true for multi-flag match")
	}
}

func TestRegister(t *testing.T) {
	orig := Root.SubCommands
	Root.SubCommands = make(map[string]*Command)
	defer func() { Root.SubCommands = orig }()

	cmd := &Command{Name: "my-cmd", Description: "test"}
	Register(cmd)
	if _, ok := Root.SubCommands["my-cmd"]; !ok {
		t.Error("Register did not add command")
	}
}

func TestIsFlag(t *testing.T) {
	if !isFlag("--test") {
		t.Error("expected true for --test")
	}
	if !isFlag("-v") {
		t.Error("expected true for -v")
	}
	if isFlag("hello") {
		t.Error("expected false for hello")
	}
	if isFlag("") {
		t.Error("expected false for empty string")
	}
}

func TestResolveFiles(t *testing.T) {
	dir := t.TempDir()
	// Create YAML files
	os.WriteFile(filepath.Join(dir, "a.yaml"), []byte("test"), 0o644)
	os.WriteFile(filepath.Join(dir, "b.yml"), []byte("test"), 0o644)
	os.WriteFile(filepath.Join(dir, "c.txt"), []byte("test"), 0o644)

	t.Run("directory", func(t *testing.T) {
		files, err := resolveFiles(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(files) != 2 {
			t.Errorf("expected 2 yaml files, got %d", len(files))
		}
	})

	t.Run("single file", func(t *testing.T) {
		f := filepath.Join(dir, "a.yaml")
		files, err := resolveFiles(f)
		if err != nil {
			t.Fatal(err)
		}
		if len(files) != 1 || files[0] != f {
			t.Errorf("expected [%s], got %v", f, files)
		}
	})

	t.Run("empty dir", func(t *testing.T) {
		empty := t.TempDir()
		_, err := resolveFiles(empty)
		if err == nil {
			t.Error("expected error for empty directory")
		}
	})

	t.Run("not found", func(t *testing.T) {
		_, err := resolveFiles("/nonexistent/path")
		if err == nil {
			t.Error("expected error for nonexistent path")
		}
	})
}

func TestRepeat(t *testing.T) {
	if got := repeat("─", 3); got != "───" {
		t.Errorf("repeat = %q, want %q", got, "───")
	}
	if got := repeat("x", 0); got != "" {
		t.Errorf("repeat 0 = %q, want empty", got)
	}
}
