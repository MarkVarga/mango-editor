package lsp

// RuneColToUTF16 converts a rune column on line to UTF-16 code units.
func RuneColToUTF16(line []rune, col int) int {
	u := 0
	for i := 0; i < col && i < len(line); i++ {
		u += utf16Len(line[i])
	}
	return u
}

// UTF16ToRuneCol converts UTF-16 code units on line to a rune column, clamped to the line.
func UTF16ToRuneCol(line []rune, u int) int {
	n := 0
	for i, r := range line {
		if n >= u {
			return i
		}
		n += utf16Len(r)
	}
	return len(line)
}

func utf16Len(r rune) int {
	if r >= 0x10000 {
		return 2
	}
	return 1
}
