package ui

import (
	"errors"
	"strings"
	"testing"
)

func TestSelectClipboardCommandsByOS(t *testing.T) {
	noEnv := func(string) string { return "" }
	allBins := func(name string) (string, error) { return "/usr/bin/" + name, nil }
	noBins := func(string) (string, error) { return "", errors.New("not found") }

	// Windows and macOS defer to atotto/clipboard (native OS APIs).
	for _, goos := range []string{"windows", "darwin"} {
		if _, ok := selectClipboardWriteCmd(goos, "hello", noEnv, allBins, ""); ok {
			t.Fatalf("%s write should defer to native atotto/clipboard", goos)
		}
		if _, ok := selectClipboardReadCmd(goos, noEnv, allBins, ""); ok {
			t.Fatalf("%s read should defer to native atotto/clipboard", goos)
		}
	}

	// WSL (detected via WSL_DISTRO_NAME): ASCII uses clip.exe, Unicode uses powershell.exe, Read uses powershell.exe.
	wslEnv := func(k string) string {
		if k == "WSL_DISTRO_NAME" {
			return "Ubuntu"
		}
		return ""
	}
	wSpec, ok := selectClipboardWriteCmd("linux", "hello world", wslEnv, allBins, "")
	if !ok || !strings.HasSuffix(wSpec.name, "clip.exe") {
		t.Fatalf("WSL ASCII write = (%+v, %v), want clip.exe", wSpec, ok)
	}
	wUni, ok := selectClipboardWriteCmd("linux", "hello 🥭", wslEnv, allBins, "")
	if !ok || !strings.HasSuffix(wUni.name, "powershell.exe") {
		t.Fatalf("WSL Unicode write = (%+v, %v), want powershell.exe", wUni, ok)
	}
	rSpec, ok := selectClipboardReadCmd("linux", wslEnv, allBins, "")
	if !ok || !strings.HasSuffix(rSpec.name, "powershell.exe") {
		t.Fatalf("WSL read = (%+v, %v), want powershell.exe", rSpec, ok)
	}

	// WSL detected via /proc/version fallback.
	wProc, ok := selectClipboardWriteCmd("linux", "abc", noEnv, allBins, "Linux version 5.15.153.1-microsoft-standard-WSL2")
	if !ok || !strings.HasSuffix(wProc.name, "clip.exe") {
		t.Fatalf("WSL /proc/version write = (%+v, %v), want clip.exe", wProc, ok)
	}

	// Wayland Linux uses wl-copy / wl-paste.
	waylandEnv := func(k string) string {
		if k == "WAYLAND_DISPLAY" {
			return "wayland-0"
		}
		return ""
	}
	onlyWayland := func(name string) (string, error) {
		if name == "wl-copy" || name == "wl-paste" {
			return "/usr/bin/" + name, nil
		}
		return "", errors.New("not found")
	}
	wlW, ok := selectClipboardWriteCmd("linux", "hi", waylandEnv, onlyWayland, "")
	if !ok || !strings.HasSuffix(wlW.name, "wl-copy") {
		t.Fatalf("Wayland write = (%+v, %v), want wl-copy", wlW, ok)
	}
	wlR, ok := selectClipboardReadCmd("linux", waylandEnv, onlyWayland, "")
	if !ok || !strings.HasSuffix(wlR.name, "wl-paste") {
		t.Fatalf("Wayland read = (%+v, %v), want wl-paste", wlR, ok)
	}

	// Termux uses termux-clipboard-set / termux-clipboard-get.
	onlyTermux := func(name string) (string, error) {
		if strings.HasPrefix(name, "termux-clipboard-") {
			return "/data/data/com.termux/files/usr/bin/" + name, nil
		}
		return "", errors.New("not found")
	}
	tmW, ok := selectClipboardWriteCmd("linux", "hi", noEnv, onlyTermux, "")
	if !ok || !strings.HasSuffix(tmW.name, "termux-clipboard-set") {
		t.Fatalf("Termux write = (%+v, %v), want termux-clipboard-set", tmW, ok)
	}
	tmR, ok := selectClipboardReadCmd("linux", noEnv, onlyTermux, "")
	if !ok || !strings.HasSuffix(tmR.name, "termux-clipboard-get") {
		t.Fatalf("Termux read = (%+v, %v), want termux-clipboard-get", tmR, ok)
	}

	// Plain X11 Linux without special tools falls back to atotto/clipboard.
	if _, ok := selectClipboardWriteCmd("linux", "hi", noEnv, noBins, "Linux version 6.8.0-generic"); ok {
		t.Fatal("plain X11 linux should fall back to atotto/clipboard")
	}
}
