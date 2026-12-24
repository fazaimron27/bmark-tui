package tui

import (
	"errors"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/fazaimron27/bmark-tui/internal/errs"
	"github.com/fazaimron27/bmark-tui/internal/errtext"
	"github.com/fazaimron27/bmark-tui/internal/model"
	"github.com/fazaimron27/bmark-tui/internal/sanitize"
)

type formKind int

const (
	formAdd formKind = iota
	formEdit
)

type formState struct {
	kind         formKind
	oldAlias     string
	inputs       [3]textinput.Model
	focus        int
	fieldErrors  map[string]string
	banner       string
	submitting   bool
	reqID        uint64
	returnScreen screen
	notFound     bool
}

var formFields = [3]string{"short_alias", "original_url", "tags"}

func newFormInput(placeholder string, width int) textinput.Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = placeholder
	ti.CharLimit = 0
	if width < 1 {
		width = 1
	}
	ti.SetWidth(width)
	return ti
}

func (m *Model) openAddForm() {
	width := formInputWidth(m.bodyWidth())
	form := &formState{
		kind:         formAdd,
		returnScreen: m.screen,
		fieldErrors:  make(map[string]string),
	}
	form.inputs[0] = newFormInput("short_alias", width)
	form.inputs[1] = newFormInput("https://example.com", width)
	form.inputs[2] = newFormInput("tag1, tag2 (optional)", width)
	form.inputs[0].Focus()
	m.form = form
	m.overlay = overlayForm
}

func (m *Model) openEditForm() {
	link := m.currentLink()
	if link == nil {
		return
	}
	width := formInputWidth(m.bodyWidth())
	form := &formState{
		kind:         formEdit,
		oldAlias:     link.ShortAlias,
		returnScreen: m.screen,
		fieldErrors:  make(map[string]string),
	}
	form.inputs[0] = newFormInput("short_alias", width)
	form.inputs[1] = newFormInput("https://example.com", width)
	form.inputs[2] = newFormInput("tag1, tag2 (optional)", width)
	form.inputs[0].SetValue(link.ShortAlias)
	form.inputs[1].SetValue(link.OriginalURL)
	form.inputs[2].SetValue(link.Tags)
	form.inputs[0].Focus()
	m.form = form
	m.overlay = overlayForm
}

func (m *Model) closeForm() {
	returnScreen := screenList
	if m.form != nil {
		returnScreen = m.form.returnScreen
	}
	m.form = nil
	m.overlay = overlayNone
	m.screen = returnScreen
}

func (m *Model) focusFormField(index int) tea.Cmd {
	if m.form == nil {
		return nil
	}
	index = (index%3 + 3) % 3
	m.form.inputs[m.form.focus].Blur()
	m.form.focus = index
	m.form.inputs[index].Focus()
	return m.form.inputs[index].Focus()
}

func (m *Model) updateForm(msg tea.Msg) tea.Cmd {
	if m.form == nil {
		return nil
	}
	if keyMsg, ok := msg.(tea.KeyPressMsg); ok {
		// Esc may dismiss the form even while a save is in flight; any late
		// result is ignored because the form state is gone.
		if matchAction(keyMsg, actionFormCancel) {
			m.closeForm()
			return nil
		}
		if m.form.submitting {
			// Inputs and submit are disabled while a save is in flight;
			// ctrl+c is handled globally before overlay routing.
			return nil
		}
		switch {
		case matchAction(keyMsg, actionFormNext):
			return m.focusFormField(m.form.focus + 1)
		case matchAction(keyMsg, actionFormPrev):
			return m.focusFormField(m.form.focus - 1)
		case matchAction(keyMsg, actionFormSubmit):
			return m.submitForm()
		}
	} else if m.form.submitting {
		return nil
	}

	switch msg.(type) {
	case tea.KeyPressMsg, tea.PasteMsg:
		var cmd tea.Cmd
		m.form.inputs[m.form.focus], cmd = m.form.inputs[m.form.focus].Update(msg)
		return cmd
	default:
		return nil
	}
}

func (m *Model) submitForm() tea.Cmd {
	if m.form == nil || m.form.submitting {
		return nil
	}
	form := m.form
	form.submitting = true
	form.banner = ""
	form.fieldErrors = make(map[string]string)
	form.notFound = false
	form.reqID = m.nextReqID()
	params := saveParams{
		shortAlias:  form.inputs[0].Value(),
		originalURL: form.inputs[1].Value(),
		tags:        model.Normalize(form.inputs[2].Value()),
	}
	return tea.Batch(m.saveLinkCmd(form.reqID, form.kind, form.oldAlias, params), m.spinner.Tick)
}

func (m *Model) handleSaveResult(msg saveResultMsg) tea.Cmd {
	if m.form == nil || m.overlay != overlayForm || msg.reqID != m.form.reqID || !m.form.submitting {
		return nil
	}
	form := m.form
	form.submitting = false

	if msg.err == nil {
		oldAlias := form.oldAlias
		kind := form.kind
		returnScreen := form.returnScreen
		m.form = nil
		m.overlay = overlayNone
		m.screen = returnScreen
		m.clearErrorBanner()
		var toast string
		if kind == formAdd {
			toast = errtext.SaveSuccess(msg.link.ShortAlias, msg.link.OriginalURL)
		} else {
			toast = errtext.UpdateSuccess(oldAlias, msg.link.ShortAlias, msg.link.OriginalURL)
		}
		m.replaceLinkInMemory(msg.link, oldAlias)
		return tea.Batch(
			m.showToast(toast),
			m.refreshAllCmd(msg.link.ShortAlias, 0),
		)
	}

	var validationErr *model.ValidationError
	if errors.As(msg.err, &validationErr) {
		form.fieldErrors = make(map[string]string)
		firstFocus := -1
		for _, fieldErr := range validationErr.Errors {
			if existing, ok := form.fieldErrors[fieldErr.Field]; ok {
				form.fieldErrors[fieldErr.Field] = existing + ", " + fieldErr.Message
			} else {
				form.fieldErrors[fieldErr.Field] = fieldErr.Message
			}
			if firstFocus == -1 {
				for i, field := range formFields {
					if field == fieldErr.Field {
						firstFocus = i
						break
					}
				}
			}
		}
		form.banner = validationErr.Error()
		if firstFocus >= 0 && firstFocus != form.focus {
			return m.focusFormField(firstFocus)
		}
		return nil
	}

	if errors.Is(msg.err, errs.ErrNotFound) {
		form.notFound = true
		form.returnScreen = screenList
		form.banner = errtext.NotFound(form.oldAlias)
		return m.refreshPreservingSelectionCmd()
	}

	if form.kind == formAdd {
		form.banner = errtext.SaveError(msg.err)
	} else {
		form.banner = errtext.UpdateError(msg.err)
	}
	return nil
}

// replaceLinkInMemory applies a freshly saved link immediately so detail and
// list views do not briefly show stale values while the refresh is in flight.
func (m *Model) replaceLinkInMemory(link model.Link, oldAlias string) {
	for i := range m.links {
		if m.links[i].ID == link.ID || (oldAlias != "" && m.links[i].ShortAlias == oldAlias) {
			m.links[i] = link
			m.selected = i
			return
		}
	}
}

func formInputWidth(width int) int {
	w := modalCardWidth(width) - 6
	if w < 10 {
		w = 10
	}
	return w
}

func (m *Model) resizeFormInputs() {
	if m.form == nil {
		return
	}
	width := formInputWidth(m.bodyWidth())
	for i := range m.form.inputs {
		m.form.inputs[i].SetWidth(width)
	}
}

func (m *Model) renderInput(ti textinput.Model) string {
	if m.theme.plain {
		value := ti.Value()
		if value == "" && ti.Placeholder != "" {
			value = ti.Placeholder
		}
		return ti.Prompt + sanitize.Line(value)
	}
	return ti.View()
}

func (m *Model) formLines(width, height int) []string {
	form := m.form
	if form == nil {
		return nil
	}
	innerW := cardInnerWidth(width)
	lines := make([]string, 0, 18)
	if form.kind == formEdit {
		lines = append(lines, m.theme.mutedText(truncateDisplay("Editing "+sanitize.Line(form.oldAlias), innerW)))
	}
	labels := []string{"short_alias", "original_url", "tags"}
	for i, label := range labels {
		focused := i == form.focus
		marker := "  "
		if focused {
			marker = "> "
		}
		labelLine := marker + label
		if m.theme.plain && focused {
			labelLine = "> " + label + " (focused)"
		}
		labelLine = truncateDisplay(labelLine, innerW)
		if focused {
			labelLine = m.theme.accentText(labelLine)
		} else {
			labelLine = m.theme.mutedText(labelLine)
		}
		lines = append(lines, labelLine)
		lines = append(lines, m.cardInputLine(m.renderInput(form.inputs[i]), innerW))
		if errMsg := form.fieldErrors[formFields[i]]; errMsg != "" {
			lines = append(lines, m.theme.errorText(truncateDisplay("  error: "+sanitize.Line(errMsg), innerW)))
		}
	}
	if form.banner != "" {
		lines = append(lines, "")
		for _, line := range wrapWords("Error: "+sanitize.Line(form.banner), innerW) {
			lines = append(lines, m.theme.errorText(line))
		}
		if form.notFound {
			lines = append(lines, truncateDisplay("Press esc to return to the list.", innerW))
		}
	}
	if form.submitting {
		lines = append(lines, "", m.spinner.View()+" Saving...")
	}
	title := "Add bookmark"
	if form.kind == formEdit {
		title = "Edit bookmark"
	}
	return m.renderCard(width, height, title, lines)
}
