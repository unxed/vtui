package vtui

import (
	"testing"

	"github.com/unxed/vtinput"
)

func drawKeyBarForHoverTest(t *testing.T, kb *KeyBar) *ScreenBuf {
	t.Helper()
	scr := NewSilentScreenBuf()
	scr.AllocBuf(72, 1)
	kb.DisplayObject(scr)
	return scr
}

func TestKeyBar_RoundedHoverTintsActiveSlotAndClearsWhenLeaving(t *testing.T) {
	roundedButtonEnv(t, "gogpu", GlyphStyleRounded)
	SetDefaultPalette()
	kb := NewKeyBar()
	kb.SetPosition(0, 0, 71, 0)
	kb.SetVisible(true)
	kb.Normal[0] = "Open"
	kb.Normal[1] = ""
	base := drawKeyBarForHoverTest(t, kb)

	if !kb.ProcessMouse(&vtinput.InputEvent{Type: vtinput.MouseEventType, MouseX: 2, MouseY: 0, MouseEventFlags: vtinput.MouseMoved}) {
		t.Fatal("hovering active key did not report a visual change")
	}
	hovered := drawKeyBarForHoverTest(t, kb)
	if sameBackground(base.GetCell(0, 0).Attributes, hovered.GetCell(0, 0).Attributes) {
		t.Fatal("key number did not receive hover tint")
	}
	if sameBackground(base.GetCell(2, 0).Attributes, hovered.GetCell(2, 0).Attributes) {
		t.Fatal("key label did not receive hover tint")
	}
	if !sameBackground(base.GetCell(8, 0).Attributes, hovered.GetCell(8, 0).Attributes) {
		t.Fatal("an unrelated key slot received hover tint")
	}

	if !kb.ProcessMouse(&vtinput.InputEvent{Type: vtinput.MouseEventType, MouseX: 75, MouseY: 0, MouseEventFlags: vtinput.MouseMoved}) {
		t.Fatal("leaving the key bar did not clear hover")
	}
	cleared := drawKeyBarForHoverTest(t, kb)
	if !sameBackground(base.GetCell(0, 0).Attributes, cleared.GetCell(0, 0).Attributes) {
		t.Fatal("hover tint remained after leaving the key bar")
	}
}

func TestKeyBar_HoverLeavesDisabledAndClassicSlotsUnchanged(t *testing.T) {
	for _, tc := range []struct {
		name  string
		style GlyphStyle
	}{
		{name: "disabled", style: GlyphStyleRounded},
		{name: "classic", style: GlyphStyleClassic},
	} {
		t.Run(tc.name, func(t *testing.T) {
			roundedButtonEnv(t, "gogpu", tc.style)
			SetDefaultPalette()
			kb := NewKeyBar()
			kb.SetPosition(0, 0, 71, 0)
			kb.SetVisible(true)
			kb.Normal[0] = "Open"
			if tc.name == "disabled" {
				kb.NormalDisabled[0] = true
			}
			base := drawKeyBarForHoverTest(t, kb)
			kb.ProcessMouse(&vtinput.InputEvent{Type: vtinput.MouseEventType, MouseX: 2, MouseY: 0, MouseEventFlags: vtinput.MouseMoved})
			after := drawKeyBarForHoverTest(t, kb)
			if !sameBackground(base.GetCell(0, 0).Attributes, after.GetCell(0, 0).Attributes) {
				t.Fatal("disabled or classic key slot received hover tint")
			}
		})
	}
}
