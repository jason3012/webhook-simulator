package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/jason3012/webhook-simulator/internal/scenario"
)

type BoardConfig struct {
	Title, Briefing, Action, Alternative string
	NoColor                              bool
	Execute                              func(context.Context, bool) (scenario.Verification, error)
	Observe                              func(context.Context, func(scenario.Verification) (bool, error)) (scenario.Verification, error)
}

type boardEvent struct {
	snapshot *scenario.Verification
	result   scenario.Verification
	err      error
}

type board struct {
	ctx                          context.Context
	config                       BoardConfig
	events                       chan boardEvent
	choice                       chan bool
	width, height, panel, offset int
	ready, running, finished     bool
	result                       scenario.Verification
	err                          error
}

func (b board) receive() tea.Cmd {
	return func() tea.Msg {
		select {
		case event := <-b.events:
			return event
		case <-b.ctx.Done():
			return boardEvent{err: b.ctx.Err()}
		}
	}
}

func (b board) Init() tea.Cmd {
	return b.receive()
}

func (b board) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		b.width, b.height = msg.Width, msg.Height
	case boardEvent:
		if msg.snapshot != nil {
			b.running, b.ready = false, true
			b.result = *msg.snapshot
			return b, b.receive()
		}
		b.running, b.finished = false, true
		b.result, b.err = msg.result, msg.err
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "esc", "ctrl+c":
			return b, tea.Quit
		case "tab":
			b.panel, b.offset = (b.panel+1)%3, 0
		case "up", "k":
			b.offset = max(0, b.offset-1)
		case "down", "j":
			b.offset = min(max(0, len(b.panels()[b.panel])-1), b.offset+1)
		case "enter", "1", "2":
			if b.finished {
				return b, tea.Quit
			}
			alternative := msg.String() == "2"
			if !b.ready || b.running || (alternative && b.config.Alternative == "") {
				break
			}
			b.ready, b.running = false, true
			b.choice <- alternative
		}
	}
	return b, nil
}

func (b board) panels() [3][]string {
	panels := [3][]string{{"Delivery queue"}, {"Worker attempts"}, {"Receiver log"}}
	for _, row := range b.result.Deliveries {
		panels[0] = append(panels[0], fmt.Sprintf("%s %s (%d)", row.DeliveryID, row.Status, row.Attempts))
	}
	for _, row := range b.result.Attempts {
		panels[1] = append(panels[1], fmt.Sprintf("t%d %s %s", row.Tick, row.Worker, row.Outcome))
	}
	for index, id := range b.result.Arrivals {
		panels[2] = append(panels[2], fmt.Sprintf("%d %s", index+1, id))
	}
	if b.finished && b.err == nil {
		panels[2] = append(panels[2], fmt.Sprintf("%d requests / %d shipments", b.result.Requests, b.result.Shipments))
	}
	for index := range panels {
		if len(panels[index]) == 1 {
			panels[index] = append(panels[index], "No entries yet")
		}
	}
	return panels
}

func (b board) View() tea.View {
	width := b.width
	if width <= 0 {
		width = 80
	}
	title := "HOOKSHIFT / " + b.config.Title
	if !b.config.NoColor {
		title = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12")).Render(title)
	}
	panels := b.panels()
	var body string
	if width >= 102 {
		var columns []string
		for index, lines := range panels {
			offset := 0
			if b.panel == index {
				offset = b.offset
			}
			columns = append(columns, boardColumn(lines, width/3-1, max(2, b.height-10), offset, true))
		}
		body = lipgloss.JoinHorizontal(lipgloss.Top, columns...)
	} else {
		body = boardColumn(panels[b.panel], width, max(2, b.height-10), b.offset, false)
	}
	briefing := b.config.Briefing
	if b.config.Title == "lost response" && b.ready {
		briefing = "Shipping disconnected before acknowledging the original delivery."
	}
	var action string
	switch {
	case b.err != nil:
		action = "Run failed. Enter to close."
	case b.finished:
		action = "PASS"
		if !b.result.Passed {
			action = "FAIL"
		}
		action += fmt.Sprintf(" / %d requests / %d shipments / Enter to close", b.result.Requests, b.result.Shipments)
	case b.running:
		action = "Working..."
	default:
		action = "[1/Enter] " + b.config.Action
		if b.config.Alternative != "" {
			action += "\n[2] " + b.config.Alternative
		}
	}
	view := tea.NewView(title + "\n" + briefing + "\n\n" + body + "\n\n" + action + "\nTab / arrows to inspect    q to quit")
	view.AltScreen = true
	return view
}

func boardColumn(lines []string, width, height, offset int, padded bool) string {
	offset = min(offset, len(lines)-1)
	visible := append([]string{lines[0]}, lines[1+offset:min(len(lines), offset+height)]...)
	for i, line := range visible {
		if len(line) > width {
			line = line[:width]
		}
		if padded {
			line += strings.Repeat(" ", width-len(line)+1)
		}
		visible[i] = line
	}
	return strings.Join(visible, "\n")
}

func Dashboard(ctx context.Context, input io.Reader, output io.Writer, config BoardConfig) (scenario.Verification, bool, error) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	defer func() {
		cancel()
		<-done
	}()
	b := board{ctx: ctx, config: config, ready: config.Observe == nil, running: config.Observe != nil,
		events: make(chan boardEvent, 2), choice: make(chan bool, 1)}
	go func() {
		defer close(done)
		var result scenario.Verification
		var err error
		if config.Observe != nil {
			result, err = config.Observe(ctx, func(snapshot scenario.Verification) (bool, error) {
				select {
				case b.events <- boardEvent{snapshot: &snapshot}:
				case <-ctx.Done():
					return false, ctx.Err()
				}
				select {
				case path := <-b.choice:
					return path, nil
				case <-ctx.Done():
					return false, ctx.Err()
				}
			})
		} else {
			select {
			case alternative := <-b.choice:
				result, err = config.Execute(ctx, alternative)
			case <-ctx.Done():
				return
			}
		}
		b.events <- boardEvent{result: result, err: err}
	}()
	final, err := tea.NewProgram(b, tea.WithContext(ctx), tea.WithInput(input), tea.WithOutput(output)).Run()
	if err != nil {
		if errors.Is(err, tea.ErrProgramKilled) && ctx.Err() != nil {
			return scenario.Verification{}, false, nil
		}
		return scenario.Verification{}, false, err
	}
	ended := final.(board)
	return ended.result, ended.finished, ended.err
}
