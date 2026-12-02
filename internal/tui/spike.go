package tui

import (
	"fmt"
	"io"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type model struct {
	width  int
	height int
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch message := message.(type) {
	case tea.KeyPressMsg:
		if message.String() == "q" || message.String() == "ctrl+c" {
			return m, tea.Quit
		}
	case tea.WindowSizeMsg:
		m.width, m.height = message.Width, message.Height
	}
	return m, nil
}

func (m model) View() tea.View {
	title := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12")).Render("HOOKSHIFT")
	body := fmt.Sprintf("%s\n\nCompatibility spike\nSQLite + loopback HTTP + terminal UI\n\nterminal: %dx%d\n\nq / ctrl+c  quit", title, m.width, m.height)
	view := tea.NewView(body)
	view.AltScreen = true
	return view
}

func Run(input io.Reader, output io.Writer) error {
	program := tea.NewProgram(model{}, tea.WithInput(input), tea.WithOutput(output))
	_, err := program.Run()
	return err
}
