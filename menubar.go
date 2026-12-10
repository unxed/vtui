package vtui

import (
	"github.com/mattn/go-runewidth"
	"github.com/unxed/vtinput"
	"unicode"
)

type MenuBarItem struct {
	Label    string
	SubItems []MenuItem
	Command  int
}

type MenuBar struct {
	mouseSelecting bool
	hovered        int
	hasHover       bool
	Bar
	Items         []MenuBarItem
	SelectPos     int
	Active        bool
	activeSubMenu Frame
}

func NewMenuBar(items []string) *MenuBar {
	mb := &MenuBar{
		Items:   make([]MenuBarItem, len(items)),
		hovered: -1,
	}
	for i, label := range items {
		mb.Items[i] = MenuBarItem{Label: label}
	}
	mb.canFocus = true
	return mb
}

func (mb *MenuBar) HandleCommand(cmd int, args any) bool {
	switch cmd {
	case CmMenuLeft:
		newIdx := mb.SelectPos - 1
		if newIdx < 0 {
			newIdx = len(mb.Items) - 1
		}
		mb.ActivateSubMenu(newIdx)
		return true
	case CmMenuRight:
		newIdx := (mb.SelectPos + 1) % len(mb.Items)
		mb.ActivateSubMenu(newIdx)
		return true
	case CmMenuClose:
		mb.mouseSelecting = false
		mb.activeSubMenu = nil
		mb.Active = false
		return true
	}
	return mb.Bar.HandleCommand(cmd, args)
}
func (mb *MenuBar) Show(scr *ScreenBuf) {
	mb.ScreenObject.Show(scr)
	mb.DisplayObject(scr)
}

func (mb *MenuBar) DisplayObject(scr *ScreenBuf) {
	if !mb.IsVisible() {
		return
	}
	p := NewPainter(scr)
	attr := Palette[ColMenuBarItem]
	mb.DrawBackground(scr, attr)

	currX := mb.X1 + 2
	for i, item := range mb.Items {
		itemAttr := attr
		hiAttr := Palette[ColMenuBarHighlight]

		allDisabled := menuBarItemDisabled(item)

		if i == mb.SelectPos && mb.Active {
			itemAttr = Palette[ColMenuBarSelected]
			hiAttr = Palette[ColMenuBarSelectedHighlight]
		} else if allDisabled {
			// Dim the top level menu if it leads to nothing useful
			itemAttr = DimColor(itemAttr)
			hiAttr = DimColor(hiAttr)
		} else if !mb.Active && mb.hasHover && i == mb.hovered && roundedButtonsActive() {
			itemAttr = roundedControlHoverAttr(itemAttr)
			hiAttr = roundedControlHoverAttr(hiAttr)
		}

		p.DrawStringHighlighted(currX, mb.Y1, "  "+item.Label+"  ", itemAttr, hiAttr)

		clean, _, _ := ParseAmpersandString(item.Label)
		currX += StringWidth("  " + clean + "  ")
	}
}

func menuBarItemDisabled(item MenuBarItem) bool {
	allDisabled := len(item.SubItems) > 0
	for _, si := range item.SubItems {
		if !si.Separator && !menuItemDisabled(si) {
			return false
		}
	}
	return allDisabled
}

// GetItemX returns the X coordinate of the item at the given index.
func (mb *MenuBar) GetItemX(index int) int {
	x := mb.X1 + 2
	for i := 0; i < index; i++ {
		clean, _, _ := ParseAmpersandString(mb.Items[i].Label)
		x += StringWidth("  " + clean + "  ")
	}
	return x
}

// SetSubMenu associates an open VMenu with the bar so it can be auto-closed later.
func (mb *MenuBar) SetSubMenu(f Frame) {
	mb.activeSubMenu = f
}

func (mb *MenuBar) closeSub() {
	if mb.activeSubMenu != nil {
		// A dropdown may have nested menus of its own open on top of it;
		// they have to go first, or they stay on screen with their owner
		// gone.
		if vm, ok := mb.activeSubMenu.(*VMenu); ok {
			vm.CloseSubMenu()
		}
		// Use RemoveFrame instead of Pop to ensure the menu is gone
		// even if a dialog popped up on top of it.
		FrameManager.RemoveFrame(mb.activeSubMenu)
		mb.activeSubMenu = nil
	}
}

// ActivateSubMenu creates and pushes a VMenu for the given top-level item index.
func (mb *MenuBar) ActivateSubMenu(index int) {
	mb.closeSub()
	mb.SelectPos = index

	if mb.Items[index].Command != 0 {
		FrameManager.EmitCommand(mb.Items[index].Command, index)
	}

	items := mb.Items[index].SubItems
	if len(items) == 0 {
		return
	}

	m := NewVMenu(mb.Items[index].Label)
	m.SetOwner(mb)
	mb.activeSubMenu = m
	for _, itm := range items {
		if itm.Separator {
			m.AddSeparator()
		} else {
			m.AddItem(itm)
		}
	}

	x := mb.GetItemX(index)

	// Dynamically calculate required width for the submenu
	maxWidth := menuItemsWidth(items, 24)

	// Anchoring the submenu's left edge to its bar item's left edge clips
	// its right side off narrow screens (a phone in portrait mode, f4#1432):
	// shift it left just enough to fit, the way far2l keeps a dropdown fully
	// on screen instead of pinning it to the button that opened it.
	if FrameManager != nil {
		if screenWidth := FrameManager.GetScreenSize(); screenWidth > 0 && x+maxWidth > screenWidth {
			x = screenWidth - maxWidth
			if x < 0 {
				x = 0
			}
		}
	}

	menuY := mb.Y1 + 1
	menuBottom := menuY + m.GetItemCount() + 1
	// VMenu already provides a scrolling viewport and scrollbar.  Keep the
	// submenu inside the screen so that those controls can actually be used
	// when a menu has more rows than the terminal or GUI window.
	if FrameManager != nil {
		if screenHeight := FrameManager.GetScreenHeight(); screenHeight > 0 && menuBottom >= screenHeight {
			menuBottom = screenHeight - 1
		}
	}
	if menuBottom < menuY+2 {
		menuBottom = menuY + 2
	}
	m.SetPosition(x, menuY, x+maxWidth-1, menuBottom)

	m.OnAction = func(idx int) { mb.Active = false; mb.mouseSelecting = false }

	FrameManager.Push(m)
}

func (mb *MenuBar) ProcessKey(e *vtinput.InputEvent) bool {
	if !e.KeyDown || e.TextInput {
		return false
	}

	// Helper to close current submenu before switching or closing
	closeSub := func() {
		mb.closeSub()
	}

	// 1. Logic when menu is already active
	if mb.Active {
		switch e.VirtualKeyCode {
		case vtinput.VK_LEFT:
			closeSub()
			if mb.SelectPos > 0 {
				mb.SelectPos--
			} else {
				mb.SelectPos = len(mb.Items) - 1
			}
			return true
		case vtinput.VK_RIGHT:
			closeSub()
			if mb.SelectPos < len(mb.Items)-1 {
				mb.SelectPos++
			} else {
				mb.SelectPos = 0
			}
			return true
		case vtinput.VK_DOWN, vtinput.VK_RETURN:
			mb.ActivateSubMenu(mb.SelectPos)
			return true
		}

		// Handle hotkeys without Alt when active
		if e.Char != 0 {
			charLower := unicode.ToLower(e.Char)
			xlatLower := unicode.ToLower(GlobalXlator.Translate(e.Char))
			for i, item := range mb.Items {
				hk := ExtractHotkey(item.Label)
				if hk != 0 && (hk == charLower || hk == xlatLower) {
					mb.ActivateSubMenu(i)
					return true
				}
			}
		}
	}

	// 2. Alt+Hotkey handling (Trigger activation)
	alt := (e.ControlKeyState & (vtinput.LeftAltPressed | vtinput.RightAltPressed)) != 0
	if alt && e.Char != 0 {
		charLower := unicode.ToLower(e.Char)
		xlatLower := unicode.ToLower(GlobalXlator.Translate(e.Char))
		for i, item := range mb.Items {
			hk := ExtractHotkey(item.Label)
			if hk != 0 && (hk == charLower || hk == xlatLower) {
				mb.Active = true
				mb.ActivateSubMenu(i)
				return true
			}
		}
	}

	return false
}

func (mb *MenuBar) ProcessMouse(e *vtinput.InputEvent) bool {
	if mb.IsDisabled() || e.Type != vtinput.MouseEventType {
		return false
	}

	mx, my := int(e.MouseX), int(e.MouseY)
	if e.MouseEventFlags&vtinput.MouseMoved != 0 && !mb.Active {
		hovered := -1
		if mb.HitTest(mx, my) && roundedButtonsActive() {
			for i, item := range mb.Items {
				x1 := mb.GetItemX(i)
				var x2 int
				if i < len(mb.Items)-1 {
					x2 = mb.GetItemX(i+1) - 1
				} else {
					clean, _, _ := ParseAmpersandString(item.Label)
					x2 = x1 + runewidth.StringWidth("  "+clean+"  ") - 1
				}
				if mx >= x1 && mx <= x2 && !menuBarItemDisabled(item) {
					hovered = i
					break
				}
			}
		}
		hasHover := hovered >= 0
		if mb.hovered != hovered || mb.hasHover != hasHover {
			mb.hovered = hovered
			mb.hasHover = hasHover
			return true
		}
	}
	if !mb.HitTest(mx, my) {
		return false
	}

	itemAt := -1
	for i := range mb.Items {
		x1 := mb.GetItemX(i)
		var x2 int
		if i < len(mb.Items)-1 {
			x2 = mb.GetItemX(i+1) - 1
		} else {
			clean, _, _ := ParseAmpersandString(mb.Items[i].Label)
			x2 = x1 + runewidth.StringWidth("  "+clean+"  ") - 1
		}
		if mx >= x1 && mx <= x2 {
			itemAt = i
			break
		}
	}

	if e.MouseEventFlags&vtinput.MouseMoved != 0 {
		if !mb.Active || itemAt == -1 {
			return false
		}
		if itemAt == mb.SelectPos && mb.activeSubMenu != nil {
			return true
		}

		// Hovering switches an already active menu bar, but must not execute a
		// command-only top-level item merely because the pointer crossed it.
		if len(mb.Items[itemAt].SubItems) == 0 {
			mb.closeSub()
			mb.SelectPos = itemAt
			return true
		}
		mb.ActivateSubMenu(itemAt)
		return true
	}

	if e.ButtonState == vtinput.FromLeft1stButtonPressed && IsMousePress(e) {
		mb.mouseSelecting = true
		mb.Active = true
		if itemAt == -1 && len(mb.Items) > 0 {
			itemAt = 0
		}
		if itemAt != -1 {
			mb.ActivateSubMenu(itemAt)
			if menu, ok := mb.activeSubMenu.(*VMenu); ok {
				menu.BeginMouseSelection()
			}
		}
		return true
	}
	return false
}
