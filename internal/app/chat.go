package app

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/azdash/internal/render"
	"github.com/neilpeterson/azdash/internal/theme"
)

// Chat is the agent panel (internal/app/chat implements it). The app owns
// focus and layout; the panel owns its conversation.
type Chat interface {
	Init() tea.Cmd
	IsOpen() bool
	Focused() bool
	// Open shows the panel and focuses it; Close hides it.
	Open()
	Close()
	Focus(on bool)
	// Key handles a key while focused (esc stops a running turn, else closes).
	Key(k tea.KeyMsg) tea.Cmd
	// Update handles the panel's own messages; false = not the chat's.
	Update(msg tea.Msg) (tea.Cmd, bool)
	Draw(c *render.Canvas, r render.Rect, t theme.Theme)
	Animating() bool
	// Scroll moves the transcript (mouse wheel over the panel).
	Scroll(d int)
}
