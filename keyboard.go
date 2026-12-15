package main

import (
	"fmt"
	"reflect"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// Bubble Tea v1 reports unrecognized CSI sequences as a private byte slice.
// Match the bytes directly so other terminal replies and pasted text stay inert.
func terminalKeys(_ tea.Model, msg tea.Msg) tea.Msg {
	switch msg.(type) {
	case tea.QuitMsg:
		fmt.Print(ansi.PopKittyKeyboard(1))
		return msg
	case tea.KeyMsg, tea.MouseMsg:
		return msg
	}
	raw := reflect.ValueOf(msg)
	if raw.Kind() != reflect.Slice || raw.Type().Elem().Kind() != reflect.Uint8 {
		return msg
	}
	switch string(raw.Bytes()) {
	case "\x1b[13;2u", "\x1b[27;2;13~":
		return tea.KeyMsg{Type: tea.KeyEnter, Alt: true}
	case "\x1b[27u", "\x1b[27;1u":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "\x1b[99;5u":
		return tea.KeyMsg{Type: tea.KeyCtrlC}
	case "\x1b[117;5u":
		return tea.KeyMsg{Type: tea.KeyCtrlU}
	}
	return msg
}
