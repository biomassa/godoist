package tui

import (
	"charm.land/bubbles/v2/textarea"
	"charm.land/lipgloss/v2"
)

// The text inputs have a steady cursor. A blinking cursor sends a message two times a
// second, and each message draws the screen again, which uses CPU for nothing.

// areaStyles returns the textarea styles of the theme with a steady cursor.
func areaStyles() textarea.Styles {
	s := textarea.DefaultStyles(darkTheme)
	s.Cursor.Blink = false
	s.Focused.Selection = selectionStyle(lipgloss.NewStyle()) // as in the editors
	s.Blurred.Selection = s.Focused.Selection
	return s
}
