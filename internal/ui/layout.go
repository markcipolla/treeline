package ui

// Main-screen layouts, by terminal width. A narrow terminal gets the issues
// table on its own; as the space grows the work panes join it, first stacked
// under a full-width issues strip, then as columns of their own. The ide pane
// sits between claude and git wherever the work panes show.
//
//	layTable   layStack          layCols                 layFour
//	┌──────┐   ┌────────────┐   ┌────┬────┬───┬────┐   ┌───┬───┬───┬───┬───┐
//	│issues│   │   issues   │   │    │    │   │git │   │   │   │   │   │   │
//	│      │   ├────┬───┬───┤   │iss.│cld.│ide├────┤   │is.│cl.│ide│git│sh.│
//	│      │   │cld.│ide│git│   │    │    │   │shl │   │   │   │   │   │   │
//	└──────┘   │    │   ├───┤   └────┴────┴───┴────┘   └───┴───┴───┴───┴───┘
//	           │    │   │shl│
//	           └────┴───┴───┘
const (
	layTable = iota // just the issues table
	layStack        // issues strip on top, claude | git over shell below
	layCols         // issues | claude | git over shell
	layFour         // issues | claude | git | shell
)

// Width thresholds between the layouts. Each step has to leave every column
// wide enough to be worth having: the issues grid needs ~50 columns before it
// starts shedding cells, and a terminal pane below ~50 is uncomfortable for
// claude and for a shell alike.
const (
	minPanels = 110 // claude, ide and git fit beside the issues strip
	minCols   = 180 // ...and the issues list fits beside them
	minFour   = 280 // ...and the shell earns a column of its own
)

// Grid geometry. KEY, PRIORITY, GIT, CI, ASSIGNEE and REPO are fixed width;
// TITLE and WORKTREE are elastic, with a floor they will not go below and a
// target they stop growing at. setTableLayout fits these to the space it has,
// shedding columns from the widest-to-least-useful end; gridFullWidth is the
// width at which it sheds nothing.
const (
	gridPad = 3 // each cell: 1-char divider + 1 padding on both sides

	colKeyW, colPriW, colGitW, colCiW = 10, 8, 10, 3
	colAsgW, repoMax                  = 14, 14
	colPrW                            = 6 // "#12345"
	titleMin, titleWant               = 12, 28
	wtMin, wtWant                     = 8, 15

	// below this the grid is a column beside the work panes (or a toy
	// terminal), and TITLE has to be bought out of the cells around it
	narrowGrid = 80

	// minWorkCol is the narrowest a work pane is worth showing at: below this
	// a shell wraps everything and a diff is unreadable. workFloor is what
	// protects it — the focused issues column stops growing before any work
	// column's share of the rest would drop under it.
	minWorkCol = 34
)

// filterShown reports whether the filter input takes a line above the panes:
// while it has focus, and after, for as long as a filter is set.
func (m Model) filterShown() bool { return m.filtering || m.filterInput.Value() != "" }

// filterRows is the height the filter line costs the panes below it.
func (m Model) filterRows() int {
	if m.filterShown() {
		return 1
	}
	return 0
}

func (m Model) layoutMode() int {
	switch {
	case m.width >= minFour:
		return layFour
	case m.width >= minCols:
		return layCols
	case m.width >= minPanels:
		return layStack
	}
	return layTable
}

// threePane reports whether the terminal is wide enough for the work panes to
// show at all, whichever way they are arranged.
func (m Model) threePane() bool { return m.layoutMode() != layTable }

// columnLayout reports whether the issues list is a column beside the work
// panes rather than a strip above them. As a column it is always full height,
// so it never collapses to a single line the way the strip does — it widens
// on focus instead (see issuesColWidth).
func (m Model) columnLayout() bool { return m.layoutMode() >= layCols }

// box is a pane's rendered size, borders included.
type box struct{ w, h int }

// layout is the main screen's geometry: the box each pane is drawn in. Every
// piece of the panel layout measures itself from here — the renderer, the
// resize of the embedded terminals, and the mouse handlers that need to know
// which cell a click landed on.
type layout struct {
	mode                           int
	issues, claude, ide, git, term box
}

func (m Model) layout() layout {
	l := layout{mode: m.layoutMode()}
	w := m.width - docStyle.GetHorizontalFrameSize()
	if w < 40 {
		w = 40
	}
	// doc frame, header + divider, help, spare
	avail := m.height - 6 - m.filterRows()
	if avail < 12 {
		avail = 12
	}

	if l.mode == layTable {
		h := m.height - docStyle.GetVerticalFrameSize() - 4 - m.filterRows()
		if h < 3 {
			h = 3
		}
		l.issues = box{w, h}
		return l
	}
	bandH := avail
	if l.mode == layStack {
		var topH int
		topH, bandH = stackHeights(avail, m.pane == paneIssues)
		l.issues = box{w, topH}
	}
	spec, _ := m.bandSpec()
	cols := m.bandCols(w)
	for i, c := range spec {
		if len(c) == 2 { // git over shell
			gitH, termH := splitRight(bandH)
			*l.of(c[0]) = box{cols[i], gitH}
			*l.of(c[1]) = box{cols[i], termH}
		} else {
			*l.of(c[0]) = box{cols[i], bandH}
		}
	}
	// a hidden pane isn't drawn, but its sessions and widgets still get
	// sized from here: claude's box keeps them sane until it shows again
	for _, p := range []int{paneIDE, paneDiff, paneTerm} {
		if !m.paneShown(p) {
			*l.of(p) = l.claude
		}
	}
	return l
}

// bandCols is the main band's column widths for the current mode: the
// percentage split, then whatever seams the user has dragged applied on top
// (dragSeamTo), no column pressed under minDragCol. In the stacked layout
// the band is the work panes under the issues strip; in the column layouts
// the issues list is its first column.
func (m Model) bandCols(w int) []int {
	spec, wts := m.bandSpec()
	if spec == nil {
		return nil
	}
	cols := make([]int, len(spec))
	from, rest := 0, w
	switch m.layoutMode() {
	case layCols:
		cols[0] = m.issuesColWidth(clampW(w*32/100, 50, 72), w)
		from, rest = 1, w-cols[0]
	case layFour:
		cols[0] = m.issuesColWidth(clampW(w*26/100, 50, 64), w)
		from, rest = 1, w-cols[0]
	}
	sum := 0
	for _, x := range wts {
		sum += x
	}
	left := rest
	for i := from; i < len(cols)-1; i++ {
		cols[i] = rest * wts[i] / sum
		left -= cols[i]
	}
	cols[len(cols)-1] = left
	for b, d := range m.seamDrag[m.layoutMode()] {
		if b >= len(cols)-1 {
			break
		}
		d = clampSeam(d, cols[b], cols[b+1])
		cols[b] += d
		cols[b+1] -= d
	}
	return cols
}

// bandWidth is the width bandCols divides up — the terminal less the doc
// frame, floored the way layout() floors it.
func (m Model) bandWidth() int {
	w := m.width - docStyle.GetHorizontalFrameSize()
	if w < 40 {
		w = 40
	}
	return w
}

// minDragCol is as narrow as a dragged seam may press a column: past this a
// pane is a sliver of border with nothing readable inside.
const minDragCol = 24

// clampSeam holds a seam's offset to what its two columns can trade.
func clampSeam(d, left, right int) int {
	if left+right < 2*minDragCol {
		return 0 // nothing to trade at this width
	}
	if d > right-minDragCol {
		d = right - minDragCol
	}
	if d < minDragCol-left {
		d = minDragCol - left
	}
	return d
}

// stackHeights splits the vertical space in the stacked layout: the issues
// strip on top is one line when unfocused and half the screen when focused;
// the work panes share what remains below.
func stackHeights(avail int, issuesFocused bool) (topH, bottomH int) {
	topH = 3 // border + summary line + border
	if issuesFocused {
		topH = avail / 2
		if topH < 8 {
			topH = 8
		}
	}
	bottomH = avail - topH
	if bottomH < 5 {
		bottomH = 5
		topH = avail - bottomH
		if topH < 3 {
			topH = 3
		}
	}
	return topH, bottomH
}

// splitRight divides a column between the git pane and the shell below it.
// Both need their chrome — two borders, a title and its rule — before any
// content shows, so on a column too short for the preferred split they halve
// what there is rather than one of them squeezing the other out of existence.
func splitRight(h int) (gitH, termH int) {
	const minPane = 5
	gitH = h * 3 / 5
	if gitH < 8 {
		gitH = 8
	}
	termH = h - gitH
	if termH < 6 {
		termH = 6
		gitH = h - termH
	}
	if gitH < minPane || termH < minPane {
		gitH = h / 2
		termH = h - gitH
	}
	return gitH, termH
}

// issuesColWidth is the issues column's width in a column layout. Unfocused
// it keeps base, a share of the terminal; focused it grows towards whatever
// the grid needs to show every column, so selecting the list stops truncating
// titles and dropping cells. The cap is what keeps the work panes usable —
// the point is to read the list, not to lose the panes — so on a terminal too
// narrow to afford the whole grid the list grows as far as it can and still
// sheds the rest.
func (m Model) issuesColWidth(base, w int) int {
	if m.pane != paneIssues {
		return base
	}
	room := w - m.workFloor()
	if room < base {
		room = base // a terminal this tight has nothing to lend
	}
	return clampW(m.gridFullWidth(), base, room)
}

// workFloor is the band the work panes cannot spare: enough that the smallest
// column share stays at minWorkCol once the rest is divided up.
func (m Model) workFloor() int {
	_, wts := m.bandSpec()
	sum, least := 0, 100
	for _, x := range wts {
		if x > 0 { // the issues column's 0: it isn't a work pane
			sum += x
			least = min(least, x)
		}
	}
	return (minWorkCol*sum + least - 1) / least
}

// paneShown reports whether a pane is drawn: the ide, git and shell panes can
// each be hidden (config panes, or a toggle on the issues list) and their
// space goes to the panes that remain.
func (m Model) paneShown(p int) bool { return !m.hidden[p] }

// bandSpec is the main band's columns for the current mode — the panes
// stacked in each, top first — and each column's share of the width the
// issues column leaves (the issues column itself is sized by issuesColWidth,
// so its share is 0). Hidden panes drop out and the rest split their room.
func (m Model) bandSpec() (cols [][]int, wts []int) {
	add := func(wt int, panes ...int) {
		var shown []int
		for _, p := range panes {
			if m.paneShown(p) {
				shown = append(shown, p)
			}
		}
		if len(shown) > 0 {
			cols = append(cols, shown)
			wts = append(wts, wt)
		}
	}
	switch m.layoutMode() {
	case layStack:
		add(36, paneClaude)
		add(32, paneIDE)
		add(32, paneDiff, paneTerm)
	case layCols:
		add(0, paneIssues)
		add(38, paneClaude)
		add(30, paneIDE)
		add(32, paneDiff, paneTerm)
	case layFour:
		add(0, paneIssues)
		add(28, paneClaude)
		add(26, paneIDE)
		add(24, paneDiff)
		add(22, paneTerm)
	}
	return cols, wts
}

// of is the box a pane is drawn in.
func (l *layout) of(p int) *box {
	switch p {
	case paneClaude:
		return &l.claude
	case paneIDE:
		return &l.ide
	case paneDiff:
		return &l.git
	case paneTerm:
		return &l.term
	}
	return &l.issues
}
