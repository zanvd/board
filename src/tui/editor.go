package tui

import (
	"os/exec"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// EditorLauncher runs an external editor on a file.
type EditorLauncher interface {
	// Edit returns a command that suspends the UI, runs the editor on path, and reports how it ended through done.
	Edit(path string, done func(error) tea.Msg) tea.Cmd
}

// NewEditor returns the launcher for the editor the environment names: $VISUAL, then $EDITOR, then vi.
func NewEditor(getenv func(string) string) EditorLauncher { return execEditor{getenv: getenv} }

type execEditor struct {
	getenv func(string) string
}

func (e execEditor) Edit(path string, done func(error) tea.Msg) tea.Cmd {
	return tea.ExecProcess(editorCmd(e.getenv, path), tea.ExecCallback(done))
}

// editorCmd builds the command that edits path. It's split on spaces, so a value such as "code --wait" works.
func editorCmd(getenv func(string) string, path string) *exec.Cmd {
	args := []string{"vi"}
	for _, name := range []string{"VISUAL", "EDITOR"} {
		if f := strings.Fields(getenv(name)); len(f) > 0 {
			args = f
			break
		}
	}
	return exec.Command(args[0], append(args[1:], path)...)
}
