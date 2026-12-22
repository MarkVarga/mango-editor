// Command mg is the Mango terminal code editor:
//
//	mg              open the Welcome Screen (recent projects & files)
//	mg <dir>        open a folder
//	mg <file>[:ln]  open a file (optionally jumping to 1-based line ln)
//	mg --version    print version and exit
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/ui"
)

// version is overridden at release build time via -ldflags "-X main.version=vX.Y.Z".
var version = "v0.12.0"

const usageText = `Mango Editor (mg) — terminal code editor

Usage:
  mg                  Open the Welcome Screen (recent projects & files)
  mg <dir>            Open a workspace folder
  mg <file>[:line]    Open a file directly (optionally at 1-based line)
  mg --config-path    Print path to config.json and exit
  mg --config-schema  Print JSON Schema of safe configurable options and exit
  mg --version, -v    Print version and exit
  mg --help, -h       Show this help
`

// parseTarget splits an optional ":line" suffix from arg (1-based line number),
// preserving paths that literally exist on disk and Windows drive letters like C:\...
func parseTarget(arg string) (path string, line int) {
	if _, err := os.Stat(arg); err == nil {
		return arg, 0
	}
	idx := strings.LastIndexByte(arg, ':')
	if idx <= 0 {
		return arg, 0
	}
	// On Windows, "C:" has idx == 1; never split a bare drive letter.
	if idx == 1 && ((arg[0] >= 'a' && arg[0] <= 'z') || (arg[0] >= 'A' && arg[0] <= 'Z')) {
		return arg, 0
	}
	n, err := strconv.Atoi(arg[idx+1:])
	if err != nil || n <= 0 {
		return arg, 0
	}
	return arg[:idx], n
}

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--version", "-v":
			fmt.Printf("mango-editor (mg) %s\n", version)
			return
		case "--help", "-h":
			fmt.Print(usageText)
			return
		case "--config-path":
			p, err := config.ConfigPath()
			if err != nil {
				fmt.Fprintln(os.Stderr, "mg:", err)
				os.Exit(1)
			}
			fmt.Println(p)
			return
		case "--config-schema":
			fmt.Print(config.SchemaJSON())
			return
		}
	}

	var (
		m   ui.Model
		err error
	)

	if len(os.Args) <= 1 {
		cwd, cwdErr := os.Getwd()
		if cwdErr != nil {
			cwd = "."
		}
		m, err = ui.NewWelcomeModel(cwd, version)
	} else {
		target, line := parseTarget(os.Args[1])
		info, statErr := os.Stat(target)
		if statErr != nil {
			fmt.Fprintln(os.Stderr, "mg:", statErr)
			os.Exit(1)
		}
		if info.IsDir() {
			m, err = ui.NewModel(target)
			if err == nil {
				_ = config.RecordProject(target)
				m.RestoreWorkspaceSession()
			}
		} else {
			absFile, absErr := filepath.Abs(target)
			if absErr != nil {
				fmt.Fprintln(os.Stderr, "mg:", absErr)
				os.Exit(1)
			}
			parent := filepath.Dir(absFile)
			m, err = ui.NewModel(parent)
			if err == nil {
				_ = config.RecordProject(parent)
				if openErr := m.OpenFileAtLine(absFile, line); openErr != nil {
					fmt.Fprintln(os.Stderr, "mg:", openErr)
					os.Exit(1)
				}
			}
		}
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, "mg:", err)
		os.Exit(1)
	}
	defer m.Close()
	final, err := tea.NewProgram(m).Run()
	if fm, ok := final.(ui.Model); ok {
		fm.Close()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "mg:", err)
		os.Exit(1)
	}
}
