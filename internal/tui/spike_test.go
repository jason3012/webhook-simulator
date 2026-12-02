package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestModelTracksResizeAndUsesAlternateScreen(t *testing.T) {
	updated, command := (model{}).Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if command != nil {
		t.Fatal("resize should not return a command")
	}
	resized := updated.(model)
	if resized.width != 100 || resized.height != 30 {
		t.Fatalf("size = %dx%d", resized.width, resized.height)
	}
	view := resized.View()
	if !view.AltScreen {
		t.Fatal("view must request the alternate screen")
	}
}

func TestModelQuitsOnControlC(t *testing.T) {
	message := tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	_, command := (model{}).Update(message)
	if command == nil {
		t.Fatal("ctrl+c should return a quit command")
	}
	if got := command(); got != tea.Quit() {
		t.Fatalf("command returned %T, want quit", got)
	}
}
