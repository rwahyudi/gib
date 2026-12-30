package ibcli

import (
	"fmt"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type bubbleTextInputModel struct {
	label    string
	input    textinput.Model
	done     bool
	canceled bool
}

func (g *Gum) bubbleInputAvailable() bool {
	return g.interactive()
}

func (g *Gum) bubbleTextInput(label, defaultValue string, secret bool) (string, bool, error) {
	program := tea.NewProgram(
		newBubbleTextInputModel(label, defaultValue, secret),
		tea.WithInput(g.in),
		tea.WithOutput(g.out),
	)
	result, err := program.Run()
	if err != nil {
		return "", false, err
	}
	model, ok := result.(bubbleTextInputModel)
	if !ok {
		return "", false, fmt.Errorf("unexpected Bubble Tea model %T", result)
	}
	return model.input.Value(), model.canceled, nil
}

func newBubbleTextInputModel(label, defaultValue string, secret bool) bubbleTextInputModel {
	input := textinput.New()
	input.Prompt = ""
	styles := input.Styles()
	styles.Focused.Text = configValueStyle
	styles.Focused.Placeholder = configEmptyValueStyle
	styles.Blurred.Text = configValueStyle
	styles.Blurred.Placeholder = configEmptyValueStyle
	input.SetStyles(styles)
	input.SetWidth(bubbleInputWidth(label))
	if defaultValue != "" && !secret {
		input.SetValue(defaultValue)
	}
	if secret {
		input.EchoMode = textinput.EchoPassword
		input.EchoCharacter = '*'
	}
	input.Focus()

	return bubbleTextInputModel{
		label: label,
		input: input,
	}
}

func (m bubbleTextInputModel) Init() tea.Cmd {
	return textinput.Blink
}

func (m bubbleTextInputModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.String() {
		case "enter":
			m.done = true
			return m, tea.Quit
		case "ctrl+c", "esc":
			m.canceled = true
			return m, tea.Quit
		}
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m bubbleTextInputModel) View() tea.View {
	if m.done || m.canceled {
		return tea.NewView("")
	}
	return tea.NewView(gumPromptIndent +
		gumPromptLabelStyle.Render(m.label+": ") +
		m.input.View() +
		"\n")
}

func bubbleInputWidth(label string) int {
	width := 72 - lipgloss.Width(gumPromptIndent+label+": ")
	if width < 24 {
		return 24
	}
	if width > 56 {
		return 56
	}
	return width
}

var _ tea.Model = bubbleTextInputModel{}
