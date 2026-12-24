package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Context groups used by the help overlay and footer.
const (
	groupGlobal   = "Global"
	groupList     = "List"
	groupDetail   = "Detail"
	groupForms    = "Forms"
	groupModals   = "Modals"
	groupSync     = "Sync/Purge"
	groupImport   = "Import/Export"
	groupTransfer = "Backup/Export"
)

// Action identifiers let Update, footer hints, and the help overlay all read
// from this single key table.
const (
	actionHelp          = "global.help"
	actionQuit          = "global.quit"
	actionBack          = "global.esc"
	actionUp            = "list.up"
	actionDown          = "list.down"
	actionFirst         = "list.first"
	actionLast          = "list.last"
	actionOpenDetail    = "list.open_detail"
	actionDetailBack    = "detail.back"
	actionOpen          = "list.open"
	actionOpenIncognito = "list.open_incognito"
	actionCopy          = "list.copy"
	actionAdd           = "list.add"
	actionEdit          = "list.edit"
	actionDelete        = "list.delete"
	actionSearch        = "list.search"
	actionPrefix        = "list.prefix"
	actionTag           = "list.tag"
	actionFocusViews    = "list.focus_views"
	actionFocusList     = "list.focus_list"
	actionSort          = "list.sort"
	actionClearFilters  = "list.clear_filters"
	actionRefresh       = "list.refresh"
	actionSync          = "list.sync"
	actionPurge         = "list.purge"
	actionBackup        = "list.backup"
	actionExport        = "list.export"
	actionImport        = "list.import"
	actionUpgrade       = "list.upgrade"
	actionFormNext      = "form.next"
	actionFormPrev      = "form.prev"
	actionFormSubmit    = "form.submit"
	actionFormCancel    = "form.cancel"
	actionConfirmYes    = "confirm.yes"
	actionConfirmNo     = "confirm.no"
	actionConfirmForce  = "confirm.force"
	actionPickerUp      = "picker.up"
	actionPickerDown    = "picker.down"
	actionPickerPgUp    = "picker.pgup"
	actionPickerPgDown  = "picker.pgdown"
	actionPickerSelect  = "picker.select"
	actionPickerClose   = "picker.close"
	actionDryRun        = "sync.dry_run"
	actionRun           = "sync.run"
	actionCancelClose   = "sync.cancel_close"
	actionImportMode    = "import.mode"
	actionImportConfirm = "import.confirm"
	actionTransferRun   = "transfer.run"
	actionTransferClose = "transfer.close"
)

type keyBinding struct {
	Action      string
	Keys        []string
	Help        string
	Group       string
	FooterLabel string
}

// keyBindings is the single source of truth for keyboard handling, footer
// hints, and the help overlay.
var keyBindings = []keyBinding{
	{Action: actionHelp, Keys: []string{"?"}, Help: "Toggle help overlay", Group: groupGlobal},
	{Action: actionQuit, Keys: []string{"q"}, Help: "Quit from list/detail; close read-only modal; cancel confirm; types in inputs", Group: groupGlobal, FooterLabel: "quit"},
	{Action: actionQuit, Keys: []string{"ctrl+c"}, Help: "Cancel in-flight work and quit", Group: groupGlobal, FooterLabel: "quit"},
	{Action: actionBack, Keys: []string{"esc"}, Help: "Back/cancel/close overlay; on list clears active filters if any", Group: groupGlobal, FooterLabel: "back/cancel"},

	{Action: actionUp, Keys: []string{"k", "up"}, Help: "Move selection up", Group: groupList, FooterLabel: "up"},
	{Action: actionDown, Keys: []string{"j", "down"}, Help: "Move selection down", Group: groupList, FooterLabel: "down"},
	{Action: actionFirst, Keys: []string{"g", "home"}, Help: "Jump to first row or view", Group: groupList},
	{Action: actionLast, Keys: []string{"G", "end"}, Help: "Jump to last row or view", Group: groupList},
	{Action: actionOpenDetail, Keys: []string{"enter"}, Help: "Open detail view", Group: groupList, FooterLabel: "detail"},
	{Action: actionOpen, Keys: []string{"o"}, Help: "Open in browser (normal)", Group: groupList, FooterLabel: "open"},
	{Action: actionOpenIncognito, Keys: []string{"O"}, Help: "Open in browser (incognito)", Group: groupList},
	{Action: actionCopy, Keys: []string{"y"}, Help: "Copy URL to clipboard", Group: groupList, FooterLabel: "copy"},
	{Action: actionAdd, Keys: []string{"a"}, Help: "Add bookmark", Group: groupList, FooterLabel: "add"},
	{Action: actionEdit, Keys: []string{"e"}, Help: "Edit bookmark", Group: groupList, FooterLabel: "edit"},
	{Action: actionDelete, Keys: []string{"d", "delete"}, Help: "Delete bookmark (soft; f toggles force)", Group: groupList, FooterLabel: "del"},
	{Action: actionSearch, Keys: []string{"/"}, Help: "Search input (debounced live filter)", Group: groupList, FooterLabel: "search"},
	{Action: actionPrefix, Keys: []string{"p"}, Help: "Prefix filter input", Group: groupList},
	{Action: actionTag, Keys: []string{"f"}, Help: "Focus Views sidebar (wide) or open tag picker (narrow)", Group: groupList},
	{Action: actionFocusViews, Keys: []string{"h", "left"}, Help: "Focus Views sidebar on wide terminals", Group: groupList},
	{Action: actionFocusList, Keys: []string{"l", "right", "tab"}, Help: "Return focus to bookmark list from Views", Group: groupList},
	{Action: actionSort, Keys: []string{"s"}, Help: "Cycle sort: alias -> visits -> recent -> created", Group: groupList},
	{Action: actionClearFilters, Keys: []string{"c"}, Help: "Clear search/prefix/view filters", Group: groupList},
	{Action: actionRefresh, Keys: []string{"r"}, Help: "Refresh links and tags", Group: groupList},
	{Action: actionSync, Keys: []string{"S"}, Help: "Sync modal", Group: groupList, FooterLabel: "sync"},
	{Action: actionPurge, Keys: []string{"P"}, Help: "Purge modal", Group: groupList},
	{Action: actionBackup, Keys: []string{"b"}, Help: "Backup modal", Group: groupList},
	{Action: actionExport, Keys: []string{"x"}, Help: "Export modal", Group: groupList},
	{Action: actionImport, Keys: []string{"i"}, Help: "Import wizard", Group: groupList},
	{Action: actionUpgrade, Keys: []string{"u"}, Help: "Check for updates and upgrade bmark-tui", Group: groupList},

	{Action: actionUp, Keys: []string{"k", "up"}, Help: "Previous bookmark", Group: groupDetail, FooterLabel: "prev"},
	{Action: actionDown, Keys: []string{"j", "down"}, Help: "Next bookmark", Group: groupDetail, FooterLabel: "next"},
	{Action: actionDetailBack, Keys: []string{"esc", "backspace", "h", "left"}, Help: "Back to list at same selection", Group: groupDetail, FooterLabel: "back"},
	{Action: actionOpen, Keys: []string{"o"}, Help: "Open in browser (normal)", Group: groupDetail, FooterLabel: "open"},
	{Action: actionOpenIncognito, Keys: []string{"O"}, Help: "Open in browser (incognito)", Group: groupDetail},
	{Action: actionCopy, Keys: []string{"y"}, Help: "Copy URL to clipboard", Group: groupDetail, FooterLabel: "copy"},
	{Action: actionEdit, Keys: []string{"e"}, Help: "Edit bookmark", Group: groupDetail, FooterLabel: "edit"},
	{Action: actionDelete, Keys: []string{"d", "delete"}, Help: "Delete bookmark (soft; f toggles force)", Group: groupDetail, FooterLabel: "delete"},

	{Action: actionFormNext, Keys: []string{"tab"}, Help: "Next field", Group: groupForms, FooterLabel: "next"},
	{Action: actionFormPrev, Keys: []string{"shift+tab"}, Help: "Previous field", Group: groupForms},
	{Action: actionFormSubmit, Keys: []string{"enter", "ctrl+s"}, Help: "Submit form", Group: groupForms, FooterLabel: "submit"},
	{Action: actionFormCancel, Keys: []string{"esc"}, Help: "Cancel and discard changes", Group: groupForms, FooterLabel: "cancel"},

	{Action: actionConfirmYes, Keys: []string{"enter", "y"}, Help: "Confirm current delete mode", Group: groupModals, FooterLabel: "confirm"},
	{Action: actionConfirmForce, Keys: []string{"f"}, Help: "Toggle force delete", Group: groupModals, FooterLabel: "force"},
	{Action: actionConfirmNo, Keys: []string{"n", "esc", "q"}, Help: "Cancel delete", Group: groupModals, FooterLabel: "cancel"},
	{Action: actionPickerUp, Keys: []string{"k", "up"}, Help: "Move picker/Views selection up", Group: groupModals},
	{Action: actionPickerDown, Keys: []string{"j", "down"}, Help: "Move picker/Views selection down", Group: groupModals},
	{Action: actionPickerPgUp, Keys: []string{"pgup"}, Help: "Scroll up", Group: groupModals},
	{Action: actionPickerPgDown, Keys: []string{"pgdown"}, Help: "Scroll down", Group: groupModals},
	{Action: actionPickerSelect, Keys: []string{"enter"}, Help: "Select picker item", Group: groupModals, FooterLabel: "select"},
	{Action: actionPickerClose, Keys: []string{"esc"}, Help: "Close picker/help", Group: groupModals, FooterLabel: "close"},
	{Action: actionHelp, Keys: []string{"?"}, Help: "Close help overlay", Group: groupModals},

	{Action: actionDryRun, Keys: []string{"d"}, Help: "Toggle dry-run before running", Group: groupSync, FooterLabel: "dry-run"},
	{Action: actionRun, Keys: []string{"enter"}, Help: "Run sync/purge/upgrade (purge requires explicit confirmation)", Group: groupSync, FooterLabel: "run"},
	{Action: actionCancelClose, Keys: []string{"esc"}, Help: "Cancel running operation or close when done", Group: groupSync, FooterLabel: "cancel/close"},

	{Action: actionImportMode, Keys: []string{"m"}, Help: "Toggle import mode skip/upsert (reloads preview)", Group: groupImport, FooterLabel: "mode"},
	{Action: actionImportConfirm, Keys: []string{"enter"}, Help: "Load preview / confirm real import", Group: groupImport, FooterLabel: "preview/import"},
	{Action: actionPickerUp, Keys: []string{"k", "up"}, Help: "Scroll preview up", Group: groupImport},
	{Action: actionPickerDown, Keys: []string{"j", "down"}, Help: "Scroll preview down", Group: groupImport},
	{Action: actionPickerPgUp, Keys: []string{"pgup"}, Help: "Page preview up", Group: groupImport},
	{Action: actionPickerPgDown, Keys: []string{"pgdown"}, Help: "Page preview down", Group: groupImport},

	{Action: actionTransferRun, Keys: []string{"enter"}, Help: "Create backup / export links", Group: groupTransfer, FooterLabel: "submit"},
	{Action: actionTransferClose, Keys: []string{"esc"}, Help: "Cancel/close backup or export modal", Group: groupTransfer, FooterLabel: "cancel/close"},
}

func keysForAction(action string) []string {
	var keys []string
	for _, binding := range keyBindings {
		if binding.Action == action {
			keys = append(keys, binding.Keys...)
		}
	}
	return keys
}

// isKey reports whether msg matches want using Bubble Tea v2's canonical key
// string representation.
func isKey(msg tea.KeyPressMsg, want string) bool {
	return msg.String() == want
}

// matchAction reports whether msg matches any key bound to action.
func matchAction(msg tea.KeyPressMsg, action string) bool {
	for _, want := range keysForAction(action) {
		if isKey(msg, want) {
			return true
		}
	}
	return false
}

// footerHint is one resolved key/label pair for the contextual hint bar.
type footerHint struct {
	Key   string
	Label string
}

// footerHintPartsFor resolves compact context-sensitive key hints from the
// same keyBindings table used for handling and help.
func footerHintPartsFor(actions ...string) []footerHint {
	parts := make([]footerHint, 0, len(actions))
	for _, action := range actions {
		for _, binding := range keyBindings {
			if binding.Action != action || len(binding.Keys) == 0 {
				continue
			}
			label := binding.FooterLabel
			if label == "" {
				label = binding.Help
			}
			parts = append(parts, footerHint{Key: binding.Keys[0], Label: label})
			break
		}
	}
	return parts
}

// footerHintsFor returns compact context-sensitive key hints for actions,
// resolved from the same keyBindings table used for handling and help.
func footerHintsFor(actions ...string) string {
	parts := footerHintPartsFor(actions...)
	plain := make([]string, len(parts))
	for i, part := range parts {
		plain[i] = part.Key + " " + part.Label
	}
	return strings.Join(plain, " · ")
}
