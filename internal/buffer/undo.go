package buffer

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Edit kinds decide which consecutive edits share one undo step.
type editKind int

const (
	kindType editKind = iota
	kindNewline
	kindBackspace
	kindDelete
	kindAtomic
)

// op is one recorded edit: at position at, del was removed and ins inserted.
// before/after are the cursor positions around it.
type op struct {
	at            Pos
	del, ins      string
	before, after Pos
}

// group is one undo step.
type group struct {
	kind editKind
	ops  []op
}

// history is embedded in Buffer.
type history struct {
	groups []group
	pos    int  // groups[:pos] are applied; groups[pos:] can be redone
	saved  int  // pos at the last load/save; -1 when that state is gone
	broken bool // the next edit starts a new group
	atomic int  // >0 while inside Atomic
}

// BreakUndoGroup makes the next edit start a new undo step. The editor calls
// it when the cursor moves without editing.
func (b *Buffer) BreakUndoGroup() { b.hist.broken = true }

// Atomic runs fn and records every edit it makes as a single undo step
// (paste, delete word).
func (b *Buffer) Atomic(fn func()) {
	b.hist.broken = true
	b.hist.atomic++
	defer func() {
		b.hist.atomic--
		b.hist.broken = true
	}()
	fn()
}

const maxUndoGroups = 2000

func (b *Buffer) record(kind editKind, o op) {
	h := &b.hist
	if h.saved > h.pos {
		h.saved = -1 // the saved state was undone and is about to be overwritten
	}
	h.groups = h.groups[:h.pos]
	if h.atomic > 0 {
		kind = kindAtomic
	}
	if b.canMerge(kind, o) {
		last := &h.groups[len(h.groups)-1]
		last.ops = append(last.ops, o)
	} else {
		h.groups = append(h.groups, group{kind: kind, ops: []op{o}})
		if len(h.groups) > maxUndoGroups {
			drop := len(h.groups) - maxUndoGroups
			h.groups = append([]group(nil), h.groups[drop:]...)
			if h.saved >= 0 {
				h.saved -= drop
				if h.saved < 0 {
					h.saved = -1
				}
			}
		}
	}
	h.pos = len(h.groups)
	h.broken = false
	b.changed()
}

func (b *Buffer) canMerge(kind editKind, o op) bool {
	h := &b.hist
	if h.broken || h.pos == 0 || h.pos <= h.saved || kind == kindNewline {
		return false
	}
	last := h.groups[h.pos-1]
	if last.kind != kind {
		return false
	}
	if kind == kindAtomic {
		return true
	}
	prev := last.ops[len(last.ops)-1]
	if o.before != prev.after {
		return false // not contiguous
	}
	if kind == kindType { // a word that starts after a space is a new step
		p, _ := utf8.DecodeLastRuneInString(prev.ins)
		r, _ := utf8.DecodeRuneInString(o.ins)
		if unicode.IsSpace(p) && !unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

// Undo reverts the last undo step and returns where the cursor goes.
func (b *Buffer) Undo() (Pos, bool) {
	h := &b.hist
	if h.pos == 0 {
		return Pos{}, false
	}
	g := h.groups[h.pos-1]
	for i := len(g.ops) - 1; i >= 0; i-- {
		o := g.ops[i]
		b.rawDelete(o.at, endOf(o.at, o.ins))
		b.rawInsert(o.at, o.del)
	}
	h.pos--
	h.broken = true
	b.changed()
	return g.ops[0].before, true
}

// Redo re-applies the last undone step and returns where the cursor goes.
func (b *Buffer) Redo() (Pos, bool) {
	h := &b.hist
	if h.pos == len(h.groups) {
		return Pos{}, false
	}
	g := h.groups[h.pos]
	for _, o := range g.ops {
		b.rawDelete(o.at, endOf(o.at, o.del))
		b.rawInsert(o.at, o.ins)
	}
	h.pos++
	h.broken = true
	b.changed()
	return g.ops[len(g.ops)-1].after, true
}

// changed bumps the version, commits pending incremental deltas, and recomputes
// Dirty from the history position.
func (b *Buffer) changed() {
	b.Version++
	b.Dirty = b.hist.pos != b.hist.saved
	if len(b.pendingChanges) > 0 {
		for i := range b.pendingChanges {
			b.pendingChanges[i].Version = b.Version
		}
		b.changes = append(b.changes, b.pendingChanges...)
		b.pendingChanges = nil
		if len(b.changes) > maxChangeLog {
			target := len(b.changes) - maxChangeLog
			cut := target
			for cut < len(b.changes) && b.changes[cut].Version == b.changes[cut-1].Version {
				cut++
			}
			if cut >= len(b.changes) {
				b.changesBaseVer = b.Version
				b.changes = nil
			} else {
				b.changesBaseVer = b.changes[cut-1].Version
				b.changes = append([]Change(nil), b.changes[cut:]...)
			}
		}
	}
}

// markSaved records the current state as the one on disk.
func (b *Buffer) markSaved() {
	b.hist.saved = b.hist.pos
	b.hist.broken = true
	b.Dirty = false
}

// endOf is the position after text s inserted at p.
func endOf(p Pos, s string) Pos {
	n := strings.Count(s, "\n")
	if n == 0 {
		return Pos{p.Line, p.Col + utf8.RuneCountInString(s)}
	}
	return Pos{p.Line + n, utf8.RuneCountInString(s[strings.LastIndex(s, "\n")+1:])}
}
