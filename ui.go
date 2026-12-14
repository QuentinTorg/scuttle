package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type sortKey struct {
	Field string
	Desc  bool
}
type loadedMsg struct {
	Snapshot Snapshot
	Err      error
}
type removedMsg struct {
	Results  []Result
	Removals []Removal
	Snapshot Snapshot
}
type dragScrollMsg struct{ token uint64 }
type dragSelection struct {
	rows      []Row
	base      map[string]bool
	start     int
	selecting bool
	token     uint64
}
type region struct {
	X, Y, W       int
	Action, Value string
}
type model struct {
	backend                         Backend
	snapshot                        Snapshot
	rows                            []Row
	selected                        map[string]bool
	protection                      *protectionStore
	detailKey                       string
	width, height, top, left, focus int
	hoverX, hoverY                  int
	filter, mode                    string
	filterEditing                   bool
	showIntermediates               bool
	filters                         map[string]columnFilter
	draft                           filterDraft
	anchorKey                       string
	choosingRangeEnd                bool
	rowClick                        rowClick
	drag                            *dragSelection
	frame                           *renderedFrame
	hoverPending                    bool
	hoverSerial                     uint64
	columnWidths                    []int
	resize                          *columnResize
	dragSerial                      uint64
	sorts                           []sortKey
	busy                            bool
	status                          string
	panel                           string
	panelOffset                     int
	reviewTab                       string
	lastRemovals                    []Removal
	lastSnapshot                    Snapshot
	imageReview                     *imageReview
	results                         []Result
	demo                            bool
}

func newModel(b Backend, demo bool) model {
	return model{backend: b, protection: newProtectionStore(""), selected: map[string]bool{}, width: 120, height: 30,
		mode: "All", sorts: []sortKey{{"Name", false}, {"Date", false}}, busy: true, status: "Reading Docker metadata...", hoverX: -1, hoverY: -1, demo: demo}
}
func (m model) Init() tea.Cmd { return loadCommand(m.backend, m.protection) }
func loadCommand(b Backend, p *protectionStore) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if err := p.refresh(); err != nil {
			return loadedMsg{Err: fmt.Errorf("cannot load protection: %w", err)}
		}
		s, err := b.Load(ctx)
		return loadedMsg{s, err}
	}
}
func (m model) blocked(r Row) bool {
	return len(r.Containers) > 0 || r.Image.Kind == kindIntermediate || m.protection.protected(m.snapshot.Daemon, r.Image.ID)
}
func (m model) visible() []Row {
	// Freeze row geometry for the duration of a gesture. In Selected view,
	// deselecting a row must not move the next row underneath the held pointer.
	if m.drag != nil {
		return m.drag.rows
	}
	var out []Row
	q := strings.ToLower(m.filter)
	now := time.Now()
	for _, r := range m.rows {
		if !m.showIntermediates && r.Image.Kind == kindIntermediate {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(r.Repo+" "+r.Tag+" "+r.Image.ID+" "+strings.Join(r.Image.Digests, " ")), q) {
			continue
		}
		matches := true
		if m.mode != "Selected" {
			for _, f := range m.filters {
				if !f.matches(r, now) {
					matches = false
					break
				}
			}
		}
		if !matches {
			continue
		}
		if m.mode == "Unused" && len(r.Containers) > 0 {
			continue
		}
		if m.mode == "Untagged" && len(r.Image.Tags) > 0 {
			continue
		}
		if m.mode == "Selected" && !m.selected[r.Key] {
			continue
		}
		out = append(out, r)
	}
	return out
}
func (m model) pageSize() int {
	// A minimized terminal uses the compact fallback, with no library chrome.
	if !m.fitsTable() {
		return 1
	}
	top, footer := m.chrome()
	return max(1, m.height-len(top.lines)-len(footer.lines)-4)
}
func (m *model) clamp() {
	n := len(m.visible())
	m.focus = max(0, min(m.focus, n-1))
	m.top = max(0, min(m.top, max(0, n-m.pageSize())))
}
func (m *model) revealFocus() {
	if m.focus < m.top {
		m.top = m.focus
	}
	if m.focus >= m.top+m.pageSize() {
		m.top = m.focus - m.pageSize() + 1
	}
	m.clamp()
}
func compareRow(a, b Row, field string) int {
	cmp := func(a, b int64) int {
		if a < b {
			return -1
		}
		if a > b {
			return 1
		}
		return 0
	}
	switch field {
	case "Name":
		return strings.Compare(a.Repo, b.Repo)
	case "Tag":
		return strings.Compare(a.Tag, b.Tag)
	case "Date":
		return cmp(a.Image.Created.UnixNano(), b.Image.Created.UnixNano())
	case "Age":
		return cmp(b.Image.Created.UnixNano(), a.Image.Created.UnixNano())
	case "Size":
		return cmp(a.Image.Size, b.Image.Size)
	case "Used":
		return cmp(int64(len(a.Containers)), int64(len(b.Containers)))
	case "ID":
		return strings.Compare(a.Image.ID, b.Image.ID)
	}
	return 0
}
func applySort(rows []Row, keys []sortKey) {
	// A stable comparator preserves the previous order for complete ties. The
	// explicit priority chain also preserves that order after a Docker refresh.
	sort.SliceStable(rows, func(i, j int) bool {
		for _, k := range keys {
			c := compareRow(rows[i], rows[j], k.Field)
			if c != 0 {
				if k.Desc {
					return c > 0
				}
				return c < 0
			}
		}
		return false
	})
}
func (m *model) sortBy(field string) {
	desc := false
	if len(m.sorts) > 0 && m.sorts[0].Field == field {
		desc = !m.sorts[0].Desc
	}
	keys := []sortKey{{field, desc}}
	for _, k := range m.sorts {
		if k.Field != field {
			keys = append(keys, k)
		}
	}
	m.sorts = keys
	applySort(m.rows, m.sorts)
	m.top = 0
	m.focus = 0
}
func (m model) removals() []Removal {
	groups := map[string][]string{}
	order := []string{}
	for _, r := range m.rows {
		if m.selected[r.Key] {
			if _, ok := groups[r.Image.ID]; !ok {
				order = append(order, r.Image.ID)
			}
			groups[r.Image.ID] = append(groups[r.Image.ID], r.Ref)
		}
	}
	var out []Removal
	for _, id := range order {
		out = append(out, Removal{id, groups[id]})
	}
	return out
}
func (m *model) toggleRow(index int) {
	m.finishDrag()
	rows := m.visible()
	if index < 0 || index >= len(rows) {
		return
	}
	r := rows[index]
	m.focus = index
	if m.blocked(r) {
		m.status = "Selection blocked: this image is protected, container-referenced, or a build intermediate."
		return
	}
	m.anchorKey = r.Key
	if m.selected[r.Key] {
		delete(m.selected, r.Key)
	} else {
		m.selected[r.Key] = true
	}
	m.status = ""
	m.clamp()
}

func copySelection(selected map[string]bool) map[string]bool {
	copy := make(map[string]bool, len(selected))
	for key, value := range selected {
		copy[key] = value
	}
	return copy
}
func (m *model) finishDrag() { m.drag = nil }
func dragTick(token uint64) tea.Cmd {
	return tea.Tick(60*time.Millisecond, func(time.Time) tea.Msg { return dragScrollMsg{token} })
}
func (m *model) beginDrag(index int, extendRange bool) tea.Cmd {
	m.finishDrag()
	rows := m.visible()
	if index < 0 || index >= len(rows) || m.busy || m.panel != "" {
		return nil
	}
	// Both endpoint gestures use the displayed order and the same immutable
	// anchor. A terminal can consume Shift before the event reaches Scuttle.
	explicitRange := m.choosingRangeEnd
	m.choosingRangeEnd = false
	extend := extendRange || explicitRange
	start, anchored := index, false
	if extend && m.anchorKey != "" {
		for n, r := range rows {
			if r.Key == m.anchorKey {
				start = n
				anchored = true
				break
			}
		}
	}
	if explicitRange && (!anchored || !m.selected[m.anchorKey]) {
		m.status = "The starting checkbox is no longer selected in this view."
		return nil
	}
	if (!extend || !anchored) && !m.blocked(rows[index]) {
		m.anchorKey = rows[index].Key
	}
	m.dragSerial++
	m.drag = &dragSelection{rows: rows, base: copySelection(m.selected), start: start, selecting: extend || !m.selected[rows[index].Key], token: m.dragSerial}
	m.filterEditing = false
	m.extendDrag(index)
	return dragTick(m.dragSerial)
}
func (m *model) extendDrag(index int) {
	if m.drag == nil || len(m.drag.rows) == 0 {
		return
	}
	index = max(0, min(index, len(m.drag.rows)-1))
	m.focus = index
	// Recompute from the pre-gesture selection so shrinking or reversing a drag
	// restores rows outside its current range instead of leaving a painted trail.
	m.selected = copySelection(m.drag.base)
	for n := min(m.drag.start, index); n <= max(m.drag.start, index); n++ {
		r := m.drag.rows[n]
		if m.blocked(r) {
			continue
		}
		if m.drag.selecting {
			m.selected[r.Key] = true
		} else {
			delete(m.selected, r.Key)
		}
	}
	m.status = ""
}
func (m model) rowAt(x, y int) (int, bool) {
	_, regions := m.render()
	for _, r := range regions {
		if (r.Action == "row" || r.Action == "toggle") && y == r.Y && x >= r.X && x < r.X+r.W {
			var index int
			if _, err := fmt.Sscanf(r.Value, "%d", &index); err == nil {
				return index, true
			}
		}
	}
	return 0, false
}
func (m *model) moveDrag(autoScroll bool) {
	if m.drag == nil {
		return
	}
	_, regions := m.render()
	firstY, lastY, first, last := -1, -1, 0, 0
	for _, r := range regions {
		if r.Action == "toggle" {
			var index int
			fmt.Sscanf(r.Value, "%d", &index)
			if firstY < 0 || r.Y < firstY {
				firstY, first = r.Y, index
			}
			if r.Y > lastY {
				lastY, last = r.Y, index
			}
		}
	}
	if firstY < 0 {
		return
	}
	if autoScroll && m.hoverY < firstY && m.top > 0 {
		m.top--
		m.moveDrag(false)
		return
	}
	if autoScroll && m.hoverY > lastY && m.top+m.pageSize() < len(m.drag.rows) {
		m.top++
		m.moveDrag(false)
		return
	}
	if m.hoverY < firstY {
		m.extendDrag(first)
	} else if m.hoverY > lastY {
		m.extendDrag(last)
	} else if index, ok := m.rowAt(m.hoverX, m.hoverY); ok {
		m.extendDrag(index)
	}
}
func (m *model) selectVisible() {
	rows := m.visible()
	all := true
	count := 0
	for _, r := range rows {
		if !m.blocked(r) {
			count++
			if !m.selected[r.Key] {
				all = false
			}
		}
	}
	if count == 0 {
		m.status = "No selectable rows in this view."
		return
	}
	for _, r := range rows {
		if !m.blocked(r) {
			if all {
				delete(m.selected, r.Key)
			} else {
				m.selected[r.Key] = true
			}
		}
	}
	m.clamp()
}
func (m model) removalCommand() tea.Cmd {
	b, s, rs, p := m.backend, m.reviewSnapshot(), m.reviewRemovals(), m.protection
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		return removedMsg{Results: removeWithProtection(ctx, b, p, s, rs), Removals: rs, Snapshot: s}
	}
}

func (m model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.rowClick = rowClick{}
		m.finishDrag()
		m.resize = nil
		m.width = max(1, v.Width)
		m.height = max(1, v.Height)
		m.left = min(m.left, m.maxHorizontal())
		m.clamp()
	case loadedMsg:
		m.choosingRangeEnd = false
		m.rowClick = rowClick{}
		m.resize = nil
		m.finishDrag()
		m.busy = false
		if v.Err != nil {
			m.status = "Could not refresh: " + v.Err.Error()
			return m, nil
		}
		oldDaemon := m.snapshot.Daemon
		m.snapshot = v.Snapshot
		if oldDaemon != "" && oldDaemon != m.snapshot.Daemon {
			m.selected = map[string]bool{}
			m.detailKey = ""
			if m.panel == "details" {
				m.panel = ""
			}
			m.status = "Daemon changed; selection cleared."
		} else {
			m.status = ""
		}
		// Preserve the old row order before stable sorting so refreshes do not
		// shuffle ties or detach selections from their immutable ID/reference key.
		fresh := rowsFor(m.snapshot)
		bykey := map[string]Row{}
		for _, r := range fresh {
			bykey[r.Key] = r
		}
		ordered := []Row{}
		for _, r := range m.rows {
			if n, ok := bykey[r.Key]; ok {
				ordered = append(ordered, n)
				delete(bykey, r.Key)
			}
		}
		for _, r := range fresh {
			if _, ok := bykey[r.Key]; ok {
				ordered = append(ordered, r)
				delete(bykey, r.Key)
			}
		}
		m.rows = ordered
		applySort(m.rows, m.sorts)
		keys := map[string]bool{}
		for _, r := range m.rows {
			keys[r.Key] = !m.blocked(r)
		}
		for key := range m.selected {
			if !keys[key] {
				delete(m.selected, key)
			}
		}
		if !keys[m.anchorKey] {
			m.anchorKey = ""
		}
		if m.panel == "details" && m.detailKey != "" {
			if _, ok := m.detailsRow(); !ok {
				m.panel = ""
				m.detailKey = ""
				m.status = "Inspected reference no longer exists. Table refreshed."
			}
		}
		m.clamp()
	case removedMsg:
		m.lastRemovals = v.Removals
		m.lastSnapshot = v.Snapshot
		m.imageReview = nil
		m.finishDrag()
		m.results = v.Results
		m.reviewTab = ""
		m.panel = "results"
		m.panelOffset = 0
		m.busy = true
		m.status = "Refreshing after removal..."
		return m, loadCommand(m.backend, m.protection)
	case dragScrollMsg:
		if m.drag != nil && m.drag.token == v.token {
			m.moveDrag(true)
			return m, dragTick(v.token)
		}
	case tea.MouseMsg:
		m.hoverX, m.hoverY = v.X, v.Y
		if m.rowClick.key != "" && (v.Action == tea.MouseActionRelease || v.Action == tea.MouseActionMotion && v.Button == tea.MouseButtonLeft) && !nearClick(m.rowClick, v.X, v.Y) {
			m.rowClick = rowClick{}
		}
		if v.Action == tea.MouseActionPress && v.Button != tea.MouseButtonLeft {
			m.rowClick = rowClick{}
		}
		if m.resize != nil {
			if v.Action == tea.MouseActionRelease || v.Action == tea.MouseActionMotion && v.Button == tea.MouseButtonLeft {
				m.moveResize(v.X)
			}
			if v.Action == tea.MouseActionRelease || v.Action == tea.MouseActionMotion && v.Button != tea.MouseButtonLeft {
				m.resize = nil
			}
			return m, nil
		}
		if v.Action == tea.MouseActionRelease {
			if m.drag != nil {
				m.moveDrag(false)
				m.finishDrag()
				m.clamp()
			}
			return m, nil
		}
		if v.Action == tea.MouseActionMotion && m.drag != nil {
			if v.Button == tea.MouseButtonLeft {
				m.moveDrag(false)
			} else {
				m.finishDrag()
				m.clamp()
			}
			return m, nil
		}
		if v.Button == tea.MouseButtonWheelUp {
			m.rowClick = rowClick{}
			if m.panel != "" {
				m.scrollPanel(-3)
			} else {
				m.top = max(0, m.top-3)
			}
			if m.drag != nil {
				m.moveDrag(false)
			}
			return m, nil
		}
		if v.Button == tea.MouseButtonWheelDown {
			m.rowClick = rowClick{}
			if m.panel != "" {
				m.scrollPanel(1)
			} else {
				m.top += 3
				m.clamp()
			}
			if m.drag != nil {
				m.moveDrag(false)
			}
			return m, nil
		}
		if v.Action == tea.MouseActionPress && v.Button == tea.MouseButtonLeft {
			previousClick := m.rowClick
			m.rowClick = rowClick{}
			_, regions := m.render()
			for n := len(regions) - 1; n >= 0; n-- {
				r := regions[n]
				if v.Y == r.Y && v.X >= r.X && v.X < r.X+r.W {
					if r.Action == "modal" {
						return m, nil
					}
					if r.Action == "backdrop" {
						return m.action("close", "")
					}
					if r.Action == "row" {
						m.choosingRangeEnd = false
						var index int
						fmt.Sscanf(r.Value, "%d", &index)
						m.rowClick = previousClick
						m.focusRow(index, v.X, v.Y, time.Now())
						return m, nil
					}
					m.rowClick = rowClick{}
					if r.Action == "resize" {
						m.choosingRangeEnd = false
						var index int
						fmt.Sscanf(r.Value, "%d", &index)
						m.beginResize(index, v.X)
						return m, nil
					}
					if r.Action == "toggle" {
						var index int
						fmt.Sscanf(r.Value, "%d", &index)
						cmd := m.beginDrag(index, v.Shift || v.Ctrl)
						return m, cmd
					}
					return m.action(r.Action, r.Value)
				}
			}
		}
	case tea.KeyMsg:
		m.rowClick = rowClick{}
		m.resize = nil
		m.finishDrag()
		if m.choosingRangeEnd {
			switch v.String() {
			case "up", "k", "down", "j", "pgup", "pgdown":
				// Allow navigation to an off-screen endpoint.
			case " ":
				m.beginDrag(m.focus, false)
				m.finishDrag()
				m.clamp()
				return m, nil
			default:
				m.choosingRangeEnd = false
			}
		}
		if v.String() == "ctrl+c" {
			if m.busy {
				m.status = "Operation in progress; wait for its result."
				return m, nil
			}
			return m, tea.Quit
		}
		if m.panel == "filter" {
			m.filterKey(v)
			return m, nil
		}
		if m.filterEditing {
			switch v.Type {
			case tea.KeyEnter, tea.KeyEsc:
				m.filterEditing = false
			case tea.KeyBackspace:
				rs := []rune(m.filter)
				if len(rs) > 0 {
					m.filter = string(rs[:len(rs)-1])
				}
			default:
				if v.Type == tea.KeyRunes {
					m.filter += string(v.Runes)
				}
			}
			m.top = 0
			m.focus = 0
			m.clamp()
			return m, nil
		}
		if m.panel != "" {
			switch v.String() {
			case "tab", "shift+tab":
				if m.isRemovalPanel() {
					tabs := m.removalTabs()
					step := 1
					if v.String() == "shift+tab" {
						step = len(tabs) - 1
					}
					for i, tab := range tabs {
						if m.reviewTab == tab[1] {
							return m.action("review-tab", tabs[(i+step)%len(tabs)][1])
						}
					}
				}
			case "esc", "q":
				return m.action("close", "")
			case "up", "k":
				m.scrollPanel(-1)
			case "down", "j":
				m.scrollPanel(1)
			case "enter":
				if m.panel == "results" {
					return m.action("close", "")
				}
				if m.panel == "confirm" && !m.busy {
					return m.action("confirm", "")
				}
			}
			return m, nil
		}
		switch v.String() {
		case "q":
			if !m.busy {
				return m, tea.Quit
			}
		case "up", "k":
			m.focus--
			m.revealFocus()
		case "down", "j":
			m.focus++
			m.revealFocus()
		case "pgup":
			m.focus -= m.pageSize()
			m.revealFocus()
		case "pgdown":
			m.focus += m.pageSize()
			m.revealFocus()
		case "left", "h":
			m.left = max(0, m.left-12)
		case "right", "l":
			m.left = min(m.maxHorizontal(), m.left+12)
		case " ":
			if !m.busy {
				m.toggleRow(m.focus)
			}
		case "/":
			m.filterEditing = true
		case "r":
			return m.action("refresh", "")
		case "d":
			return m.action("review", "")
		case "enter":
			return m.action("details", "")
		}
	}
	return m, nil
}

func (m model) isRemovalPanel() bool { return m.panel == "confirm" || m.panel == "results" }

func (m *model) scrollPanel(delta int) {
	if m.isRemovalPanel() && m.fitsTable() {
		p := m.removalPage()
		limit := max(0, len(p.grid.lines)-p.bodyHeight)
		m.panelOffset = min(limit, max(0, min(m.panelOffset, limit)+delta))
		return
	}
	m.panelOffset = max(0, m.panelOffset+delta)
}

func (m model) action(action, value string) (tea.Model, tea.Cmd) {
	m.rowClick = rowClick{}
	m.finishDrag()
	if m.busy && action != "review-tab" && action != "close" && action != "scroll-up" && action != "scroll-down" {
		m.status = "Reading or updating Docker; controls resume when complete."
		return m, nil
	}
	switch action {
	case "range-end", "scroll-up", "scroll-down", "scroll-to", "left", "right":
	default:
		m.choosingRangeEnd = false
	}
	if action != "filter" {
		m.filterEditing = false
	}
	// Menu commands return to the inventory unless they open a column editor.
	if m.panel == "filters" || m.panel == "menu" {
		m.panel = ""
	}
	switch action {
	case "filters", "menu":
		m.panel = action
		m.panelOffset = 0
	case "column-filter":
		m.openColumnFilter(value)
	case "filter-op":
		m.draft.Op = value
		m.draft.Error = ""
		m.draft.Focus = 1
	case "filter-input":
		if value == "2" {
			m.draft.Focus = 2
		} else {
			m.draft.Focus = 1
		}
	case "filter-empty":
		if value == "2" {
			m.draft.B = ""
			m.draft.Focus = 2
		} else {
			m.draft.A = ""
			m.draft.Focus = 1
		}
		m.draft.Error = ""
	case "filter-status":
		next := []string{}
		found := false
		for _, s := range m.draft.Status {
			if s == value {
				found = true
			} else {
				next = append(next, s)
			}
		}
		if !found {
			next = append(next, value)
		}
		m.draft.Status = next
		m.draft.Error = ""
	case "filter-apply":
		f, err := compileFilter(m.draft)
		if err != nil {
			m.draft.Error = err.Error()
			break
		}
		m.setColumnFilter(f)
		m.panel = ""
		m.top = 0
		m.focus = 0
	case "filter-clear":
		m.clearColumnFilter(m.draft.Field)
		m.panel = ""
		m.top = 0
		m.focus = 0
	case "remove-filter":
		m.clearColumnFilter(value)
		m.top = 0
		m.focus = 0
	case "clear-filters":
		m.filters = nil
		m.filter = ""
		m.top = 0
		m.focus = 0
	case "quit":
		return m, tea.Quit
	case "refresh":
		m.busy = true
		m.status = "Reading Docker metadata..."
		return m, loadCommand(m.backend, m.protection)
	case "filter":
		m.filterEditing = true
	case "clear-filter":
		m.filter = ""
		m.filterEditing = false
		m.top = 0
		m.focus = 0
	case "mode":
		m.mode = value

		if value == "Selected" {
			// Show selected is the escape hatch for selections hidden by a
			// filter; it must reveal them rather than repeat that filter.
			m.filter = ""
		}
		m.top = 0
		m.focus = 0
	case "toggle-intermediates":
		m.showIntermediates = !m.showIntermediates

		m.top = 0
		m.focus = 0
	case "sort":
		m.sortBy(value)
	case "reset-sort":
		m.sorts = []sortKey{{"Name", false}, {"Date", false}}
		applySort(m.rows, m.sorts)
		m.top = 0
		m.focus = 0
	case "row":
		var n int
		fmt.Sscanf(value, "%d", &n)
		m.focus = n
	case "toggle":
		var n int
		fmt.Sscanf(value, "%d", &n)
		m.toggleRow(n)
	case "select-visible":
		m.selectVisible()
	case "range-end":
		m.choosingRangeEnd = !m.choosingRangeEnd && m.selected[m.anchorKey]
	case "clear-selection":
		m.selected = map[string]bool{}
		m.anchorKey = ""
	case "details":
		if len(m.visible()) > 0 {
			m.detailKey = m.visible()[m.focus].Key
			m.panel = "details"
			m.panelOffset = 0
		}
	case "toggle-protection":
		m.toggleProtection()
	case "remove-image":
		m.reviewFocusedImage()
	case "review":
		m.imageReview = nil
		if len(m.selected) == 0 {
			m.status = "Select at least one image/tag first."
			break
		}
		if m.snapshot.Builds > 0 {
			m.status = "Removal blocked: an active configured-builder build is listed."
			break
		}
		m.reviewTab = ""
		m.panel = "confirm"
		m.panelOffset = 0
	case "review-tab":
		if m.isRemovalPanel() && (value == "" || value == "exact" || value == "output" && m.panel == "results") {
			m.reviewTab = value
			m.panelOffset = 0
		}
	case "confirm":
		if m.panel == "confirm" && len(m.reviewRemovals()) > 0 && m.snapshot.Builds == 0 {
			m.busy = true
			m.status = "Removing reviewed references…"
			return m, m.removalCommand()
		}
	case "close":
		if m.busy && m.panel == "confirm" {
			break
		}
		m.detailKey = ""
		m.imageReview = nil
		m.panel = ""
		m.panelOffset = 0
	case "scroll-up":
		if m.panel != "" {
			m.scrollPanel(-5)
		} else {
			m.top = max(0, m.top-m.pageSize())
		}
	case "scroll-down":
		if m.panel != "" {
			m.scrollPanel(5)
		} else {
			m.top += m.pageSize()
			m.clamp()
		}
	case "scroll-to":
		var offset int
		fmt.Sscanf(value, "%d", &offset)
		m.top = max(0, offset)
	case "fit-columns":
		m.columnWidths = nil
		m.resize = nil
		m.left = 0
		m.status = ""
	case "left":
		m.left = max(0, m.left-16)
	case "right":
		m.left = min(m.maxHorizontal(), m.left+16)
	}
	m.clamp()
	return m, nil
}

// Only plain sanitized content enters the grid; styles are applied after cell
// clipping so long Docker output cannot break hitboxes or inject terminal codes.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}
func cut(s string, width int) string {
	if width <= 0 {
		return ""
	}
	s = clean(s)
	out := ""
	w := 0
	for _, r := range s {
		n := lipgloss.Width(string(r))
		if w+n > width {
			break
		}
		out += string(r)
		w += n
	}
	return out
}
func pad(s string, w int) string {
	s = cut(s, w)
	return s + strings.Repeat(" ", max(0, w-lipgloss.Width(s)))
}
func window(s string, offset, width int) string {
	start := 0
	out := ""
	used := 0
	for _, r := range s {
		n := lipgloss.Width(string(r))
		if start < offset {
			start += n
			continue
		}
		if used+n > width {
			break
		}
		out += string(r)
		used += n
	}
	return pad(out, width)
}
func size(n int64) string {
	if n < 1000 {
		return fmt.Sprintf("%dB", n)
	}
	if n < 1e6 {
		return fmt.Sprintf("%.1fkB", float64(n)/1e3)
	}
	if n < 1e9 {
		return fmt.Sprintf("%.1fMB", float64(n)/1e6)
	}
	return fmt.Sprintf("%.1fGB", float64(n)/1e9)
}
func age(t, now time.Time) string {
	d := now.Sub(t).Hours() / 24
	if d < 1 {
		return fmt.Sprintf("%.0fh", max(0, now.Sub(t).Hours()))
	}
	return fmt.Sprintf("%.1fd", d)
}

func (m model) detailsLines() []string {
	r, ok := m.detailsRow()
	if !ok {
		return []string{"No image selected."}
	}
	kind := string(r.Image.Kind)
	if kind == "" {
		kind = "unknown"
	}
	lines := []string{
		r.Ref, r.Image.ID,
		"Created   " + r.Image.Created.Local().Format(time.RFC3339) + " · " + age(r.Image.Created, time.Now()) + " old",
		"Size      " + size(r.Image.Size) + " nominal · " + kind,
	}
	if len(r.Image.Tags) > 1 {
		lines = append(lines, "", "All tags:")
		lines = append(lines, r.Image.Tags...)
	}
	if len(r.Image.Digests) > 0 {
		lines = append(lines, "", "Digests:")
		lines = append(lines, r.Image.Digests...)
	}
	if len(r.Containers) == 0 {
		lines = append(lines, "Containers   None")
	} else {
		lines = append(lines, "Containers:")
		for _, c := range r.Containers {
			lines = append(lines, c.Name+" ["+c.Status+"] "+c.ID)
		}
	}
	lines = append(lines, "", "Build consumers and reclaimable space are unknown.")
	if m.snapshot.ImageWarning != "" {
		lines = append(lines, m.snapshot.ImageWarning)
	}
	return lines
}
func wrapLines(lines []string, width int) []string {
	var out []string
	for _, line := range lines {
		line = clean(line)
		if line == "" {
			out = append(out, "")
			continue
		}
		for lipgloss.Width(line) > width {
			part := cut(line, width)
			if part == "" {
				break
			}
			out = append(out, part)
			line = strings.TrimPrefix(line, part)
		}
		out = append(out, line)
	}
	return out
}
func (m model) View() string {
	if m.frame != nil {
		return m.frame.text
	}
	view, _ := m.render()
	return view
}
