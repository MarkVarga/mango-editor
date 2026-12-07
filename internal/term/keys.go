package term

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
)

// EncodeKey translates a Bubble Tea v2 KeyPressMsg into the standard xterm/VT
// byte sequence expected by interactive shells and TUI coding agents.
func EncodeKey(msg tea.KeyPressMsg) []byte {
	mod := msg.Mod
	hasCtrl := mod.Contains(tea.ModCtrl)
	hasAlt := mod.Contains(tea.ModAlt)
	hasShift := mod.Contains(tea.ModShift)

	// Special keys first.
	switch msg.Code {
	case tea.KeyEnter:
		if hasAlt {
			return []byte("\x1b\r")
		}
		return []byte("\r")
	case tea.KeyBackspace:
		if hasAlt {
			return []byte("\x1b\x7f")
		}
		return []byte("\x7f")
	case tea.KeyTab:
		if hasShift {
			return []byte("\x1b[Z")
		}
		return []byte("\t")
	case tea.KeyEscape:
		return []byte("\x1b")
	case tea.KeySpace:
		if hasCtrl {
			return []byte{0x00}
		}
		if hasAlt {
			return []byte("\x1b ")
		}
		return []byte(" ")
	case tea.KeyUp:
		return encodeCursorKey('A', hasShift, hasAlt, hasCtrl)
	case tea.KeyDown:
		return encodeCursorKey('B', hasShift, hasAlt, hasCtrl)
	case tea.KeyRight:
		return encodeCursorKey('C', hasShift, hasAlt, hasCtrl)
	case tea.KeyLeft:
		return encodeCursorKey('D', hasShift, hasAlt, hasCtrl)
	case tea.KeyHome:
		return encodeCursorKey('H', hasShift, hasAlt, hasCtrl)
	case tea.KeyEnd:
		return encodeCursorKey('F', hasShift, hasAlt, hasCtrl)
	case tea.KeyInsert:
		return encodeTildeKey(2, hasShift, hasAlt, hasCtrl)
	case tea.KeyDelete:
		return encodeTildeKey(3, hasShift, hasAlt, hasCtrl)
	case tea.KeyPgUp:
		return encodeTildeKey(5, hasShift, hasAlt, hasCtrl)
	case tea.KeyPgDown:
		return encodeTildeKey(6, hasShift, hasAlt, hasCtrl)
	case tea.KeyF1:
		return []byte("\x1bOP")
	case tea.KeyF2:
		return []byte("\x1bOQ")
	case tea.KeyF3:
		return []byte("\x1bOR")
	case tea.KeyF4:
		return []byte("\x1bOS")
	case tea.KeyF5:
		return []byte("\x1b[15~")
	case tea.KeyF6:
		return []byte("\x1b[17~")
	case tea.KeyF7:
		return []byte("\x1b[18~")
	case tea.KeyF8:
		return []byte("\x1b[19~")
	case tea.KeyF9:
		return []byte("\x1b[20~")
	case tea.KeyF10:
		return []byte("\x1b[21~")
	case tea.KeyF11:
		return []byte("\x1b[23~")
	case tea.KeyF12:
		return []byte("\x1b[24~")
	}

	// Ctrl+letter / Ctrl+punctuation control codes.
	if hasCtrl {
		r := msg.Code
		if r >= 'A' && r <= 'Z' {
			r = r - 'A' + 'a'
		}
		var b byte
		switch {
		case r >= 'a' && r <= 'z':
			b = byte(r - 'a' + 1)
		case r == '[':
			b = 0x1b
		case r == '\\':
			b = 0x1c
		case r == ']':
			b = 0x1d
		case r == '^' || r == '6':
			b = 0x1e
		case r == '_' || r == '-':
			b = 0x1f
		case r == '@' || r == '2':
			b = 0x00
		default:
			return nil
		}
		if hasAlt {
			return []byte{0x1b, b}
		}
		return []byte{b}
	}

	// Printable text (including shifted/IME/UTF-8 runes).
	if msg.Text != "" {
		if hasAlt {
			return append([]byte{0x1b}, []byte(msg.Text)...)
		}
		return []byte(msg.Text)
	}

	// Alt+rune when Text is empty.
	if hasAlt && msg.Code > 0 && msg.Code < 0x110000 {
		return append([]byte{0x1b}, []byte(string(msg.Code))...)
	}

	return nil
}

func xtermModParam(shift, alt, ctrl bool) int {
	m := 1
	if shift {
		m += 1
	}
	if alt {
		m += 2
	}
	if ctrl {
		m += 4
	}
	return m
}

func encodeCursorKey(final byte, shift, alt, ctrl bool) []byte {
	m := xtermModParam(shift, alt, ctrl)
	if m == 1 {
		return []byte{'\x1b', '[', final}
	}
	return []byte(fmt.Sprintf("\x1b[1;%d%c", m, final))
}

func encodeTildeKey(code int, shift, alt, ctrl bool) []byte {
	m := xtermModParam(shift, alt, ctrl)
	if m == 1 {
		return []byte(fmt.Sprintf("\x1b[%d~", code))
	}
	return []byte(fmt.Sprintf("\x1b[%d;%d~", code, m))
}
