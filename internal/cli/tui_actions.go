package cli

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Breee/system-setup/internal/config"
	"github.com/spf13/cobra"
)

type terminalAction struct {
	ctx         context.Context
	cmd         *exec.Cmd
	in          io.Reader
	out, stderr io.Writer
}

func (a *terminalAction) SetStdin(in io.Reader)   { a.in = in; a.cmd.Stdin = in }
func (a *terminalAction) SetStdout(out io.Writer) { a.out = out; a.cmd.Stdout = out }
func (a *terminalAction) SetStderr(out io.Writer) { a.stderr = out; a.cmd.Stderr = out }
func (a *terminalAction) Run() error {
	fmt.Fprint(a.out, "\x1b[?1049h\x1b[2J\x1b[H")
	defer fmt.Fprint(a.out, "\x1b[2J\x1b[H\x1b[?1049l")
	var diagnostic limitedDiagnostic
	a.cmd.Stderr = io.MultiWriter(a.stderr, &diagnostic)
	err := a.cmd.Run()
	if err != nil {
		fmt.Fprintln(a.stderr, "Action failed:", err)
	}
	fmt.Fprint(a.out, "\nPress Enter to return (the action display will be cleared).")
	ctx := a.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	read := make(chan error, 1)
	go func() {
		_, readErr := bufio.NewReader(a.in).ReadString('\n')
		read <- readErr
	}()
	var readErr error
	select {
	case <-ctx.Done():
		return ctx.Err()
	case readErr = <-read:
	}
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(safeText(diagnostic.String())))
	}
	return readErr
}

type limitedDiagnostic struct{ bytes.Buffer }

func (b *limitedDiagnostic) Write(data []byte) (int, error) {
	count := len(data)
	if available := 4096 - b.Len(); available > 0 {
		b.Buffer.Write(data[:min(available, count)])
	}
	return count, nil
}

func editCommand(dir func() string) *cobra.Command {
	return &cobra.Command{
		Use: "edit FILE", Short: "Edit a YAML resource, validate, and explicitly save without applying", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return editResource(cmd.Context(), dir(), args[0], cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
}

func configurationCopy(dir string) (string, func(), error) {
	snapshot, err := os.MkdirTemp("", "wok-config-*")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { os.RemoveAll(snapshot) }
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dir {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink in configuration: %s", path)
		}
		relative, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		target := filepath.Join(snapshot, relative)
		if entry.IsDir() {
			return os.Mkdir(target, 0700)
		}
		if !strings.HasSuffix(path, ".yaml") && !strings.HasSuffix(path, ".yml") {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0600)
	})
	if err != nil {
		cleanup()
		return "", nil, err
	}
	return snapshot, cleanup, nil
}

func editResource(ctx context.Context, dir, path string, in io.Reader, out, stderr io.Writer) error {
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return err
	}
	relative, err := filepath.Rel(absolute, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, "../") {
		return fmt.Errorf("resource must be inside configuration directory %s", absolute)
	}
	snapshot, cleanup, err := configurationCopy(absolute)
	if err != nil {
		return err
	}
	defer cleanup()
	before, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	parts := strings.Fields(editor)
	if len(parts) == 0 {
		return fmt.Errorf("EDITOR is empty")
	}
	child := exec.CommandContext(ctx, parts[0], append(parts[1:], filepath.Join(snapshot, relative))...)
	child.Stdin, child.Stdout, child.Stderr = in, out, stderr
	if err := child.Run(); err != nil {
		return fmt.Errorf("editor: %w", err)
	}
	if _, err := config.Load(snapshot); err != nil {
		return fmt.Errorf("not saved: %w", err)
	}
	data, err := os.ReadFile(filepath.Join(snapshot, relative))
	if err != nil {
		return err
	}
	if bytes.Equal(data, before) {
		fmt.Fprintln(out, "No changes.")
		return nil
	}
	fmt.Fprintf(out, "Validated %s. Save YAML only (does not apply)? [y/N]: ", path)
	answer, err := bufio.NewReader(in).ReadString('\n')
	if err != nil {
		return err
	}
	if strings.TrimSpace(strings.ToLower(answer)) != "y" {
		fmt.Fprintln(out, "Not saved.")
		return nil
	}
	if err := saveResource(path, before, data); err != nil {
		return err
	}
	fmt.Fprintln(out, "Saved. Preview tool/Access changes before applying; reload shell for shell/alias changes.")
	return nil
}

func saveResource(path string, before, after []byte) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("resource must be a regular file, not a symlink")
	}
	current, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, before) {
		return fmt.Errorf("configuration changed during edit; refusing to overwrite it")
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".wok-save-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if err := temp.Chmod(info.Mode().Perm()); err != nil {
		temp.Close()
		return err
	}
	if _, err := temp.Write(after); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}
