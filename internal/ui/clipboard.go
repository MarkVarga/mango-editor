package ui

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	atclip "github.com/atotto/clipboard"
)

const clipboardCmdTimeout = 2 * time.Second

type clipCmdSpec struct {
	name string
	args []string
}

func isWSLEnv(goos string, getenv func(string) string, procVersion string) bool {
	if goos != "linux" {
		return false
	}
	if getenv("WSL_DISTRO_NAME") != "" || getenv("WSL_INTEROP") != "" {
		return true
	}
	v := strings.ToLower(procVersion)
	return strings.Contains(v, "microsoft") || strings.Contains(v, "wsl")
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// selectClipboardWriteCmd chooses a platform-specific external clipboard writer
// on Linux environments where atotto/clipboard (X11-only xclip/xsel) fails:
// WSL (clip.exe / powershell.exe), Wayland (wl-copy), and Termux.
func selectClipboardWriteCmd(goos, text string, getenv func(string) string, lookPath func(string) (string, error), procVersion string) (clipCmdSpec, bool) {
	if goos != "linux" {
		return clipCmdSpec{}, false
	}
	if isWSLEnv(goos, getenv, procVersion) {
		if !isASCII(text) {
			if p, err := lookPath("powershell.exe"); err == nil {
				return clipCmdSpec{
					name: p,
					args: []string{"-NoProfile", "-NonInteractive", "-Command", "[Console]::InputEncoding = [System.Text.Encoding]::UTF8; [Console]::In.ReadToEnd() | Set-Clipboard"},
				}, true
			}
		}
		if p, err := lookPath("clip.exe"); err == nil {
			return clipCmdSpec{name: p}, true
		}
		if p, err := lookPath("powershell.exe"); err == nil {
			return clipCmdSpec{
				name: p,
				args: []string{"-NoProfile", "-NonInteractive", "-Command", "[Console]::InputEncoding = [System.Text.Encoding]::UTF8; [Console]::In.ReadToEnd() | Set-Clipboard"},
			}, true
		}
	}
	if getenv("WAYLAND_DISPLAY") != "" {
		if p, err := lookPath("wl-copy"); err == nil {
			return clipCmdSpec{name: p}, true
		}
	}
	if p, err := lookPath("termux-clipboard-set"); err == nil {
		return clipCmdSpec{name: p}, true
	}
	return clipCmdSpec{}, false
}

// selectClipboardReadCmd chooses a platform-specific external clipboard reader
// on Linux environments where atotto/clipboard (X11-only xclip/xsel) fails.
func selectClipboardReadCmd(goos string, getenv func(string) string, lookPath func(string) (string, error), procVersion string) (clipCmdSpec, bool) {
	if goos != "linux" {
		return clipCmdSpec{}, false
	}
	if isWSLEnv(goos, getenv, procVersion) {
		if p, err := lookPath("powershell.exe"); err == nil {
			return clipCmdSpec{
				name: p,
				args: []string{"-NoProfile", "-NonInteractive", "-Command", "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; Get-Clipboard -Raw"},
			}, true
		}
	}
	if getenv("WAYLAND_DISPLAY") != "" {
		if p, err := lookPath("wl-paste"); err == nil {
			return clipCmdSpec{name: p, args: []string{"--no-newline"}}, true
		}
	}
	if p, err := lookPath("termux-clipboard-get"); err == nil {
		return clipCmdSpec{name: p}, true
	}
	return clipCmdSpec{}, false
}

func readProcVersion() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	b, err := os.ReadFile("/proc/version")
	if err != nil {
		return ""
	}
	return string(b)
}

func runClipWrite(spec clipCmdSpec, s string) error {
	ctx, cancel := context.WithTimeout(context.Background(), clipboardCmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, spec.name, spec.args...)
	cmd.Stdin = strings.NewReader(s)
	return cmd.Run()
}

func runClipRead(spec clipCmdSpec) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), clipboardCmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, spec.name, spec.args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", err
	}
	text := strings.ReplaceAll(out.String(), "\r\n", "\n")
	// PowerShell Get-Clipboard -Raw appends a trailing newline from Write-Output.
	if strings.Contains(strings.ToLower(spec.name), "powershell") {
		text = strings.TrimSuffix(text, "\n")
	}
	return text, nil
}

func writeSystemClipboard(s string) error {
	if spec, ok := selectClipboardWriteCmd(runtime.GOOS, s, os.Getenv, exec.LookPath, readProcVersion()); ok {
		if err := runClipWrite(spec, s); err == nil {
			return nil
		}
	}
	return atclip.WriteAll(s)
}

func readSystemClipboard() (string, error) {
	if spec, ok := selectClipboardReadCmd(runtime.GOOS, os.Getenv, exec.LookPath, readProcVersion()); ok {
		if text, err := runClipRead(spec); err == nil {
			return text, nil
		}
	}
	return atclip.ReadAll()
}
