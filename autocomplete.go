package vtui

import (
	"sort"
	"strings"

	"github.com/mattn/go-runewidth"
	"github.com/unxed/vtinput"
)

// AutoCompleteItem is a single entry of the autocomplete list.
type AutoCompleteItem struct {
	Text string
	// Display is shown instead of Text when non-empty (e.g. the final path
	// element instead of the full path). MatchStart/MatchEnd then refer to
	// Display. Text is still what gets inserted on accept.
	Display string
	// Cells renders the item as multiple columns (panel-style). Cells[0] is
	// the main text (falls back to Display/Text when shorter); extra cells
	// get fixed columns sized to their widest content.
	Cells []string
	// Attr overrides the item foreground (file-highlight colors); 0 uses the
	// default list colors.
	Attr uint64
	// Separator draws a non-selectable divider line between item groups.
	Separator bool
	// MatchStart/MatchEnd mark the needle span in the displayed string (rune
	// indices, end inclusive) that gets highlighted. MatchStart -1 means no
	// highlight.
	MatchStart int
	MatchEnd   int
	// DisplayBlank keeps a row selectable while drawing no label. Text can
	// still hold the value to apply when the row is accepted.
	DisplayBlank bool
	// ReplaceFrom/ReplaceTo define the rune span of the Edit text replaced
	// when the item is accepted. The zero span (both 0) keeps the legacy
	// behavior: the whole text is replaced.
	ReplaceFrom int
	ReplaceTo   int
}

// PathHintProvider is installed by the host application (f4) to contribute
// file path suggestions to the autocomplete menu. word is the whitespace
// bounded token under the cursor, from/to its rune span in the edit text.
// Returning nil or an empty slice means "no path suggestions".
var PathHintProvider func(edit *Edit, word string, from, to int) []AutoCompleteItem

// maxAutoCompleteVisible caps the visible rows in total mode; longer lists
// scroll. In per-category mode each separator-delimited group (path hints of
// each panel, then history) contributes up to this many rows.
var autoCompleteMaxVisible = 5

// autoCompleteFooter is the key hint drawn into the bottom border. The menu
// is never narrower than it needs to show the hint whole (f4 #1155): a history
// of short commands used to leave a 24-cell menu that cut it off mid-word.
// Shift+Del drops the picked entry and Del clears the whole list, in that
// order as in f4's own history lists (f4 #1155).
const autoCompleteFooter = "Up/Down Enter Esc Tab Shift+Del Del"

// autoCompletePerCategory selects how the visible height is computed:
// false = the whole list shares one window of autoCompleteMaxVisible rows,
// true = each category shows up to autoCompleteMaxVisible rows of its own.
var autoCompletePerCategory bool

// SetAutoCompleteMaxVisible sets the visible row cap. Values below 1 are
// ignored.
func SetAutoCompleteMaxVisible(n int) {
	if n >= 1 {
		autoCompleteMaxVisible = n
	}
}

// SetAutoCompletePerCategory switches between one shared window and a
// per-category row budget (see autoCompletePerCategory).
func SetAutoCompletePerCategory(on bool) {
	autoCompletePerCategory = on
}

type AutoCompleteMenu struct {
	Window
	Edit    *Edit
	lb      *ListBox
	Matches []string // texts of items ("" for separators), kept for API compatibility
	items   []AutoCompleteItem
	// hasPathItems marks that the leading group came from PathHintProvider;
	// the menu then anchors to the trigger separator instead of the cursor.
	hasPathItems bool
	// chosen marks that the user picked a row on purpose -- Up/Down,
	// PgUp/PgDn or the mouse. Until that happens the menu has no selection
	// at all: the list box always keeps its cursor somewhere, but the
	// cursor is painted like an ordinary row and Enter confirms the typed
	// text instead of the topmost match. Completing what nobody asked for
	// is how a freshly typed name turned into an older one from history.
	chosen bool
	// searchText is the user's input before a history row is previewed. Keep
	// it as the matching needle while selection previews replace Edit text.
	searchText string
}

func NewAutoCompleteMenu(edit *Edit) *AutoCompleteMenu {
	ac := &AutoCompleteMenu{
		Window:     *NewWindow(0, 0, 10, 10, ""),
		Edit:       edit,
		searchText: edit.GetText(),
	}
	ac.ShowClose = false
	ac.ShowZoom = false
	ac.Modal = true
	ac.frame.boxType = SingleBox

	ac.lb = NewListBox(0, 0, 10, 10, nil)
	ac.lb.ColorTextIdx = ColDialogText
	ac.lb.ColorSelectedTextIdx = ColMenuBarSelected
	ac.lb.ShowScrollBar = true
	ac.lb.IsSelectable = func(i int) bool {
		return i >= 0 && i < len(ac.items) && !ac.items[i].Separator
	}
	ac.lb.OnAction = func(idx int) {
		// A click on a path item only inserts it; a click on a history item
		// (whole-text legacy) also executes, as before.
		ac.accept(idx, true)
	}
	ac.lb.OnSelect = func(idx int) { ac.choose(idx) }
	ac.showCursor(false)
	ac.AddItem(ac.lb)

	ac.UpdateMatches()
	return ac
}

func (ac *AutoCompleteMenu) HasShadow() bool {
	return false
}

func (ac *AutoCompleteMenu) SetPosition(x1, y1, x2, y2 int) {
	ac.Window.SetPosition(x1, y1, x2, y2)
	ac.X1, ac.Y1, ac.X2, ac.Y2 = x1, y1, x2, y2
	if ac.frame != nil {
		ac.frame.SetPosition(x1, y1, x2, y2)
	}
	if ac.rootGroup != nil {
		ac.rootGroup.SetPosition(x1+1, y1+1, x2-1, y2-1)
	}
	if ac.lb != nil {
		ac.lb.SetPosition(x1+1, y1+1, x2-1, y2-1)
		// ListBox.SetPosition pins the first column to the full width;
		// restore the multi-column layout.
		ac.applyColumns()
	}
}

// applyColumns rebuilds the list box columns from the items: column 0 is
// flexible, extra columns (from AutoCompleteItem.Cells) are fixed to their
// widest content.
func (ac *AutoCompleteMenu) applyColumns() {
	n := 1
	for i := range ac.items {
		if len(ac.items[i].Cells) > n {
			n = len(ac.items[i].Cells)
		}
	}
	cols := make([]TableColumn, n)
	cols[0] = TableColumn{MinWidth: 8} // flexible
	for c := 1; c < n; c++ {
		w := 0
		for i := range ac.items {
			if c < len(ac.items[i].Cells) {
				if cw := StringWidth(ac.items[i].Cells[c]); cw > w {
					w = cw
				}
			}
		}
		cols[c] = TableColumn{Width: w}
	}
	ac.lb.Columns = cols
	ac.lb.ShowSeparators = n > 1
}

func (ac *AutoCompleteMenu) HasMatches() bool {
	return len(ac.Matches) > 0
}

// SelectPos returns the index of the currently selected item, or -1 while
// the user has not picked one. Renderers use it to paint the cursor row, so
// an unconfirmed list must report no selection.
func (ac *AutoCompleteMenu) SelectPos() int {
	if ac.lb != nil && ac.chosen {
		return ac.lb.SelectPos
	}
	return -1
}

// showCursor decides whether the list box cursor is visible. Without an
// explicit pick the cursor row is drawn in the ordinary item color, so the
// menu cannot look as if one entry were already selected.
func (ac *AutoCompleteMenu) showCursor(on bool) {
	if ac.lb == nil {
		return
	}
	if on {
		ac.lb.ColorSelectedTextIdx = ColMenuBarSelected
		return
	}
	ac.lb.ColorSelectedTextIdx = ac.lb.ColorTextIdx
}

// edgeItem returns the first (down) or last (up) selectable item index, or
// -1 when the list holds nothing selectable.
func (ac *AutoCompleteMenu) edgeItem(down bool) int {
	for i := range ac.items {
		idx := i
		if !down {
			idx = len(ac.items) - 1 - i
		}
		if ac.lb.IsSelectable(idx) {
			return idx
		}
	}
	return -1
}

// choose moves the cursor to idx and marks the selection as the user's own.
func (ac *AutoCompleteMenu) choose(idx int) {
	if idx < 0 || !ac.lb.IsSelectable(idx) {
		return
	}
	ac.chosen = true
	ac.showCursor(true)
	ac.lb.SetSelectPos(idx)
	ac.previewHistoryItem(idx)
}

// previewHistoryItem shows an explicitly selected history value in the edit
// field. The blank first row restores the text that produced the matches.
func (ac *AutoCompleteMenu) previewHistoryItem(idx int) {
	if !ac.Edit.HistorySearchKeepTypedText {
		return
	}
	text := ac.searchText
	if idx >= 0 && idx < len(ac.items) {
		it := ac.items[idx]
		if !it.Separator && it.ReplaceTo <= it.ReplaceFrom && !it.DisplayBlank {
			text = it.Text
		}
	}
	ac.Edit.SetText(text)
	ac.Edit.curPos = len(ac.Edit.text)
	ac.Edit.clearFlag = false
}

func (ac *AutoCompleteMenu) restoreSearchText() {
	if ac.Edit.HistorySearchKeepTypedText && ac.Edit.GetText() != ac.searchText {
		ac.Edit.SetText(ac.searchText)
		ac.Edit.curPos = len(ac.Edit.text)
	}
}

// dropChoice forgets the current pick. Editing the text invalidates it: the
// entry that was highlighted may not even match what is typed now.
func (ac *AutoCompleteMenu) dropChoice() {
	ac.chosen = false
	ac.showCursor(false)
}

// editingKey reports keys that edit or move through the text in the field.
// Once the user explicitly previews a history row, those keys act on that row
// rather than restoring the query that opened the menu.
func editingKey(e *vtinput.InputEvent) bool {
	if e.Char != 0 && (e.ControlKeyState&(vtinput.LeftCtrlPressed|vtinput.RightCtrlPressed|vtinput.LeftAltPressed|vtinput.RightAltPressed)) == 0 {
		return true
	}
	switch e.VirtualKeyCode {
	case vtinput.VK_LEFT, vtinput.VK_RIGHT, vtinput.VK_HOME, vtinput.VK_END, vtinput.VK_BACK:
		return true
	case vtinput.VK_DELETE:
		return (e.ControlKeyState & vtinput.ShiftPressed) == 0
	default:
		return false
	}
}

func (ac *AutoCompleteMenu) hasSelectedHistoryItem() bool {
	idx := ac.lb.SelectPos
	if !ac.chosen || idx < 0 || idx >= len(ac.items) {
		return false
	}
	it := ac.items[idx]
	return !it.Separator && it.ReplaceTo <= it.ReplaceFrom && !it.DisplayBlank
}

// IsBusy reports true if the underlying frame is busy (e.g. PanelsFrame in console view),
// suppressing full-screen Flush passes that would otherwise overwrite host console history.
func (ac *AutoCompleteMenu) IsBusy() bool {
	if FrameManager != nil && len(FrameManager.frames) > 1 {
		under := FrameManager.frames[len(FrameManager.frames)-2]
		if under != nil && under.IsBusy() {
			return true
		}
	}
	return false
}

// capAutoCompleteGroups keeps at most n non-separator items in each
// separator-delimited group.
func capAutoCompleteGroups(items []AutoCompleteItem, n int) []AutoCompleteItem {
	out := make([]AutoCompleteItem, 0, len(items))
	count := 0
	for _, it := range items {
		if it.Separator {
			count = 0
			out = append(out, it)
			continue
		}
		if count < n {
			out = append(out, it)
			count++
		}
	}
	return out
}

// acRow adapts AutoCompleteItem to the ListBox table model.
type acRow struct {
	ac  *AutoCompleteMenu
	idx int
}

func (r acRow) GetCellText(col int) string {
	it := r.ac.items[r.idx]
	if it.DisplayBlank {
		return ""
	}
	if it.Separator {
		if col == 0 {
			return strings.Repeat("─", 64) // truncated to the cell width on draw
		}
		return ""
	}
	if col < len(it.Cells) {
		return it.Cells[col]
	}
	if col == 0 {
		if it.Display != "" {
			return it.Display
		}
		return it.Text
	}
	return ""
}

func (r acRow) GetCellAttr(col int, def uint64) uint64 {
	it := r.ac.items[r.idx]
	if it.Separator {
		return DimColor(def)
	}
	if it.Attr == 0 {
		return def
	}
	// Keep the state background (cursor/selection), take the item foreground.
	if it.Attr&IsFgRGB != 0 {
		return SetRGBFore(def, GetRGBFore(it.Attr))
	}
	return SetIndexFore(def, GetIndexFore(it.Attr))
}

func (ac *AutoCompleteMenu) UpdateMatches() {
	ac.items = nil
	ac.Matches = nil

	// Path suggestions come first when the host provider has any, unless
	// the field asks for Far's order (PathHintsLast).
	var pathItems []AutoCompleteItem
	if ac.Edit.PathHintsEnabled && PathHintProvider != nil {
		from, to, word := ac.Edit.WordUnderCursor()
		pathItems = PathHintProvider(ac.Edit, word, from, to)
	}
	ac.hasPathItems = len(pathItems) > 0
	histItems := ac.historyItems()
	first, second := pathItems, histItems
	if ac.Edit.PathHintsLast {
		first, second = histItems, pathItems
	}
	ac.items = append(ac.items, first...)
	if len(first) > 0 && len(second) > 0 {
		ac.items = append(ac.items, AutoCompleteItem{Separator: true, MatchStart: -1, MatchEnd: -1})
	}
	ac.items = append(ac.items, second...)

	for _, it := range ac.items {
		ac.Matches = append(ac.Matches, it.Text)
	}

	if autoCompletePerCategory {
		ac.items = capAutoCompleteGroups(ac.items, autoCompleteMaxVisible)
		ac.Matches = ac.Matches[:0]
		for _, it := range ac.items {
			ac.Matches = append(ac.Matches, it.Text)
		}
	}

	if len(ac.items) == 0 {
		return
	}

	rows := make([]TableRow, len(ac.items))
	for i := range ac.items {
		rows[i] = acRow{ac: ac, idx: i}
	}
	ac.lb.Items = ac.Matches
	ac.lb.SetRows(rows)

	// Keep the selection on a selectable row.
	if ac.lb.SelectPos < 0 || ac.lb.SelectPos >= len(ac.items) || !ac.lb.IsSelectable(ac.lb.SelectPos) {
		sel := -1
		for i := range ac.items {
			if ac.lb.IsSelectable(i) {
				sel = i
				break
			}
		}
		if sel < 0 {
			ac.Matches = nil
			return
		}
		ac.lb.SetSelectPos(sel)
	}

	ac.reposition()
}

// historyItems returns the history rows for the current text: the host's
// own when the field has a HistoryMatches hook, the fuzzy match otherwise.
func (ac *AutoCompleteMenu) historyItems() []AutoCompleteItem {
	text := ac.Edit.GetText()
	if ac.Edit.HistorySearchKeepTypedText {
		text = ac.searchText
	}
	if text == "" {
		return nil
	}
	var items []AutoCompleteItem
	if ac.Edit.HistoryMatches != nil {
		return ac.keepTypedTextItem(text, ac.Edit.HistoryMatches(text))
	}

	// Legacy history: matched by the fuzzy matcher, deduplicated. Ranking
	// (highest first): exact match (score remapped to -1), prefix, substring
	// (the further left, the better), everything else by ascending score —
	// a plain (score, match start) ordering implements all of it.
	matcher := NewFuzzyMatcher(text, false)
	if ac.Edit.StrictAutoComplete {
		matcher.Strict()
	}
	seen := make(map[string]bool)
	type histMatch struct {
		text       string
		score      int
		start, end int
	}

	var hist []histMatch
	for _, h := range ac.Edit.History {
		if seen[h] {
			continue
		}
		score, start, end, ok := matcher.Match(h)
		if !ok {
			continue
		}
		seen[h] = true
		if matcher.IsMatchExact() {
			score = -1 // exact match always wins sort
		}
		hist = append(hist, histMatch{h, score, start, end})
	}

	sort.SliceStable(hist, func(a, b int) bool {
		if hist[a].score != hist[b].score {
			return hist[a].score < hist[b].score
		}

		return hist[a].start < hist[b].start
	})

	for _, hm := range hist {
		items = append(items, AutoCompleteItem{Text: hm.text, MatchStart: hm.start, MatchEnd: hm.end})
	}
	return ac.keepTypedTextItem(text, items)
}

func (ac *AutoCompleteMenu) keepTypedTextItem(text string, items []AutoCompleteItem) []AutoCompleteItem {
	if ac.Edit.HistorySearchKeepTypedText && len(items) > 0 {
		// The row is blank while Text retains the value to restore if the user
		// explicitly accepts this row.
		items = append([]AutoCompleteItem{{Text: text, DisplayBlank: true, MatchStart: -1, MatchEnd: -1}}, items...)
	}
	return items
}

// reposition places the menu next to the text cursor: below the edit line,
// flipped above when there is more room there; clamped to the screen.
func (ac *AutoCompleteMenu) reposition() {
	scrW, scrH := 80, 25
	if FrameManager != nil && FrameManager.scr != nil {
		scrW = FrameManager.scr.width
		scrH = FrameManager.scr.height
	}

	vis := len(ac.items)
	limit := autoCompleteMaxVisible
	if autoCompletePerCategory {
		// Each of the three possible categories (active panel, passive
		// panel, history) gets its own budget, plus up to two separators.
		limit = 3*autoCompleteMaxVisible + 2
	}
	if vis > limit {
		vis = limit
	}
	h := vis + 2

	w := 24
	// Painter.DrawTitle keeps a corner and a padding cell on each side of the
	// title, so the hint needs four cells more than its own width.
	if fw := StringWidth(autoCompleteFooter) + 4; fw > w {
		w = fw
	}
	for i := range ac.items {
		if iw := runewidth.StringWidth(ac.items[i].Text) + 2; iw > w {
			w = iw
		}
	}
	if w > scrW {
		w = scrW
	}

	cur := ac.Edit.curPos
	if cur > len(ac.Edit.text) {
		cur = len(ac.Edit.text)
	}
	if ac.Edit.leftPos > cur {
		ac.Edit.leftPos = cur
	}
	cursorX := ac.Edit.X1 + runewidth.StringWidth(string(ac.Edit.text[ac.Edit.leftPos:cur]))
	if ac.hasPathItems {
		// Anchor to the trigger separator of the current token, so the menu
		// does not drift right as the user keeps typing.
		from, _, _ := ac.Edit.WordUnderCursor()
		sep := -1
		for i := cur - 1; i >= from && i < len(ac.Edit.text); i-- {
			if ac.Edit.text[i] == '/' || ac.Edit.text[i] == '\\' {
				sep = i
				break
			}
		}
		if sep >= 0 {
			anchor := sep
			if anchor < ac.Edit.leftPos {
				anchor = ac.Edit.leftPos
			}
			cursorX = ac.Edit.X1 + runewidth.StringWidth(string(ac.Edit.text[ac.Edit.leftPos:anchor]))
		}
	}

	x1 := cursorX
	if x1+w > scrW {
		x1 = scrW - w
	}
	if x1 < 0 {
		x1 = 0
	}
	x2 := x1 + w - 1

	y1 := ac.Edit.Y1 + 1
	if y1+h > scrH && ac.Edit.Y1 >= h {
		y1 = ac.Edit.Y1 - h // flip above the edit line
	} else if y1+h > scrH {
		h = scrH - y1
		if h < 3 {
			h = 3
		}
	}
	y2 := y1 + h - 1

	ac.SetPosition(x1, y1, x2, y2)
}

// accept applies the chosen item: it replaces either the item's rune span of
// the edit text (path hints) or the whole text (legacy history). Directory
// paths keep the menu open for drill-down; injectEnter only applies to
// legacy whole-text items.
func (ac *AutoCompleteMenu) accept(idx int, injectEnter bool) {
	if idx < 0 || idx >= len(ac.items) {
		ac.Close()
		return
	}
	it := ac.items[idx]
	if it.Separator {
		return
	}
	e := ac.Edit
	legacy := it.ReplaceTo <= it.ReplaceFrom
	if legacy {
		e.SetText(it.Text)
		e.curPos = len(e.text)
	} else {
		newText := make([]rune, 0, len(e.text)+len([]rune(it.Text)))
		newText = append(newText, e.text[:it.ReplaceFrom]...)
		newText = append(newText, []rune(it.Text)...)
		newText = append(newText, e.text[it.ReplaceTo:]...)
		e.SetText(string(newText))
		e.curPos = it.ReplaceFrom + len([]rune(it.Text))
	}
	e.clearFlag = false
	e.HistoryPos = -1

	if !legacy && (strings.HasSuffix(it.Text, "/") || strings.HasSuffix(it.Text, "\\")) {
		// Directory selected: refresh the hint for the new token.
		ac.UpdateMatches()
		if !ac.HasMatches() {
			ac.Close()
		}
		return
	}

	ac.Close()
	if legacy && injectEnter && FrameManager != nil {
		FrameManager.InjectEvents([]*vtinput.InputEvent{
			{Type: vtinput.KeyEventType, KeyDown: true, VirtualKeyCode: vtinput.VK_RETURN},
		})
	}
}

func (ac *AutoCompleteMenu) Show(scr *ScreenBuf) {
	ac.Window.Show(scr)

	// Needle highlight over the plain rows drawn by the list box.
	for i := 0; i < ac.lb.ViewHeight; i++ {
		idx := ac.lb.TopPos + i
		if idx >= len(ac.items) {
			break
		}
		it := &ac.items[idx]
		if it.Separator || it.MatchStart < 0 {
			continue
		}
		disp := it.Text
		if it.Display != "" {
			disp = it.Display
		}
		if len(it.Cells) > 0 {
			disp = it.Cells[0]
		}
		runes := []rune(disp)
		if it.MatchStart >= len(runes) {
			continue
		}
		end := it.MatchEnd
		if end >= len(runes) {
			end = len(runes) - 1
		}
		x := ac.lb.X1 + runewidth.StringWidth(string(runes[:it.MatchStart]))
		w := runewidth.StringWidth(string(runes[it.MatchStart : end+1]))
		for cx := x; cx < x+w && cx <= ac.lb.X2; cx++ {
			cell := scr.GetCell(cx, ac.lb.Y1+i)
			cell.Attributes = InvertColors(cell.Attributes)
			scr.Write(cx, ac.lb.Y1+i, []CharInfo{cell})
		}
	}

	p := NewPainter(scr)
	p.DrawTitle(ac.X1, ac.Y2, ac.X2, autoCompleteFooter, Palette[ColDialogBoxTitle])

	if ac.Edit.curPos > len(ac.Edit.text) {
		ac.Edit.curPos = len(ac.Edit.text)
	}
	if ac.Edit.leftPos > ac.Edit.curPos {
		ac.Edit.leftPos = ac.Edit.curPos
	}

	if ac.IsFocused() {
		headText := string(ac.Edit.text[ac.Edit.leftPos:ac.Edit.curPos])
		vOffset := runewidth.StringWidth(headText)
		scr.SetCursorPos(ac.Edit.X1+vOffset, ac.Edit.Y1)
		scr.SetCursorVisible(true)
	}
}

func (ac *AutoCompleteMenu) ProcessKey(e *vtinput.InputEvent) bool {
	e = TextInputView(e)
	if e.Type == vtinput.FocusEventType {
		return ac.Window.ProcessKey(e)
	}
	if !e.KeyDown {
		return false
	}

	switch e.VirtualKeyCode {
	case vtinput.VK_UP, vtinput.VK_PRIOR:
		if !ac.chosen {
			// The first arrow press only reveals the cursor. It lands on an
			// edge item instead of stepping away from a row the user never
			// saw as selected.
			ac.choose(ac.edgeItem(false))
			return true
		}
		return ac.lb.ProcessKey(e)
	case vtinput.VK_DOWN, vtinput.VK_NEXT:
		if !ac.chosen {
			ac.choose(ac.edgeItem(true))
			return true
		}
		return ac.lb.ProcessKey(e)
	case vtinput.VK_ESCAPE:
		if !ac.Edit.HistorySearchKeepTypedText || !ac.hasSelectedHistoryItem() {
			ac.restoreSearchText()
		}
		ac.Close()
		return true
	case vtinput.VK_TAB:
		// Tab is a completion request in itself, so it may take the top
		// match without a prior pick.
		idx := ac.lb.SelectPos
		if !ac.chosen {
			idx = ac.edgeItem(true)
		}
		ac.accept(idx, false)
		return true
	case vtinput.VK_RETURN:
		if (e.ControlKeyState & (vtinput.LeftCtrlPressed | vtinput.RightCtrlPressed | vtinput.LeftAltPressed | vtinput.RightAltPressed)) != 0 {
			// Ctrl+Enter, Alt+Enter and the like are not "confirm": in a file
			// manager Ctrl+Enter puts the name under the cursor into the
			// line. The menu used to take them for Enter and run the command
			// (f4#1855). Step aside and give the frame below the key exactly
			// as it was pressed, modifiers and all.
			ac.Close()
			if FrameManager != nil {
				ev := *e
				FrameManager.InjectEvents([]*vtinput.InputEvent{&ev})
			}
			return true
		}
		if !ac.chosen {
			// Nothing was picked from the list, so the typed text is what
			// the user meant. Step aside and let the frame below act on the
			// Enter, instead of substituting the top match for it.
			ac.Close()
			if (e.ControlKeyState&vtinput.ShiftPressed) == 0 && FrameManager != nil {
				FrameManager.InjectEvents([]*vtinput.InputEvent{
					{Type: vtinput.KeyEventType, KeyDown: true, VirtualKeyCode: vtinput.VK_RETURN},
				})
			}
			return true
		}
		inject := (e.ControlKeyState & vtinput.ShiftPressed) == 0
		ac.accept(ac.lb.SelectPos, inject)
		return true
	case vtinput.VK_DELETE:
		if (e.ControlKeyState & vtinput.ShiftPressed) != 0 {
			// Dropping an entry is destructive, so it needs a pick of its
			// own rather than whatever the hidden cursor happens to sit on.
			if ac.chosen && ac.lb.SelectPos >= 0 && ac.lb.SelectPos < len(ac.items) {
				it := ac.items[ac.lb.SelectPos]
				// Only legacy history items can be removed from history.
				if !it.Separator && it.ReplaceTo <= it.ReplaceFrom {
					newHist := []string{}
					for _, h := range ac.Edit.History {
						if h != it.Text {
							newHist = append(newHist, h)
						}
					}
					ac.Edit.History = newHist
					if ac.Edit.HistoryID != "" && GlobalHistoryProvider != nil {
						GlobalHistoryProvider.SaveHistory(ac.Edit.HistoryID, newHist)
					}
					ac.UpdateMatches()
					if !ac.HasMatches() {
						ac.Close()
					}
				}
			}
			return true
		}
		// Plain Del on a history entry the user picked clears the whole list,
		// as it does in every other history list (f4 #1155). Without a pick
		// the focus is still on the text, and Del edits it.
		if ac.chosen && (!ac.Edit.HistorySearchKeepTypedText || !ac.hasSelectedHistoryItem()) &&
			(e.ControlKeyState&(vtinput.LeftCtrlPressed|vtinput.RightCtrlPressed|vtinput.LeftAltPressed|vtinput.RightAltPressed)) == 0 &&
			ac.lb.SelectPos >= 0 && ac.lb.SelectPos < len(ac.items) {
			it := ac.items[ac.lb.SelectPos]
			if !it.Separator && it.ReplaceTo <= it.ReplaceFrom {
				ac.Edit.clearHistory(func() {
					ac.dropChoice()
					ac.UpdateMatches()
					if !ac.HasMatches() {
						ac.Close()
					}
				})
				return true
			}
		}
	}

	if ac.Edit.HistorySearchKeepTypedText && ac.hasSelectedHistoryItem() && editingKey(e) {
		// A history row is only a preview until the user edits it. Keep that
		// value, close the suggestions, and apply the key to the edit control.
		// The blank query row is deliberately excluded: editing it continues the
		// history search as before.
		edit := ac.Edit
		ac.Close()
		return edit.ProcessKey(e)
	}

	// Typing without an explicit history choice edits the user's query.
	// Recompute matches only after that edit.
	ac.restoreSearchText()
	oldText := ac.Edit.GetText()
	handled := ac.Edit.ProcessKey(e)
	if handled {
		newText := ac.Edit.GetText()
		if newText != oldText {
			ac.searchText = newText
			if newText == "" {
				ac.Close()
			} else {
				ac.dropChoice()
				ac.UpdateMatches()
				if !ac.HasMatches() {
					ac.Close()
				}
			}
		}
	}
	return handled
}

func (ac *AutoCompleteMenu) ProcessMouse(e *vtinput.InputEvent) bool {
	// In history-search mode, the edit's dropdown arrow has two stages: the
	// first click dismisses the filtered matches, and the next click reaches
	// Edit.OpenHistory to show the complete history list.
	if ac.Edit.HistorySearchKeepTypedText && ac.Edit.ShowHistoryButton &&
		e.Type == vtinput.MouseEventType && e.KeyDown &&
		e.ButtonState == vtinput.FromLeft1stButtonPressed && e.WheelDirection == 0 &&
		int(e.MouseX) == ac.Edit.X2 && int(e.MouseY) == ac.Edit.Y1 {
		ac.restoreSearchText()
		ac.Close()
		return true
	}

	// A press on a row is a pick by hand; wheel scrolling is not, so the
	// cursor stays hidden until a row is actually clicked.
	clicked := e.Type == vtinput.MouseEventType && e.KeyDown && e.ButtonState != 0 &&
		e.WheelDirection == 0 && ac.lb.GetClickIndex(int(e.MouseY)) >= 0
	clickedIndex := -1
	selectedHistoryRow := false
	if clicked {
		clickedIndex = ac.lb.GetClickIndex(int(e.MouseY))
		selectedHistoryRow = ac.Edit.HistorySearchKeepTypedText && ac.hasSelectedHistoryItem() &&
			ac.lb.SelectPos == clickedIndex
	}
	handled := ac.lb.ProcessMouse(e)
	if handled {
		if clicked && ac.lb.IsSelectable(ac.lb.SelectPos) {
			if selectedHistoryRow {
				ac.Close()
				return true
			}
			ac.choose(ac.lb.SelectPos)
		}
	}
	// Hovering a history row is an explicit choice in history-search mode.
	if e.Type == vtinput.MouseEventType && e.WheelDirection == 0 && e.ButtonState == 0 &&
		int(e.MouseX) >= ac.lb.X1 && int(e.MouseX) <= ac.lb.X2 {
		if idx := ac.lb.GetClickIndex(int(e.MouseY)); ac.lb.IsSelectable(idx) {
			ac.choose(idx)
		}
	}
	if handled {
		return true
	}
	// Consume all mouse events within the menu bounds to prevent
	// the parent Window class from initiating a drag or resize operation.
	return true
}
