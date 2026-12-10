package vtui

import (
	"github.com/mattn/go-runewidth"
	"github.com/unxed/vtinput"
)

// StatusItem represents a single hotkey hint in the StatusLine.
type StatusItem struct {
	Key   string
	Label string
}

// StatusLine provides context-sensitive hotkey hints at the bottom of the screen.
// Analog of TStatusLine from Turbo Vision.
type StatusLine struct {
	Bar
	Items        map[string][]StatusItem
	Default      []StatusItem
	currentTopic string
	hovered      int
	hasHover     bool
}

func NewStatusLine() *StatusLine {
	return &StatusLine{Items: make(map[string][]StatusItem), hovered: -1}
}

// ProcessMouse updates the highlighted status hint while the pointer moves.
// Status hints are informational, so they do not consume clicks.
func (sl *StatusLine) ProcessMouse(e *vtinput.InputEvent) bool {
	if !sl.IsVisible() || e.Type != vtinput.MouseEventType || e.MouseEventFlags&vtinput.MouseMoved == 0 {
		return false
	}

	hovered := -1
	if sl.HitTest(int(e.MouseX), int(e.MouseY)) && roundedButtonsActive() {
		items := sl.itemsForCurrentTopic()
		x := sl.X1
		for i, item := range items {
			width := runewidth.StringWidth(item.Key) + runewidth.StringWidth(item.Label)
			if width > 0 && int(e.MouseX) >= x && int(e.MouseX) < x+width {
				hovered = i
				break
			}
			x += width
			if x <= sl.X2 {
				x++
			}
		}
	}
	hasHover := hovered >= 0
	if sl.hovered == hovered && sl.hasHover == hasHover {
		return false
	}
	sl.hovered, sl.hasHover = hovered, hasHover
	return true
}

func (sl *StatusLine) itemsForCurrentTopic() []StatusItem {
	items, ok := sl.Items[sl.currentTopic]
	if !ok {
		return sl.Default
	}
	return items
}

func (sl *StatusLine) Show(scr *ScreenBuf) {
	sl.ScreenObject.Show(scr)
	sl.DisplayObject(scr)
	_, cy := scr.GetCursorPos()
	if cy == sl.Y1 {
		scr.SetCursorVisible(false)
	}
}

func (sl *StatusLine) DisplayObject(scr *ScreenBuf) {
	if !sl.IsVisible() {
		return
	}

	items := sl.itemsForCurrentTopic()

	numAttr := Palette[ColKeyBarNum]
	textAttr := Palette[ColKeyBarText]

	sl.DrawBackground(scr, textAttr)

	currX := sl.X1
	for i, item := range items {
		keyAttr, labelAttr := numAttr, textAttr
		if sl.hasHover && i == sl.hovered && roundedButtonsActive() {
			keyAttr = roundedControlHoverAttr(keyAttr)
			labelAttr = roundedControlHoverAttr(labelAttr)
		}
		// Draw Key
		keyCells := StringToCharInfo(item.Key, keyAttr)
		scr.Write(currX, sl.Y1, keyCells)
		currX += runewidth.StringWidth(item.Key)

		// Draw Label
		labelCells := StringToCharInfo(item.Label, labelAttr)
		scr.Write(currX, sl.Y1, labelCells)
		currX += runewidth.StringWidth(item.Label)

		// Add a space separator
		if currX <= sl.X2 {
			scr.Write(currX, sl.Y1, []CharInfo{{Char: ' ', Attributes: textAttr}})
			currX++
		}
	}
}

// UpdateContext changes the active topic and redraws if necessary.
func (sl *StatusLine) UpdateContext(topic string) {
	if sl.currentTopic != topic {
		sl.currentTopic = topic
	}
}
