package tui

import (
	"context"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"mob/internal/bus"
)

type mode int

const (
	modeBrowse mode = iota
	modeChat
	modeLog
	modeConfirmArm
)

type line struct{ who, text string }

type chatReplyMsg struct {
	answer string
	err    error
}

type armMsg struct {
	out    string
	err    error
	dryRun bool
}

// Model is the Bubbletea model. It is a pointer type: Update mutates it.
type Model struct {
	ctx     context.Context
	backend Backend

	bots    []string
	sel     int
	details Details
	status  string

	mode mode

	chat       Chat
	transcript []line
	input      textinput.Model
	pending    bool

	logs   []bus.Envelope
	armOut string

	width, height int
}

// New builds the UI and loads the bot list.
func New(ctx context.Context, b Backend) *Model {
	in := textinput.New()
	in.Placeholder = "message"
	in.Cursor.SetMode(cursor.CursorStatic)
	m := &Model{ctx: ctx, backend: b, input: in}
	bots, err := b.Bots()
	if err != nil {
		m.status = "error: " + err.Error()
		return m
	}
	m.bots = bots
	m.loadDetails()
	return m
}

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd { return nil }

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case chatReplyMsg:
		m.pending = false
		if msg.err != nil {
			m.transcript = append(m.transcript, line{"error", msg.err.Error()})
		} else {
			m.transcript = append(m.transcript, line{"bot", msg.answer})
		}
		return m, nil
	case armMsg:
		return m.onArm(msg), nil
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		switch m.mode {
		case modeChat:
			return m.updateChat(msg)
		case modeLog:
			if s := msg.String(); s == "esc" || s == "q" {
				m.mode = modeBrowse
			}
			return m, nil
		case modeConfirmArm:
			return m.updateConfirm(msg)
		default:
			return m.updateBrowse(msg)
		}
	}
	return m, nil
}

func (m *Model) updateBrowse(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "q":
		return m, tea.Quit
	case "up", "k":
		m.move(-1)
	case "down", "j":
		m.move(1)
	case "enter":
		m.openChat()
	case "l":
		m.openLog()
	case "a":
		if m.details.Project != nil {
			m.status = "planning (dry-run)…"
			return m, m.arm(true)
		}
		m.status = "not a project: use `mob project add` first"
	}
	return m, nil
}

func (m *Model) updateChat(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		m.mode = modeBrowse
		m.input.Blur()
		return m, nil
	case "enter":
		text := strings.TrimSpace(m.input.Value())
		if text == "" || m.pending {
			return m, nil
		}
		m.input.SetValue("")
		m.transcript = append(m.transcript, line{"you", text})
		m.pending = true
		chat, ctx := m.chat, m.ctx
		return m, func() tea.Msg {
			answer, err := chat.Send(ctx, text)
			return chatReplyMsg{answer: answer, err: err}
		}
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(k)
	return m, cmd
}

func (m *Model) updateConfirm(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.mode = modeBrowse
	if k.String() == "y" {
		m.status = "arming…"
		return m, m.arm(false)
	}
	m.armOut, m.status = "", "arm cancelled"
	return m, nil
}

func (m *Model) onArm(msg armMsg) *Model {
	if msg.err != nil {
		m.armOut, m.status = msg.out, "arm failed: "+msg.err.Error()
		return m
	}
	m.armOut = msg.out
	if msg.dryRun {
		m.mode = modeConfirmArm
		m.status = "press y to arm for real, any other key to cancel"
		return m
	}
	m.status = "armed"
	return m
}

func (m *Model) arm(dryRun bool) tea.Cmd {
	path, ctx, b := m.selected(), m.ctx, m.backend
	return func() tea.Msg {
		out, err := b.Arm(ctx, path, dryRun)
		return armMsg{out: out, err: err, dryRun: dryRun}
	}
}

func (m *Model) move(delta int) {
	if len(m.bots) == 0 {
		return
	}
	m.sel = (m.sel + delta + len(m.bots)) % len(m.bots)
	m.armOut = ""
	m.loadDetails()
}

func (m *Model) loadDetails() {
	d, err := m.backend.Details(m.selected())
	if err != nil {
		m.status = "error: " + err.Error()
		m.details = Details{}
		return
	}
	m.details, m.status = d, ""
}

func (m *Model) openChat() {
	if len(m.bots) == 0 {
		return
	}
	c, err := m.backend.NewChat(m.selected())
	if err != nil {
		m.status = "error: " + err.Error()
		return
	}
	m.chat, m.transcript, m.pending = c, nil, false
	m.input.Focus()
	m.mode = modeChat
}

func (m *Model) openLog() {
	if len(m.bots) == 0 {
		return
	}
	logs, err := m.backend.Log(m.selected())
	if err != nil {
		m.status = "error: " + err.Error()
		return
	}
	m.logs, m.mode = logs, modeLog
}

func (m *Model) selected() string {
	if len(m.bots) == 0 {
		return ""
	}
	return m.bots[m.sel]
}
