// Command mg is the Mango terminal code editor: mg [dir]
package main

import (
	"fmt"
	"os"

	tea "charm.land/bubbletea/v2"

	"mango-editor/internal/config"
	"mango-editor/internal/ui"
)

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	m, err := ui.NewModel(root)
	if err != nil {
		fmt.Fprintln(os.Stderr, "mg:", err)
		os.Exit(1)
	}
	_ = config.RecordProject(root)
	if _, err := tea.NewProgram(m).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "mg:", err)
		os.Exit(1)
	}
}
