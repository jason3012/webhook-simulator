package tui

import (
	"context"
	"fmt"
	"io"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type model struct {
	width    int
	height   int
	missions []string
	cursor   int
	selected string
	noColor  bool
}

func (m model) Init() tea.Cmd { return nil }

func (m model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch message := message.(type) {
	case tea.KeyPressMsg:
		switch message.String() {
		case "q", "ctrl+c", "esc":
			return m, tea.Quit
		case "up", "k":
			m.cursor = max(0, m.cursor-1)
		case "down", "j":
			m.cursor = min(max(0, len(m.missions)-1), m.cursor+1)
		case "enter":
			if len(m.missions) > 0 {
				m.selected = m.missions[m.cursor]
				return m, tea.Quit
			}
		}
	case tea.WindowSizeMsg:
		m.width, m.height = message.Width, message.Height
	}
	return m, nil
}

func (m model) View() tea.View {
	title := "HOOKSHIFT"
	if !m.noColor {
		title = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12")).Render(title)
	}
	var body strings.Builder
	fmt.Fprintf(&body, "%s\n\nChoose a mission (%d/%d)\n", title, min(m.cursor+1, len(m.missions)), len(m.missions))
	visible := max(1, m.height-6)
	start := max(0, m.cursor-visible+1)
	for i := start; i < min(len(m.missions), start+visible); i++ {
		prefix := "  "
		if i == m.cursor {
			prefix = "> "
		}
		label := strings.ReplaceAll(m.missions[i], "-", " ")
		if m.width > 2 && len(label) > m.width-2 {
			label = label[:m.width-2]
		}
		fmt.Fprintf(&body, "%s%s\n", prefix, label)
	}
	body.WriteString("\nUp/Down  select   Enter  play   q  quit")
	view := tea.NewView(body.String())
	view.AltScreen = true
	return view
}

func Pick(ctx context.Context, input io.Reader, output io.Writer, missions []string, noColor bool) (string, error) {
	program := tea.NewProgram(model{missions: missions, noColor: noColor}, tea.WithContext(ctx), tea.WithInput(input), tea.WithOutput(output))
	final, err := program.Run()
	if err != nil {
		return "", err
	}
	return final.(model).selected, nil
}
