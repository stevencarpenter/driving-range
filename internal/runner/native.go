package runner

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/stevencarpenter/driving-range/internal/model"
	runtimefiles "github.com/stevencarpenter/driving-range/runtime"
)

// workbenchEnv reports the value the shims test for. It is empty in classic
// mode, where no emulator is listening for the trigger sequence.
func workbenchEnv(workbench bool) string {
	if workbench {
		return "1"
	}
	return ""
}

// NewNative uses the player's installed tools for practice and Docker for checks.
func NewNative(image, workspaceRoot string) *Runner {
	r := New(image)
	r.nativeRoot = workspaceRoot
	return r
}

func (r *Runner) nativeDirectory(a model.Attempt) (string, error) {
	root, err := r.openNativeDirectory(a)
	if err != nil || root == nil {
		return "", err
	}
	defer root.Close()
	return root.Name(), nil
}

// Keep the verified directory open when a snapshot will read its contents.
func (r *Runner) openNativeDirectory(a model.Attempt) (*os.Root, error) {
	if r.nativeRoot == "" {
		return nil, nil
	}
	if err := identity(a); err != nil {
		return nil, err
	}
	dir := filepath.Join(r.nativeRoot, a.Workspace)
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("native workspace must be an owned directory, not a link")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		root.Close()
		return nil, errors.New("native workspace changed while opening")
	}
	owner, err := root.ReadFile("owner")
	if err != nil || string(owner) != a.ID {
		root.Close()
		return nil, errors.New("native workspace belongs to another owner")
	}
	info, err = root.Lstat("files")
	if err != nil || !info.IsDir() {
		root.Close()
		return nil, errors.New("native workspace files must be a directory, not a link")
	}
	return root, nil
}

// nativeShell reports the interactive shell for native practice. When the
// exercise teaches the shell itself (its editor names a shell listed in
// Tools), that shell stays pinned. Otherwise the shell is incidental to the
// task (python, search, fzf) and the player's SHELL is preferred, so dotfiles,
// aliases such as vim=nvim, and keybindings load normally. Unusable SHELL
// values fall back to the exercise shell.
func nativeShell(c model.Challenge) string {
	exercise := c.Editor
	if exercise == "" {
		exercise = "bash"
	}
	if slices.Contains(c.Tools, exercise) {
		return exercise
	}
	if shell, err := exec.LookPath(os.Getenv("SHELL")); err == nil {
		return shell
	}
	return exercise
}

// shellBanner lists the commands that work in this session. Checks and hints
// need the embedded pane; leaving the shell checks the work in either mode.
func (r *Runner) shellBanner(c model.Challenge) string {
	var commands []string
	if c.SubmissionFile != "" {
		commands = append(commands, "golf-edit: open "+c.SubmissionFile)
	}
	if r.workbench {
		commands = append(commands, "golf-check: test it", "golf-hint")
	}
	commands = append(commands, "golf-brief")
	banner := strings.Join(commands, " | ") + "\nExit to check your work."
	if !r.workbench {
		// Nothing else shows this once the exercise owns the whole terminal.
		banner = c.Instruction() + "\n" + banner
	}
	return banner
}

// writeHelpers refreshes the brief and commands on every launch, so an attempt
// started by an older golf gains the current ones when it is resumed. The
// player's files directory is never touched.
func (r *Runner) writeHelpers(c model.Challenge, a model.Attempt) error {
	root, err := r.openNativeDirectory(a)
	if err != nil {
		return err
	}
	if root == nil {
		return errors.New("native workspace is missing")
	}
	defer root.Close()
	if err = root.WriteFile("brief.txt", []byte(c.FullBrief()), 0600); err != nil {
		return err
	}
	if err = root.MkdirAll("bin", 0700); err != nil {
		return err
	}
	if err = root.WriteFile("bin/golf-brief", []byte("#!/bin/sh\ncat -- \"$GOLF_BRIEF_FILE\"\n"), 0700); err != nil {
		return err
	}
	for _, name := range []string{"golf-check", "golf-hint", "golf-edit"} {
		body, err := runtimefiles.Files.ReadFile(name)
		if err != nil {
			return err
		}
		if err = root.WriteFile("bin/"+name, body, 0700); err != nil {
			return err
		}
	}
	return nil
}

// exportNative writes a validated snapshot to a new workspace owned by a.
func (r *Runner) exportNative(files map[string]string, a model.Attempt) (string, error) {
	if err := os.MkdirAll(r.nativeRoot, 0700); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(r.nativeRoot, ".prepare-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	if err = os.Mkdir(filepath.Join(stage, "files"), 0700); err != nil {
		return "", err
	}
	for name, data := range files {
		target := filepath.Join(stage, "files", filepath.FromSlash(name))
		if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return "", err
		}
		file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return "", err
		}
		_, writeErr := io.WriteString(file, data)
		if err = errors.Join(writeErr, file.Close()); err != nil {
			return "", err
		}
	}
	if err = os.WriteFile(filepath.Join(stage, "owner"), []byte(a.ID), 0600); err != nil {
		return "", err
	}
	dir := filepath.Join(r.nativeRoot, a.Workspace)
	return dir, os.Rename(stage, dir)
}

func (r *Runner) prepareNative(ctx context.Context, c model.Challenge, a model.Attempt) (*Session, error) {
	argv := []string{c.Editor, "-i"}
	switch c.Editor {
	case "nvim", "vim":
		argv = []string{"nvim", "--", c.Entrypoint}
	case "bash", "zsh", "":
		// A shell editor is the only case the player's SHELL may replace. Any
		// other editor hosts the exercise directly and keeps its command.
		argv[0] = nativeShell(c)
	}
	if _, err := exec.LookPath(argv[0]); err != nil {
		return nil, fmt.Errorf("install %s on your host to practice: %w", filepath.Base(argv[0]), err)
	}
	if c.Editor != "nvim" && c.Editor != "vim" {
		argv = append([]string{"/bin/sh", "-c", `printf '%s\n' "$1"; shift; exec "$@"`, "golf", r.shellBanner(c)}, argv...)
	}
	dir, err := r.nativeDirectory(a)
	if err != nil {
		return nil, err
	}
	if dir == "" {
		// Trusted setup scripts run only in Docker. Export a validated snapshot.
		isolated := New(r.image)
		s, err := isolated.Prepare(ctx, c, a)
		if err != nil {
			return nil, err
		}
		if result := s.Finish(nil); result.Error != "" {
			return nil, errors.New(result.Error)
		}
		files, err := isolated.snapshot(ctx, a)
		if err != nil {
			return nil, err
		}
		if dir, err = r.exportNative(files, a); err != nil {
			return nil, err
		}
	}
	if err = r.writeHelpers(c, a); err != nil {
		return nil, fmt.Errorf("write exercise helpers: %w", err)
	}
	lifetime, cancel := context.WithTimeout(ctx, time.Hour)
	cmd := exec.CommandContext(lifetime, argv[0], argv[1:]...)
	cmd.Dir = filepath.Join(dir, "files")
	cmd.Env = append(cmd.Environ(), "PATH="+filepath.Join(dir, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"), "GOLF_BRIEF_FILE="+filepath.Join(dir, "brief.txt"), "GOLF_WORKBENCH="+workbenchEnv(r.workbench))
	if c.SubmissionFile != "" {
		cmd.Env = append(cmd.Env, "GOLF_ANSWER_FILE="+filepath.Join(dir, "files", filepath.FromSlash(c.SubmissionFile)))
	}
	s := &Session{runner: r, challenge: c, ctx: lifetime, cancel: cancel, started: time.Now(), directory: dir, command: cmd}
	return s, nil
}

// nativeSnapshot confines reads to the owned tree and applies the Docker snapshot limits.
func nativeSnapshot(workspace *os.Root) (map[string]string, error) {
	info, err := workspace.Lstat("files")
	if err != nil || !info.IsDir() {
		return nil, errors.New("native workspace files must be a directory, not a link")
	}
	root, err := workspace.OpenRoot("files")
	if err != nil {
		return nil, err
	}
	defer root.Close()
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		return nil, errors.New("native workspace files changed while opening")
	}
	files := map[string]string{}
	count, total := 0, 0
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || name == "." {
			return walkErr
		}
		count++
		if !safePath(name) || count > maxFiles {
			return errors.New("native workspace has unsafe paths or exceeds 4096 entries")
		}
		if entry.IsDir() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Sys().(*syscall.Stat_t).Nlink != 1 {
			return fmt.Errorf("unsupported artifact type at %q: links and special files are forbidden", name)
		}
		if info.Size() > maxOutput {
			return errors.New("native workspace file exceeds 2 MiB")
		}
		file, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			return err
		}
		opened, err := file.Stat()
		if err != nil || !os.SameFile(info, opened) {
			file.Close()
			return fmt.Errorf("native workspace changed while reading %q", name)
		}
		data, err := io.ReadAll(io.LimitReader(file, maxOutput+1))
		file.Close()
		if err != nil {
			return err
		}
		total += len(data)
		if len(data) > maxOutput || total > maxSnapshot {
			return errors.New("native workspace exceeds snapshot byte limits")
		}
		files[name] = string(data)
		return nil
	})
	return files, err
}

func (r *Runner) cleanupNative(a model.Attempt) error {
	dir, err := r.nativeDirectory(a)
	if err != nil || dir == "" {
		return err
	}
	root, err := os.OpenRoot(r.nativeRoot)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.RemoveAll(a.Workspace)
}
