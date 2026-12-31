package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/MarkVarga/mango-editor/internal/buffer"
	"github.com/MarkVarga/mango-editor/internal/lsp"
	"github.com/MarkVarga/mango-editor/internal/lsp/lsptest"
)

const sigSrc = "package a\n\nfunc main() {\n\tadd\n}\n"

func sigModel(t *testing.T, mode string) (Model, string, tea.Cmd) {
	t.Helper()
	t.Setenv(lsptest.SigEnvVar, mode)
	t.Setenv(lsptest.CompletionEnvVar, "null")
	return defModel(t, "one", map[string]string{"a.go": sigSrc})
}

func hasSig(m Model) bool { return m.sig != nil }

func typeTextAct(s string) func(Model) (Model, tea.Cmd) {
	return func(m Model) (Model, tea.Cmd) {
		var cmds []tea.Cmd
		for _, r := range s {
			next, c := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
			m = next.(Model)
			cmds = append(cmds, c)
		}
		return m, tea.Batch(cmds...)
	}
}

func TestSigTriggerOnOpenParenAndCommaAdvancesParam(t *testing.T) {
	m, _, cmd := sigModel(t, "one")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: func(m Model) (Model, tea.Cmd) {
			// Move to end of "\tadd" on line 3.
			m.cur.Line, m.cur.Col = 3, 4
			return typeTextAct("(")(m)
		}},
		step{when: hasSig},
	)
	if m.sig.help.ActiveParameter != 0 {
		t.Fatalf("activeParameter = %d, want 0", m.sig.help.ActiveParameter)
	}
	if v := viewText(m); !strings.Contains(v, "add(a int, b string) bool") || !strings.Contains(v, "adds a and b") {
		t.Fatalf("view missing signature help:\n%s", v)
	}

	// Typing "1," updates activeParameter to 1.
	m = pumpScript(t, m, nil,
		step{when: func(Model) bool { return true }, act: typeTextAct("1,")},
		step{when: func(m Model) bool { return m.sig != nil && m.sig.help.ActiveParameter == 1 }},
	)

	// Typing ")" closes signature help.
	next, _ := m.Update(tea.KeyPressMsg{Code: ')', Text: ")"})
	m = next.(Model)
	if m.sig != nil {
		t.Fatalf("expected signature help to close on ')'")
	}
}

func TestSigManualChordAndEscCloses(t *testing.T) {
	m, _, cmd := sigModel(t, "one")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "l", "s")},
		step{when: hasSig},
	)
	next, _ := m.Update(key("esc"))
	m = next.(Model)
	if m.sig != nil {
		t.Fatalf("expected Esc to close signature help")
	}
}

func TestSigDirectKeybindsOnDemand(t *testing.T) {
	m, _, cmd := sigModel(t, "one")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+p")},
		step{when: hasSig},
	)
	if v := viewText(m); !strings.Contains(v, "add(a int, b string) bool") {
		t.Fatalf("ctrl+p: view missing signature help:\n%s", v)
	}
}

func TestSigOverloadsCycleWithAltUpDown(t *testing.T) {
	m, _, cmd := sigModel(t, "overloads")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "l", "s")},
		step{when: hasSig},
	)
	if m.sig.active != 0 || !strings.Contains(viewText(m), "1/2") {
		t.Fatalf("initial active=%d view:\n%s", m.sig.active, viewText(m))
	}
	next, _ := m.Update(key("alt+down"))
	m = next.(Model)
	if m.sig.active != 1 || !strings.Contains(viewText(m), "2/2") || !strings.Contains(viewText(m), "loud bool") {
		t.Fatalf("after alt+down: active=%d view:\n%s", m.sig.active, viewText(m))
	}
	next, _ = m.Update(key("alt+up"))
	m = next.(Model)
	if m.sig.active != 0 {
		t.Fatalf("after alt+up: active=%d, want 0", m.sig.active)
	}
}

func TestSigOffsetParameterHighlight(t *testing.T) {
	m, _, cmd := sigModel(t, "offsets")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "l", "s")},
		step{when: hasSig},
	)
	if v := viewText(m); !strings.Contains(v, "fn(x int, y int)") {
		t.Fatalf("view missing offset signature:\n%s", v)
	}
}

func TestSigUnsupportedServer(t *testing.T) {
	m, _, cmd := sigModel(t, "none")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "l", "s")},
	)
	if m.sig != nil || !strings.Contains(m.status, "does not offer it") {
		t.Fatalf("sig=%v status=%q", m.sig, m.status)
	}
}

func TestSigClosesOnLineChange(t *testing.T) {
	m, _, cmd := sigModel(t, "one")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "l", "s")},
		step{when: hasSig},
	)
	next, _ := m.Update(key("down"))
	m = next.(Model)
	if m.sig != nil {
		t.Fatalf("expected signature help to close when moving to another line")
	}
}

func TestSigNarrowTerminalNoOverflow(t *testing.T) {
	m, _, cmd := sigModel(t, "overloads")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: pressAct("ctrl+k", "l", "s")},
		step{when: hasSig},
	)
	for _, w := range []int{10, 20, 40, 80} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: 10})
		m = next.(Model)
		out := m.render()
		wantW := m.treeWidth() + 1 + m.editorWidth()
		for _, line := range strings.Split(out, "\n") {
			if ansi.StringWidth(line) > wantW {
				t.Fatalf("width=%d: line overflowed (%d > %d cells): %q", w, ansi.StringWidth(line), wantW, line)
			}
		}
	}
}

func TestSigLabelMultilineOffsetsHighlightExactParam(t *testing.T) {
	raw := "  func fetch(\n\turl string,\n\tretries int,\n) error"
	// Compute exact UTF-16 offsets of "retries int" in raw.
	target := "retries int"
	idx := strings.Index(raw, target)
	start := lsp.RuneColToUTF16([]rune(raw), len([]rune(raw[:idx])))
	end := lsp.RuneColToUTF16([]rune(raw), len([]rune(raw[:idx+len(target)])))

	sig := lsp.SignatureInfo{
		Label: raw,
		Parameters: []lsp.ParameterInfo{
			{HasOffsets: true, Start: 0, End: 1},
			{HasOffsets: true, Start: start, End: end},
		},
	}
	label, s, e := sigLabelSpan(sig, 1)
	if s < 0 || e <= s || string([]rune(label)[s:e]) != target {
		t.Fatalf("sigLabelSpan = (%q, %d, %d), want highlight %q", label, s, e, target)
	}
}

func TestSigLabelStringParamMatchesSequentially(t *testing.T) {
	// Short parameter names that also appear inside the function name must highlight
	// inside the parameter list, not inside "func create".
	sig := lsp.SignatureInfo{
		Label: "func create(c int, e int)",
		Parameters: []lsp.ParameterInfo{
			{Label: "c"},
			{Label: "e"},
		},
	}
	label, s0, e0 := sigLabelSpan(sig, 0)
	if paren := strings.Index(label, "("); s0 <= paren || string([]rune(label)[s0:e0]) != "c" {
		t.Fatalf("param 0 span = (%d,%d) in %q, want inside parens", s0, e0, label)
	}
	_, s1, e1 := sigLabelSpan(sig, 1)
	if s1 <= e0 || string([]rune(label)[s1:e1]) != "e" {
		t.Fatalf("param 1 span = (%d,%d) after param 0 (%d,%d) in %q", s1, e1, s0, e0, label)
	}

	// Duplicate parameter labels must highlight the N-th occurrence, not always the first.
	dupSig := lsp.SignatureInfo{
		Label: "fn(int, int, int)",
		Parameters: []lsp.ParameterInfo{
			{Label: "int"},
			{Label: "int"},
			{Label: "int"},
		},
	}
	_, d0s, d0e := sigLabelSpan(dupSig, 0)
	_, d1s, d1e := sigLabelSpan(dupSig, 1)
	_, d2s, d2e := sigLabelSpan(dupSig, 2)
	if !(d0s < d0e && d0e < d1s && d1s < d1e && d1e < d2s && d2s < d2e) {
		t.Fatalf("duplicate param spans not strictly increasing: (%d,%d) (%d,%d) (%d,%d)", d0s, d0e, d1s, d1e, d2s, d2e)
	}
}

func TestSigLongSignatureWrapsAndHighlightsLateParam(t *testing.T) {
	sig := lsp.SignatureInfo{
		Label: "sendRequest(endpoint string, headers map[string]string, payload []byte, timeoutSeconds int, retryPolicy RetryPolicy) error",
		Parameters: []lsp.ParameterInfo{
			{Label: "endpoint string"},
			{Label: "headers map[string]string"},
			{Label: "payload []byte"},
			{Label: "timeoutSeconds int"},
			{Label: "retryPolicy RetryPolicy"},
		},
	}
	box := &signatureBox{
		help: lsp.SignatureHelp{
			Signatures:      []lsp.SignatureInfo{sig},
			ActiveSignature: 0,
			ActiveParameter: 4,
		},
	}
	lines := box.lines(80)
	if len(lines) < 4 { // top border + at least 2 wrapped signature lines + bottom border
		t.Fatalf("expected long signature to wrap across multiple lines, got %d lines:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	joinedPlain := ansi.Strip(strings.Join(lines, "\n"))
	if !strings.Contains(joinedPlain, "retryPolicy RetryPolicy") {
		t.Fatalf("5th parameter truncated off:\n%s", joinedPlain)
	}
	// Verify wrapSigHighlight highlights the 5th parameter cleanly, and boxFill
	// preserves bold+underline styling on the wrapped 2nd line.
	label, hs, he := sigLabelSpan(sig, 4)
	wrapped := wrapSigHighlight(label, hs, he, 72)
	wantHL := sigActiveParamStyle.Render("retryPolicy RetryPolicy")
	if !strings.Contains(strings.Join(wrapped, "\n"), wantHL) {
		t.Fatalf("5th parameter not highlighted in wrapped lines:\n%q", strings.Join(wrapped, "\n"))
	}
	joinedRaw := strings.Join(lines, "\n")
	if !strings.Contains(joinedRaw, "\x1b[1;4;") {
		t.Fatalf("expected bold+underline ANSI escape for active parameter in box:\n%q", joinedRaw)
	}
}

func TestSigStaysOpenAcrossMultilineCallAndNestedCloseParen(t *testing.T) {
	multiSrc := "package a\nfunc main() {\n\touter(\n\t\ta,\n\t\tinner(b)\n\t)\n}\n"
	m, _ := newTestModel(t, map[string]string{"a.go": multiSrc})
	m, _ = openViaTree(t, m, "a.go")

	// Inside multi-line outer(...): lines 3 and 4 are inside an open call.
	if !insideOpenCall(m.buf, buffer.Pos{Line: 3, Col: 3}) {
		t.Fatal("expected line 3 inside multiline outer() to be insideOpenCall")
	}
	// Right after inner(b) on line 4 (col 10): still inside outer(...).
	if !insideOpenCall(m.buf, buffer.Pos{Line: 4, Col: 10}) {
		t.Fatal("expected position after nested inner(b) to remain inside outer()")
	}
	// Right after closing ')' of outer on line 5 (col 2): no longer inside call.
	if insideOpenCall(m.buf, buffer.Pos{Line: 5, Col: 2}) {
		t.Fatal("expected position after outer's closing ')' to be outside call")
	}
	// Top-level line 0: not inside any call.
	if insideOpenCall(m.buf, buffer.Pos{Line: 0, Col: 5}) {
		t.Fatal("expected line 0 to be outside call")
	}
}

func TestSigDebouncesContentEditsAndRetriggersOnCommaImmediately(t *testing.T) {
	m, _, cmd := sigModel(t, "one")
	m = pumpScript(t, m, cmd,
		step{when: ready, act: func(m Model) (Model, tea.Cmd) {
			m.cur.Line, m.cur.Col = 3, 4
			return typeTextAct("(")(m)
		}},
		step{when: hasSig},
	)

	// Typing ordinary characters inside an argument should schedule sigDebounceMsg
	// rather than firing an immediate synchronous LSP request per character.
	next, c := m.Update(tea.KeyPressMsg{Code: '1', Text: "1"})
	m = next.(Model)
	if c == nil {
		t.Fatal("expected command after typing argument char")
	}
	// Typing ',' immediately fires signatureHelp and advances activeParameter to 1.
	m = pumpScript(t, m, c,
		step{when: func(Model) bool { return true }, act: typeTextAct(",")},
		step{when: func(m Model) bool { return m.sig != nil && m.sig.help.ActiveParameter == 1 }},
	)
}

func TestSigManualCtrlPCachesAndPreemptsBackgroundLSP(t *testing.T) {
	m, _, cmd := sigModel(t, "one")
	m = pumpScript(t, m, cmd, step{when: ready})

	// Simulate an in-flight background inlay hint request on the active tab.
	inlayCancelled := false
	m.tab.inlayPending = true
	m.tab.inlayVersion = m.buf.Version
	m.lsp.reqCancels["inlay:"+m.tab.bufKey] = func() { inlayCancelled = true }

	// First manual Ctrl+P preempts background inlay hints and sets immediate sigWaiting feedback.
	next, reqCmd := m.Update(key("ctrl+p"))
	m = next.(Model)
	if !inlayCancelled || m.tab.inlayPending {
		t.Fatalf("expected manual Ctrl+P to cancel competing inlay hint request: cancelled=%v pending=%v", inlayCancelled, m.tab.inlayPending)
	}
	if m.status != sigWaiting {
		t.Fatalf("status = %q, want %q while waiting for LSP", m.status, sigWaiting)
	}
	m = pumpScript(t, m, reqCmd, step{when: hasSig})
	if m.status != "" {
		t.Fatalf("expected sigWaiting cleared on reply, got %q", m.status)
	}

	// Dismiss with Esc, then press Ctrl+P again at the same version & cursor:
	// must reopen IMMEDIATELY from cache (0ms, no LSP command returned)!
	next, _ = m.Update(key("esc"))
	m = next.(Model)
	if m.sig != nil {
		t.Fatal("expected Esc to close signature help")
	}
	next, cachedCmd := m.Update(key("ctrl+p"))
	m = next.(Model)
	if m.sig == nil {
		t.Fatal("expected instant cached signature help on repeated Ctrl+P")
	}
	if cachedCmd != nil {
		t.Fatal("expected nil LSP cmd on cache hit")
	}
}
