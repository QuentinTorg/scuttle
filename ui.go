package main

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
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
	pendingG                        bool
	headerField                     string
	loadContext                     context.Context
	cancelLoad                      context.CancelFunc
	loadDone                        chan struct{}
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
	ctx, cancel := context.WithCancel(context.Background())
	return model{loadContext: ctx, cancelLoad: cancel, loadDone: make(chan struct{}), backend: b, protection: newProtectionStore(""), selected: map[string]bool{}, width: 120, height: 30,
		mode: "All", sorts: defaultSort(), busy: true, status: "Reading Docker metadata... (q to quit)", hoverX: -1, hoverY: -1, demo: demo}
}
func (m model) Init() tea.Cmd {
	// Request distinct Shift+Enter reporting inside the alternate screen.
	fmt.Print(ansi.PushKittyKeyboard(ansi.KittyDisambiguateEscapeCodes))
	// XTSHIFTESCAPE asks supporting terminals to forward Shift+mouse events
	// instead of reserving the gesture for native text selection.
	fmt.Print("\x1b[>1s")
	return m.loadCommand()
}

func (m model) loadCommand() tea.Cmd {
	return func() tea.Msg {
		defer close(m.loadDone)
		ctx, cancel := context.WithTimeout(m.loadContext, 60*time.Second)
		defer cancel()
		if err := m.protection.refresh(); err != nil {
			return loadedMsg{Err: fmt.Errorf("cannot load protection: %w", err)}
		}
		s, err := m.backend.Load(ctx)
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
func defaultSort() []sortKey {
	return []sortKey{{Field: "Age"}}
}

func isTimeSort(field string) bool {
	return field == "Age" || field == "Date"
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
		return a.Image.Created.Compare(b.Image.Created)
	case "Age":
		return b.Image.Created.Compare(a.Image.Created)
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
	// Created and Age describe one timestamp in opposite directions. Switching
	// labels preserves chronology, while a second click on the same label flips it.
	primary := sortKey{Field: field, Desc: field == "Date"}
	keys := []sortKey{primary}
	for i, k := range m.sorts {
		switch {
		case k.Field == field:
			if i == 0 {
				keys[0].Desc = !k.Desc
			} else if isTimeSort(field) {
				keys[0].Desc = k.Desc
			}
		case isTimeSort(field) && isTimeSort(k.Field):
			keys[0].Desc = !k.Desc
		default:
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
func (m *model) moveDrag(autoScroll bool) {
	if m.drag == nil {
		return
	}
	_, regions := m.render()
	var first, last, target *region
	for i := range regions {
		r := &regions[i]
		// Row hitboxes span both the checkbox and body, in display order.
		if r.Action != "row" {
			continue
		}
		if first == nil {
			first = r
		}
		last = r
		if r.Y == m.hoverY && m.hoverX >= r.X && m.hoverX < r.X+r.W {
			target = r
		}
	}
	if first == nil {
		return
	}
	switch {
	case m.hoverY < first.Y:
		if autoScroll && m.top > 0 {
			m.top--
			m.moveDrag(false)
			return
		}
		target = first
	case m.hoverY > last.Y:
		if autoScroll && m.top+m.pageSize() < len(m.drag.rows) {
			m.top++
			m.moveDrag(false)
			return
		}
		target = last
	}
	if target != nil {
		if index, err := strconv.Atoi(target.Value); err == nil {
			m.extendDrag(index)
		}
	}
}
func (m *model) selectVisible() {
	rows := m.visible()
	all := m.allSelectableChecked(rows)
	anySelectable := false
	for _, r := range rows {
		if m.blocked(r) {
			continue
		}
		anySelectable = true
		if all {
			delete(m.selected, r.Key)
		} else {
			m.selected[r.Key] = true
		}
	}
	if !anySelectable {
		m.status = "No selectable rows in this view."
		return
	}
	m.clamp()
}

// Run one reviewed image at a time so slow requests cannot consume the
// timeout for the rest of the batch. The UI stays responsive between results.
type removalProgress struct{ batch removedMsg }

func (m model) removalCommand(batch removedMsg) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		i := len(batch.Results)
		target := batch.Removals[i]
		results := removeWithProtection(ctx, m.backend, m.protection, batch.Snapshot, []Removal{target})
		result := Result{Label: shortID(target.ID), Detail: "No result returned."}
		if len(results) == 1 {
			result = results[0]
		}
		if !result.OK && ctx.Err() == context.DeadlineExceeded {
			result.Detail = "Timed out after 5 minutes. Check the refreshed inventory before retrying."
		}
		batch.Results = append(batch.Results, result)
		if len(batch.Results) < len(batch.Removals) {
			return removalProgress{batch}
		}
		return batch
	}
}

func (m *model) syncRows() {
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
		if m.headerField != "" {
			m.moveHeader(0)
		}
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
		m.syncRows()
		if m.panel == "details" && m.detailKey != "" {
			if _, ok := m.detailsRow(); !ok {
				m.panel = ""
				m.detailKey = ""
				m.status = "Inspected reference no longer exists. Table refreshed."
			}
		}
		m.clamp()
	case removalProgress:
		m.results = v.batch.Results
		return m, m.removalCommand(v.batch)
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
		m.status = "Refreshing image list…"
		// Reflect confirmed successes before a slow remote inventory read.
		// The full refresh also reconciles partial failures and concurrent changes.
		var completed []Removal
		for i, removal := range v.Removals {
			if i < len(v.Results) && v.Results[i].OK {
				completed = append(completed, removal)
			}
		}
		if len(completed) > 0 {
			m.snapshot.Images = remainingImages(m.snapshot.Images, completed)
			m.syncRows()
			m.clamp()
		}
		m.loadDone = make(chan struct{})
		return m, m.loadCommand()
	case dragScrollMsg:
		if m.drag != nil && m.drag.token == v.token {
			m.moveDrag(true)
			return m, dragTick(v.token)
		}
	case tea.MouseMsg:
		if v.Action == tea.MouseActionPress {
			m.headerField = ""
			m.pendingG = false
		}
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
		if v.Button == tea.MouseButtonWheelUp || v.Button == tea.MouseButtonWheelDown {
			m.rowClick = rowClick{}
			if m.panel != "" {
				if v.Button == tea.MouseButtonWheelUp {
					m.scrollPanel(-3)
				} else {
					m.scrollPanel(1)
				}
				return m, nil
			}
			if v.Button == tea.MouseButtonWheelUp {
				m.top = max(0, m.top-3)
			} else {
				m.top += 3
				m.clamp()
			}
			if m.drag != nil {
				m.moveDrag(false)
			} else {
				m.focusPointerRow(true)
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
		m.hoverX, m.hoverY = -1, -1
		key := v.String()
		if m.pendingG && key == "g" {
			key = "gg"
		}
		m.pendingG = false
		m.rowClick = rowClick{}
		m.resize = nil
		m.finishDrag()
		if m.choosingRangeEnd {
			switch key {
			case "up", "k", "down", "j", "pgup", "pgdown", "g", "gg", "G":
				// Allow navigation to an off-screen endpoint.
			case " ", "enter", "alt+enter", "V":
				// Complete the pending range in the table handler.
			default:
				m.choosingRangeEnd = false
			}
		}
		if key == "ctrl+c" {
			return m.quit()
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
			switch key {
			case "tab", "shift+tab":
				if m.isRemovalPanel() {
					tabs := m.removalTabs()
					step := 1
					if key == "shift+tab" {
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
		if m.headerField != "" {
			switch key {
			case "left", "h":
				m.moveHeader(-1)
				return m, nil
			case "right", "l":
				m.moveHeader(1)
				return m, nil
			case "enter":
				return m.action("sort", m.headerField)
			case "down", "j", "esc", "gg":
				m.headerField = ""
				m.revealFocus()
				return m, nil
			case "up", "k", " ", "V", "alt+enter", "i":
				// Row actions require leaving the header first.
				return m, nil
			default:
				m.headerField = ""
			}
		}
		switch key {
		case "q":
			return m.quit()
		case "g":
			m.pendingG = true
		case "gg":
			m.focus = 0
			m.revealFocus()
		case "G":
			m.focus = max(0, len(m.visible())-1)
			m.revealFocus()
		case "up", "k":
			if m.focus == 0 && m.top == 0 && m.fitsTable() {
				m.choosingRangeEnd = false
				m.headerField = m.sorts[0].Field
				m.moveHeader(0)
				return m, nil
			}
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
		case " ", "enter", "alt+enter", "V":
			if m.busy {
				return m, nil
			}
			if m.choosingRangeEnd || key == "alt+enter" || key == "V" {
				m.beginDrag(m.focus, true)
				m.finishDrag()
				m.clamp()
			} else {
				m.toggleRow(m.focus)
			}
		case "/":
			m.filterEditing = true
		case "r":
			return m.action("refresh", "")
		case "d":
			return m.action("review", "")
		case "i":
			return m.action("details", "")
		}
	}
	return m, nil
}

func (m model) quit() (tea.Model, tea.Cmd) {
	if m.busy && m.panel == "confirm" {
		m.status = "Removal in progress. Wait for its result."
		return m, nil
	}
	m.cancelLoad()
	if !m.busy {
		return m, tea.Quit
	}
	// Give CommandContext time to reap the Docker CLI before the TUI exits.
	return m, func() tea.Msg {
		select {
		case <-m.loadDone:
		case <-time.After(500 * time.Millisecond):
		}
		return tea.Quit()
	}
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
		return m.quit()
	case "refresh":
		m.busy = true
		m.status = "Reading Docker metadata... (q to quit)"
		m.loadDone = make(chan struct{})
		return m, m.loadCommand()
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
		m.sorts = defaultSort()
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
	case "retry":
		if pending := m.retryTargets(); len(pending) > 0 {
			m.imageReview = &imageReview{removals: pending, snapshot: m.snapshot, retry: true}
			m.panel, m.reviewTab, m.panelOffset = "confirm", "", 0
		}
	case "confirm":
		if m.panel == "confirm" && len(m.reviewRemovals()) > 0 && m.snapshot.Builds == 0 {
			m.busy = true
			m.status = "Removing reviewed references…"
			m.results = nil
			return m, m.removalCommand(removedMsg{Snapshot: m.reviewSnapshot(), Removals: m.reviewRemovals()})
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
		m.focusPointerRow(true)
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
