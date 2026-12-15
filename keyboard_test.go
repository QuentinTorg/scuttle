package main

import (
	"context"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestKeyboardSelection(t *testing.T) {
	m := testModel(t)
	press := func(msg tea.Msg) {
		next, _ := m.Update(terminalKeys(m, msg))
		m = next.(model)
	}
	key := func(s string) { press(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}) }
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	m.rows[2].Containers = []Container{{Status: "exited"}}
	rows := m.visible()
	press(enter)
	press(enter)
	if len(m.selected) != 0 || m.panel != "" {
		t.Fatal("Enter should toggle off without opening details")
	}
	press(enter)
	key("G")
	if m.focus != len(rows)-1 || m.top == 0 {
		t.Fatal("G did not reveal the last row")
	}
	type terminalSequence []byte
	press(terminalSequence("\x1b[13;2u"))
	assertRange(t, m, rows, 0, len(rows)-1, nil)
	key("g")
	key("g")
	if m.focus != 0 || m.top != 0 {
		t.Fatal("gg did not return to the top")
	}
	m.selected = map[string]bool{}
	key("j")
	press(enter)
	key("j")
	key("j")
	press(terminalSequence("\x1b[27;2;13~"))
	assertRange(t, m, rows, 1, 3, nil)
	key("j")
	key("V")
	assertRange(t, m, rows, 1, 4, nil)
	key("gg")
	if m.focus != 0 {
		t.Fatal("batched gg did not return to the top")
	}
}

type waitingInventory struct {
	Backend
	started chan struct{}
}

func (b waitingInventory) Load(ctx context.Context) (Snapshot, error) {
	close(b.started)
	<-ctx.Done()
	return Snapshot{}, ctx.Err()
}

func TestQuitCancelsLoadingOnly(t *testing.T) {
	b := waitingInventory{started: make(chan struct{})}
	m := newModel(b, false)
	defer m.cancelLoad()
	go m.loadCommand()()
	select {
	case <-b.started:
	case <-time.After(time.Second):
		t.Fatal("load never started")
	}
	q := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}}
	_, quit := m.Update(q)
	if quit == nil || m.loadContext.Err() != context.Canceled {
		t.Fatal("q failed to cancel the active read")
	}
	if _, ok := quit().(tea.QuitMsg); !ok {
		t.Fatal("q did not quit")
	}
	m.panel = "confirm"
	for _, key := range []tea.KeyMsg{q, {Type: tea.KeyCtrlC}} {
		next, cmd := m.Update(key)
		if cmd != nil || next.(model).panel != "confirm" {
			t.Fatal("quit interrupted a confirmed removal")
		}
	}
}

func TestHeaderKeyboardSort(t *testing.T) {
	m := testModel(t)
	press := func(key tea.KeyMsg) {
		next, _ := m.Update(key)
		m = next.(model)
	}
	letter := func(r rune) { press(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}) }
	first := m.visible()[0].Key
	press(tea.KeyMsg{Type: tea.KeyEnter})
	letter('k')
	if m.headerField != "Age" {
		t.Fatal("expected focus on the current sort column")
	}
	letter('h')
	press(tea.KeyMsg{Type: tea.KeyRight})
	letter('l')
	if m.headerField != "Size" || m.sorts[0].Field != "Age" {
		t.Fatal("moving header focus should not sort")
	}
	press(tea.KeyMsg{Type: tea.KeyEnter})
	if m.sorts[0] != (sortKey{Field: "Size"}) || !m.selected[first] || len(m.selected) != 1 {
		t.Fatal("sorting changed selection or used the wrong column")
	}
	press(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.sorts[0].Desc {
		t.Fatal("second Enter should reverse the sort")
	}
	letter('j')
	if m.headerField != "" || m.focus != 0 {
		t.Fatal("j should return to the first row")
	}
	m.columnWidths = []int{160, 25, 12, 7, 10, 13, 14}
	press(tea.KeyMsg{Type: tea.KeyUp})
	if m.headerField != "Size" || m.left == 0 {
		t.Fatal("keyboard focus did not reveal the offscreen sort header")
	}
	press(tea.KeyMsg{Type: tea.KeyEsc})
	if m.headerField != "" || len(m.selected) != 1 {
		t.Fatal("Esc should leave the header without changing selection")
	}
}
