package main

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/taigrr/bubbleterm"
)

type tickMsg struct{}

type model struct {
	terminal     *bubbleterm.Model
	mdRendered   string
	mdPath       string
	width        int
	height       int
	sidebarWidth int
	err          string
}

func initialModel(mdPath string) *model {
	return &model{
		mdPath:       mdPath,
		sidebarWidth: 50,
	}
}

func (m *model) Init() tea.Cmd {
	return nil
}

func (m *model) startTerminal() tea.Cmd {
	termWidth := m.width - m.sidebarWidth - 3
	termHeight := m.height - 2

	if termWidth < 20 {
		termWidth = 20
	}
	if termHeight < 5 {
		termHeight = 5
	}

	// Try claude first, fall back to bash
	claudePath, err := exec.LookPath("claude")
	var cmd *exec.Cmd
	if err == nil {
		cmd = exec.Command(claudePath)
	} else {
		cmd = exec.Command("bash")
		m.err = "claude not found, using bash"
	}
	cmd.Env = append(os.Environ(),
		fmt.Sprintf("COLUMNS=%d", termWidth),
		fmt.Sprintf("LINES=%d", termHeight),
	)

	terminal, err := bubbleterm.NewWithCommand(termWidth, termHeight, cmd)
	if err != nil {
		m.err = fmt.Sprintf("terminal error: %v", err)
		return nil
	}
	terminal.SetAutoPoll(false)
	terminal.Focus()
	m.terminal = terminal

	return terminal.Init()
}

func (m *model) loadMarkdown() {
	if m.mdPath == "" {
		m.mdRendered = "No file specified.\n\nUsage: diorama <file.md>"
		return
	}

	// Use glow for rendered markdown
	glowPath, err := exec.LookPath("glow")
	if err != nil {
		// glow not found, fall back to raw
		data, readErr := os.ReadFile(m.mdPath)
		if readErr != nil {
			m.mdRendered = fmt.Sprintf("Error: %v", readErr)
			return
		}
		m.mdRendered = string(data)
		return
	}

	width := fmt.Sprintf("%d", m.sidebarWidth-4)
	cmd := exec.Command(glowPath, "-w", width, "-s", "dark", m.mdPath)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	out, err := cmd.Output()
	if err != nil {
		// Fallback to raw file on glow error
		data, readErr := os.ReadFile(m.mdPath)
		if readErr != nil {
			m.mdRendered = fmt.Sprintf("Error: %v", readErr)
			return
		}
		m.mdRendered = string(data)
		m.err = fmt.Sprintf("glow error: %v", err)
		return
	}
	m.mdRendered = string(out)
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case tea.KeyMsg:
		// ctrl+\ is the only diorama-level quit key
		// Everything else goes to the embedded terminal
		if msg.String() == "ctrl+\\" {
			if m.terminal != nil {
				m.terminal.Close()
			}
			return m, tea.Quit
		}

		// Forward ALL keys to terminal (including ctrl+c)
		if m.terminal != nil {
			termModel, cmd := m.terminal.Update(msg)
			m.terminal = termModel.(*bubbleterm.Model)
			if cmd != nil {
				cmds = append(cmds, cmd)
			}
		}

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

		if m.terminal == nil {
			m.loadMarkdown()
			cmd := m.startTerminal()
			if cmd != nil {
				cmds = append(cmds, cmd)
			}
			cmds = append(cmds, tea.Tick(33*time.Millisecond, func(time.Time) tea.Msg {
				return tickMsg{}
			}))
		} else {
			termWidth := m.width - m.sidebarWidth - 3
			termHeight := m.height - 2
			if termWidth < 20 {
				termWidth = 20
			}
			if termHeight < 5 {
				termHeight = 5
			}
			cmd := m.terminal.Resize(termWidth, termHeight)
			if cmd != nil {
				cmds = append(cmds, cmd)
			}
			m.loadMarkdown()
		}

	case tickMsg:
		if m.terminal != nil {
			cmd := m.terminal.UpdateTerminal()
			if cmd != nil {
				cmds = append(cmds, cmd)
			}

			if m.terminal.GetEmulator().IsProcessExited() {
				m.terminal.Close()
				return m, tea.Quit
			}
		}
		cmds = append(cmds, tea.Tick(33*time.Millisecond, func(time.Time) tea.Msg {
			return tickMsg{}
		}))

	default:
		if m.terminal != nil {
			termModel, cmd := m.terminal.Update(msg)
			m.terminal = termModel.(*bubbleterm.Model)
			if cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
	}

	return m, tea.Batch(cmds...)
}

func (m *model) View() tea.View {
	if m.width == 0 || m.height == 0 {
		return tea.NewView("Starting...")
	}

	bodyHeight := m.height - 1 // 1 for status bar

	// Sidebar: rendered markdown (pass ANSI through without lipgloss processing)
	mdLines := strings.Split(m.mdRendered, "\n")
	if len(mdLines) > bodyHeight {
		mdLines = mdLines[:bodyHeight]
	}
	// Pad to full height
	for len(mdLines) < bodyHeight {
		mdLines = append(mdLines, "")
	}
	// Pad each line to sidebar width and add border
	var sidebarLines []string
	for _, line := range mdLines {
		// Truncate visible width (rough — doesn't account for ANSI)
		padded := fmt.Sprintf(" %-*s", m.sidebarWidth-2, line)
		sidebarLines = append(sidebarLines, padded+"│")
	}
	sidebar := strings.Join(sidebarLines, "\n")

	// Main pane: terminal
	var mainContent string
	if m.terminal != nil {
		mainContent = m.terminal.View().Content
	} else {
		mainContent = "Starting claude..."
	}

	mainLines := strings.Split(mainContent, "\n")
	if len(mainLines) > bodyHeight {
		mainLines = mainLines[:bodyHeight]
	}
	for len(mainLines) < bodyHeight {
		mainLines = append(mainLines, "")
	}
	mainPane := " " + strings.Join(mainLines, "\n ")

	// Manual horizontal join (line by line) to preserve ANSI codes
	sLines := strings.Split(sidebar, "\n")
	mLines := strings.Split(mainPane, "\n")
	var bodyLines []string
	for i := 0; i < bodyHeight; i++ {
		sl := ""
		ml := ""
		if i < len(sLines) {
			sl = sLines[i]
		}
		if i < len(mLines) {
			ml = mLines[i]
		}
		bodyLines = append(bodyLines, sl+ml)
	}
	body := strings.Join(bodyLines, "\n")

	// Status bar
	statusInfo := fmt.Sprintf(" diorama | %s | ctrl+\\ to quit", m.mdPath)
	if m.err != "" {
		statusInfo += " | " + m.err
	}
	status := lipgloss.NewStyle().
		Background(lipgloss.Color("#333")).
		Foreground(lipgloss.Color("#fff")).
		Width(m.width).
		Render(statusInfo)

	var v tea.View
	v.SetContent(body + "\n" + status)
	v.AltScreen = true
	return v
}

func main() {
	mdPath := ""
	if len(os.Args) > 1 {
		mdPath = os.Args[1]
	}

	p := tea.NewProgram(initialModel(mdPath))
	if _, err := p.Run(); err != nil {
		log.Fatal(err)
	}
}
