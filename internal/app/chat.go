package app

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/neilpeterson/termetry/internal/render"
	"github.com/neilpeterson/termetry/internal/theme"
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
	// Step advances the fly-in and full-screen slides one animation tick.
	Step()
	// Visible is true while any of the panel is on screen (open or sliding out).
	Visible() bool
	// Place draws the panel over c at its slide position; side is where the
	// side panel rests. It returns the screen rect it covers.
	Place(c *render.Canvas, side render.Rect, t theme.Theme) render.Rect
	// Mouse handles the mouse over the panel (or a drag that began there);
	// handled is false when the event is the dashboard's.
	Mouse(msg tea.MouseMsg) (cmd tea.Cmd, handled bool)
	// TakeOSC returns a pending OSC 52 clipboard write, once.
	TakeOSC() string
}
