package vtui

import (
	"testing"

	"github.com/unxed/vtinput"
)

func drawMenuBarForHoverTest(t *testing.T, mb *MenuBar) *ScreenBuf {
	t.Helper()
	SetDefaultPalette()
	scr := NewSilentScreenBuf()
	scr.AllocBuf(40, 1)
	mb.Show(scr)
	return scr
}

// menuBarCoord converts a small test screen coordinate to the mouse event type.
func menuBarCoord(v int) int16 {
	return int16(v) //nolint:gosec // test-fixed small coordinates
}

func TestMenuBar_RoundedHoverTintsOnlyEnabledItem(t *testing.T) {
	roundedButtonEnv(t, "gogpu", GlyphStyleRounded)
	mb := NewMenuBar([]string{"&File", "&Edit"})
	mb.SetPosition(0, 0, 39, 0)
	mb.Items[1].SubItems = []MenuItem{{Text: "Unavailable", Disabled: true}}
	base := drawMenuBarForHoverTest(t, mb)

	if !mb.ProcessMouse(&vtinput.InputEvent{Type: vtinput.MouseEventType, MouseX: menuBarCoord(mb.GetItemX(0) + 1), MouseY: 0, MouseEventFlags: vtinput.MouseMoved}) {
		t.Fatal("moving over an enabled item did not request redraw")
	}
	hovered := drawMenuBarForHoverTest(t, mb)
	if sameBackground(base.GetCell(mb.GetItemX(0), 0).Attributes, hovered.GetCell(mb.GetItemX(0), 0).Attributes) {
		t.Fatal("item under the pointer did not receive a hover tint")
	}
	if !sameBackground(base.GetCell(mb.GetItemX(1), 0).Attributes, hovered.GetCell(mb.GetItemX(1), 0).Attributes) {
		t.Fatal("an item outside the pointer received a hover tint")
	}
	if !mb.ProcessMouse(&vtinput.InputEvent{Type: vtinput.MouseEventType, MouseX: menuBarCoord(mb.GetItemX(1) + 1), MouseY: 0, MouseEventFlags: vtinput.MouseMoved}) {
		t.Fatal("moving to a disabled item did not clear the old hover")
	}
	if mb.hasHover {
		t.Fatal("disabled menu item received hover state")
	}
}

func TestFrameManager_DispatchesMenuBarHoverOutsideActiveMenu(t *testing.T) {
	roundedButtonEnv(t, "gogpu", GlyphStyleRounded)
	fm := gestureManager(t)
	mb := NewMenuBar([]string{"&File"})
	mb.SetPosition(0, 0, 79, 0)
	mb.SetVisible(true)
	fm.MenuBar = mb

	if !fm.dispatchEvent(gestureEvent(mb.GetItemX(0)+1, 0, false, 0, true), false) || !mb.hasHover {
		t.Fatal("frame manager did not route pointer movement to the inactive menu bar")
	}
	if !fm.dispatchEvent(gestureEvent(20, 1, false, 0, true), false) || mb.hasHover {
		t.Fatal("moving away did not clear the menu bar hover")
	}
}

func TestMenuBar_HoverKeepsClassicAndTextAppearance(t *testing.T) {
	for _, env := range []struct {
		name, backend string
	}{{"classic graphical", "gogpu"}, {"text terminal", ""}} {
		t.Run(env.name, func(t *testing.T) {
			roundedButtonEnv(t, env.backend, GlyphStyleClassic)
			mb := NewMenuBar([]string{"&File"})
			mb.SetPosition(0, 0, 39, 0)
			base := drawMenuBarForHoverTest(t, mb)
			mb.ProcessMouse(&vtinput.InputEvent{Type: vtinput.MouseEventType, MouseX: menuBarCoord(mb.GetItemX(0) + 1), MouseY: 0, MouseEventFlags: vtinput.MouseMoved})
			after := drawMenuBarForHoverTest(t, mb)
			if base.GetCell(mb.GetItemX(0), 0).Attributes != after.GetCell(mb.GetItemX(0), 0).Attributes {
				t.Fatal("classic/text menu hover changed the item's appearance")
			}
		})
	}
}
