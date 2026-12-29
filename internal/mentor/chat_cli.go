package mentor

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/MarkVarga/mango-editor/internal/proc"
	"github.com/MarkVarga/mango-editor/internal/term"
)

type cliBackend struct {
	id        string
	name      string
	binary    string
	model     string
	customCmd string
}

func newCLIBackend(id, binary, model string) *cliBackend {
	names := map[string]string{
		"claude":   "Claude Code",
		"codex":    "Codex",
		"opencode": "OpenCode",
		"agy":      "Antigravity (agy)",
	}
	name := names[id]
	if name == "" {
		name = id
	}
	if model != "" {
		name += " · " + model
	}
	return &cliBackend{id: id, name: name, binary: binary, model: model}
}

func newCustomCLIBackend(command string) *cliBackend {
	return &cliBackend{
		id:        "custom",
		name:      "Custom CLI",
		customCmd: command,
	}
}

func (b *cliBackend) ID() string   { return b.id }
func (b *cliBackend) Name() string { return b.name }

func (b *cliBackend) buildCommand(prompt string) (binary string, args []string, stdinText string, err error) {
	if b.id == "custom" {
		parts := term.ParseCustomCommand(b.customCmd)
		if len(parts) == 0 {
			return "", nil, "", fmt.Errorf("empty custom mentor command")
		}
		return parts[0], parts[1:], prompt, nil
	}
	switch b.id {
	case "claude":
		args = []string{"-p", "--output-format", "text"}
		if b.model != "" {
			args = append(args, "--model", b.model)
		}
		return b.binary, args, prompt, nil
	case "codex":
		args = []string{"exec"}
		if b.model != "" {
			args = append(args, "--model", b.model)
		}
		args = append(args, "-")
		return b.binary, args, prompt, nil
	case "opencode":
		args = []string{"run"}
		if b.model != "" {
			args = append(args, "--model", b.model)
		}
		args = append(args, prompt)
		return b.binary, args, "", nil
	case "agy":
		args = []string{"--disable-slash-commands", "--output-format", "text"}
		if b.model != "" {
			args = append(args, "--model", b.model)
		}
		args = append(args, "--print="+prompt)
		return b.binary, args, "", nil
	default:
		return b.binary, nil, prompt, nil
	}
}

func (b *cliBackend) Stream(ctx context.Context, req ChatRequest, onDelta func(string)) (string, error) {
	prompt := BuildSingleTurnPrompt(req)
	binary, args, stdinText, err := b.buildCommand(prompt)
	if err != nil {
		return "", err
	}

	cmd := proc.CommandContext(ctx, binary, args...)
	if req.ProjectRoot != "" {
		cmd.Dir = req.ProjectRoot
	}
	if stdinText != "" {
		cmd.Stdin = strings.NewReader(stdinText)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr

	if err := cmd.Start(); err != nil {
		return "", err
	}

	var total bytes.Buffer
	var carry []byte
	buf := make([]byte, 512)
	for {
		n, rerr := stdout.Read(buf)
		if n > 0 {
			chunk := append(carry, buf[:n]...)
			carry = nil
			// Hold back any incomplete trailing UTF-8 sequence for the next read.
			cut := validUTF8PrefixLen(chunk)
			if cut < len(chunk) {
				carry = append([]byte(nil), chunk[cut:]...)
				chunk = chunk[:cut]
			}
			if len(chunk) > 0 {
				total.Write(chunk)
				if onDelta != nil {
					onDelta(string(chunk))
				}
			}
		}
		if rerr != nil {
			if rerr == io.EOF {
				break
			}
			_ = cmd.Wait()
			return "", rerr
		}
	}
	if len(carry) > 0 {
		total.Write(carry)
		if onDelta != nil {
			onDelta(string(carry))
		}
	}

	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if waitErr != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg == "" {
			errMsg = strings.TrimSpace(total.String())
		}
		if errMsg != "" {
			return "", fmt.Errorf("%s failed: %s", b.name, firstLine(errMsg))
		}
		return "", fmt.Errorf("%s failed: %w", b.name, waitErr)
	}
	if strings.TrimSpace(total.String()) == "" {
		return "", fmt.Errorf("%s returned an empty response", b.name)
	}
	return req.SessionID, nil
}

func validUTF8PrefixLen(p []byte) int {
	n := len(p)
	if n == 0 || utf8.Valid(p) {
		return n
	}
	// Back up at most 3 bytes off an incomplete trailing multi-byte rune.
	for back := 1; back <= 3 && back <= n; back++ {
		if utf8.Valid(p[:n-back]) {
			return n - back
		}
	}
	return n
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 160 {
		return s[:160] + "…"
	}
	return s
}
