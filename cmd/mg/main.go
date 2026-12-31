// Command mg is the Mango terminal code editor:
//
//	mg              open the Welcome Screen (recent projects & files)
//	mg <dir>        open a folder
//	mg <file>[:ln]  open a file (optionally jumping to 1-based line ln)
//	mg --version    print version and exit
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/MarkVarga/mango-editor/internal/config"
	"github.com/MarkVarga/mango-editor/internal/mentor"
	"github.com/MarkVarga/mango-editor/internal/ui"
	"github.com/MarkVarga/mango-editor/internal/update"
)

// version is overridden at release build time via -ldflags "-X main.version=vX.Y.Z".
var version = "v0.14.2"

const usageText = `Mango Editor (mg) — terminal code editor

Usage:
  mg                  Open the Welcome Screen (recent projects & files)
  mg <dir>            Open a workspace folder
  mg <file>[:line]    Open a file directly (optionally at 1-based line)
  mg --config-path    Print path to config.json and exit
  mg --config-schema  Print JSON Schema of safe configurable options and exit
  mg --mentor-path    Print local Mentor guides directory for cwd (or [dir]) and exit
  mg --mentor-schema  Print JSON Schema for Mentor guide files and exit
  mg --install-mentor-skill [dir]
                      Install the mango-mentor skill for detected AI CLIs (or to [dir])
  mg --update         Check for a newer release and self-update mg in place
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
		case "--mentor-path":
			projectDir := ""
			if len(os.Args) > 2 {
				projectDir = os.Args[2]
			} else {
				cwd, cwdErr := os.Getwd()
				if cwdErr != nil {
					fmt.Fprintln(os.Stderr, "mg:", cwdErr)
					os.Exit(1)
				}
				projectDir = cwd
			}
			p, err := mentor.GuidesDir(projectDir)
			if err != nil {
				fmt.Fprintln(os.Stderr, "mg:", err)
				os.Exit(1)
			}
			fmt.Println(p)
			return
		case "--mentor-schema":
			fmt.Print(mentor.SchemaJSON())
			return
		case "--install-mentor-skill":
			customDir := ""
			if len(os.Args) > 2 {
				customDir = os.Args[2]
			}
			targets, installErr := mentor.InstallSkill(customDir)
			if installErr != nil {
				fmt.Fprintln(os.Stderr, "mg:", installErr)
				os.Exit(1)
			}
			for _, tgt := range targets {
				fmt.Printf("Installed mango-mentor skill (%s): %s\n", tgt.Agent, tgt.Path)
			}
			return
		case "--update":
			runCLIUpdate()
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
	m.SetVersion(version)
	defer m.Close()
	final, err := tea.NewProgram(m, tea.WithOutput(&csiSafeWriter{File: os.Stdout})).Run()
	if fm, ok := final.(ui.Model); ok {
		fm.Close()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "mg:", err)
		os.Exit(1)
	}
}

func runCLIUpdate() {
	ctx, cancel := context.WithTimeout(context.Background(), update.DownloadTimeout)
	defer cancel()
	rel, err := update.FetchLatest(ctx, update.LatestAPIURL())
	if err != nil {
		fmt.Fprintf(os.Stderr, "mg: update check failed: %v\n", err)
		os.Exit(1)
	}
	if !update.IsNewer(rel.TagName, version) {
		fmt.Printf("Mango Editor %s is already up to date.\n", version)
		return
	}
	fmt.Printf("Updating Mango Editor %s → %s...\n", version, rel.TagName)
	if err := update.ApplyUpdate(ctx, rel, ""); err != nil {
		fmt.Fprintf(os.Stderr, "mg: update failed: %v\n", err)
		os.Exit(1)
	}
	if st, stErr := config.LoadState(); stErr == nil {
		st.PendingNotesVer = rel.TagName
		st.PendingNotesBody = strings.TrimSpace(rel.Body)
		st.SkippedVersion = ""
		_ = config.SaveState(st)
	}
	fmt.Printf("Updated to %s! Launch mg to view the release notes.\n", rel.TagName)
}

const csiSafeChunkBytes = 3072

// csiSafeWriter embeds *os.File (preserving term.File / Fd() TTY detection) and
// chunks large terminal frames below the 4 KiB PTY / WSL ConPTY pipe buffer on
// safe boundaries so an ANSI escape sequence (e.g. \x1b[48;2;25;22;29m) or
// multi-byte UTF-8 rune is never split across a 4096-byte kernel pipe boundary.
type csiSafeWriter struct {
	*os.File
}

func (w *csiSafeWriter) Write(p []byte) (int, error) {
	return writeCSISafe(w.File, p, csiSafeChunkBytes)
}

func writeCSISafe(dst io.Writer, p []byte, maxChunk int) (int, error) {
	if len(p) <= maxChunk || maxChunk < 64 {
		return dst.Write(p)
	}
	total := 0
	for len(p) > 0 {
		if len(p) <= maxChunk {
			n, err := dst.Write(p)
			total += n
			return total, err
		}
		cut := safeCSISplitIndex(p, maxChunk)
		n, err := dst.Write(p[:cut])
		total += n
		if err != nil {
			return total, err
		}
		p = p[cut:]
	}
	return total, nil
}

// safeCSISplitIndex picks the largest index <= limit in p that does not split
// an ANSI escape sequence or a multi-byte UTF-8 rune.
func safeCSISplitIndex(p []byte, limit int) int {
	if limit >= len(p) {
		return len(p)
	}
	// Back up off any UTF-8 continuation bytes.
	cut := limit
	for cut > 0 && (p[cut]&0xC0) == 0x80 {
		cut--
	}
	// Scan backward up to 64 bytes for an ESC that begins an incomplete sequence.
	scanStart := max(0, cut-64)
	for i := cut - 1; i >= scanStart; i-- {
		if p[i] != 0x1b {
			continue
		}
		if !ansiSeqComplete(p[i:cut]) {
			if i > 0 {
				return i
			}
			// Single escape sequence starts at 0 and exceeds limit; extend to its end.
			for j := cut; j < len(p); j++ {
				if ansiSeqComplete(p[i : j+1]) {
					return j + 1
				}
			}
			return len(p)
		}
		break
	}
	if cut == 0 {
		return limit
	}
	return cut
}

// ansiSeqComplete reports whether seq (starting with 0x1b) ends with a valid
// escape sequence terminator.
func ansiSeqComplete(seq []byte) bool {
	if len(seq) < 2 || seq[0] != 0x1b {
		return true
	}
	switch seq[1] {
	case '[': // CSI: ESC [ params... final(0x40..0x7E)
		for i := 2; i < len(seq); i++ {
			if seq[i] >= 0x40 && seq[i] <= 0x7E {
				return true
			}
		}
		return false
	case ']', 'P', '^', '_': // OSC / DCS / PM / APC: terminated by BEL or ST (ESC \)
		for i := 2; i < len(seq); i++ {
			if seq[i] == 0x07 {
				return true
			}
			if seq[i] == '\\' && seq[i-1] == 0x1b {
				return true
			}
		}
		return false
	default:
		return len(seq) >= 2
	}
}
