// Command vsgo is a terminal code editor: vsgo [dir]
package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"vsgo/internal/ui"
)

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	m, err := ui.NewModel(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "vsgo:", err)
		os.Exit(1)
	}
	if _, err := tea.NewProgram(m, tea.WithAltScreen()).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "vsgo:", err)
		os.Exit(1)
	}
}
