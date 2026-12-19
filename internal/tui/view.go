package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"mob/internal/project"
)

var (
	titleStyle    = lipgloss.NewStyle().Bold(true)
	selectedStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12"))
	dimStyle      = lipgloss.NewStyle().Faint(true)
	paneStyle     = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1)
)

// View implements tea.Model.
func (m *Model) View() string {
	var body string
	switch m.mode {
	case modeChat:
		body = m.viewChat()
	case modeLog:
		body = m.viewLog()
	default:
		body = m.viewBrowse()
	}
	return body + "\n" + m.viewFooter()
}

func (m *Model) viewBrowse() string {
	leftW := max(30, m.width*2/5) - 4
	rightW := max(40, m.width-leftW-8)

	var tree strings.Builder
	tree.WriteString(titleStyle.Render("Bots") + "\n")
	for i, p := range m.bots {
		depth := strings.Count(p, "/")
		label := strings.Repeat("  ", depth) + p
		if i == m.sel {
			label = selectedStyle.Render("> " + label)
		} else {
			label = "  " + label
		}
		tree.WriteString(label + "\n")
	}
	left := paneStyle.Width(leftW).Render(strings.TrimRight(tree.String(), "\n"))
	right := paneStyle.Width(rightW).Render(m.viewDetails())
	return lipgloss.JoinHorizontal(lipgloss.Top, left, right)
}

func (m *Model) viewDetails() string {
	r := m.details.Resolution
	if r.Bot == "" {
		return dimStyle.Render("no bot selected")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", titleStyle.Render(r.Bot))
	fmt.Fprintf(&b, "provider: %s  model: %s  global: %t\n", orDash(r.Provider), orDash(r.Model), r.InheritGlobal)

	b.WriteString("\n" + titleStyle.Render("Context") + "\n")
	for _, l := range r.Context {
		fmt.Fprintf(&b, "  %s\n", l.Source)
	}
	b.WriteString("\n" + titleStyle.Render("Skills") + "\n")
	for _, s := range r.Skills {
		fmt.Fprintf(&b, "  %s %s\n", s.Name, dimStyle.Render("("+string(s.Source)+")"))
	}
	if len(r.MCP) > 0 {
		b.WriteString("\n" + titleStyle.Render("MCP") + "\n")
		for _, s := range r.MCP {
			fmt.Fprintf(&b, "  %s\n", s.Name)
		}
	}
	if p := m.details.Project; p != nil {
		b.WriteString("\n" + viewTeam(*p))
	}
	if m.armOut != "" {
		b.WriteString("\n" + titleStyle.Render("herdr-flow") + "\n" + m.armOut + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// viewTeam renders the project's herdr-flow team: one worker plus gates.
func viewTeam(p project.Project) string {
	entry := project.FlowEntry(p)
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n", titleStyle.Render("Team (herdr-flow)"))
	for i, role := range p.Workers {
		kind, agent := "gate  ", entry.Gates[role]
		if i == 0 {
			kind, agent = "worker", entry.Worker
		}
		fmt.Fprintf(&b, "  %-5s → %s %s\n", role, kind, agent)
	}
	fmt.Fprintf(&b, "  repo: %s (%s, base %s)\n", p.Repo, p.Kind, p.BaseBranch)
	b.WriteString(dimStyle.Render("  [a] arm (dry-run first)") + "\n")
	return b.String()
}

func (m *Model) viewChat() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n\n", titleStyle.Render("Chat · "+m.selected()), dimStyle.Render("(esc to go back)"))
	for _, l := range m.transcript {
		fmt.Fprintf(&b, "%s %s\n", titleStyle.Render(l.who+":"), l.text)
	}
	if m.pending {
		b.WriteString(dimStyle.Render("thinking…") + "\n")
	}
	b.WriteString("\n" + m.input.View())
	return b.String()
}

func (m *Model) viewLog() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s\n\n", titleStyle.Render("Log · "+m.selected()), dimStyle.Render("(esc to go back)"))
	if len(m.logs) == 0 {
		b.WriteString(dimStyle.Render("no messages yet") + "\n")
	}
	for _, e := range m.logs {
		fmt.Fprintf(&b, "%s  %-9s %s -> %s  %s\n", e.Time.Format("01-02 15:04"), e.Status, e.From, e.To, e.Payload)
	}
	return b.String()
}

func (m *Model) viewFooter() string {
	help := "↑/↓ move · enter chat · l log · a arm · q quit"
	switch m.mode {
	case modeChat:
		help = "enter send · esc back · ctrl+c quit"
	case modeLog:
		help = "esc back"
	case modeConfirmArm:
		help = "y arm · any other key cancel"
	}
	if m.status != "" {
		return m.status + "\n" + dimStyle.Render(help)
	}
	return dimStyle.Render(help)
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
