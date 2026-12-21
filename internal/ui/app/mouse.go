package app

import (
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/theduman/sqldiode/internal/tuikit/grid"
	"github.com/theduman/sqldiode/internal/tuikit/picker"
)

const doubleClickWindow = 400 * time.Millisecond

func (m *Model) handleMouse(msg tea.MouseMsg) tea.Cmd {
	mm := msg.Mouse()
	switch msg.(type) {
	case tea.MouseClickMsg:
		m.forgetQuit()
		return m.click(mm)
	case tea.MouseWheelMsg:
		return m.wheel(mm)
	case tea.MouseMotionMsg:
		if m.dragging {
			m.sideW = max(16, min(mm.X+1, m.width/2))
		}
	case tea.MouseReleaseMsg:
		m.dragging = false
	}
	return nil
}

func (m *Model) isDouble(x, y int) bool {
	now := m.opts.Now()
	d := now.Sub(m.lastClick.at) < doubleClickWindow && m.lastClick.y == y && abs(m.lastClick.x-x) <= 1
	m.lastClick.at, m.lastClick.x, m.lastClick.y = now, x, y
	if d {
		m.lastClick.at = time.Time{} // a third click starts a new pair
	}
	return d
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func (m *Model) click(mm tea.Mouse) tea.Cmd {
	x, y := mm.X, mm.Y
	double := false
	if mm.Button == tea.MouseLeft {
		double = m.isDouble(x, y)
	}

	if m.popup != nil {
		return m.popupClick(mm, double)
	}
	if m.mode == modeWhere || m.mode == modeOrder {
		if r := m.compRect(); m.comp.open && r.contains(x, y) {
			if i := m.comp.top + y - r.y - 1; i >= 0 && i < len(m.comp.items) {
				m.acceptComp(i)
				if b := m.editBuffer(); b != nil {
					m.updateComp(b, false)
				}
			}
			return nil
		}
		if y != m.mainRect().y {
			m.mode = modeNormal // clicking away discards the unapplied text
		}
	}
	m.keyState.Reset()
	m.whichKey = false

	if y == tabsY {
		for _, it := range m.tabLayout() {
			if x < it.x0 || x >= it.x1 {
				continue
			}
			switch {
			case it.idx < 0 && mm.Button == tea.MouseLeft:
				return m.openTablePicker()
			case it.idx >= 0 && mm.Button == tea.MouseMiddle:
				m.closeBuffer(it.idx)
			case it.idx >= 0 && mm.Button == tea.MouseLeft:
				m.switchTo(it.idx)
			}
			return nil
		}
		return nil
	}
	if mm.Button != tea.MouseLeft {
		return nil
	}

	if sr := m.sideRect(); m.sideVisible && sr.contains(x, y) {
		if x >= m.sideW-1 {
			m.dragging = true
			return nil
		}
		row := y - bodyTop - 1 // first sidebar line is the connection title
		if row < 0 {
			m.openConnPicker()
			return nil
		}
		nodes := m.sideNodes()
		idx := m.sideTop + row
		if idx >= len(nodes) {
			return nil
		}
		m.focusSide = true
		m.sideCursor = idx
		nd := nodes[idx]
		iconX := nd.depth*2 + 1
		switch {
		case nd.kind == nodeTable && x >= iconX && x < iconX+2:
			return m.toggleNode(nd) // the ▸ arrow expands columns
		case nd.kind == nodeConn || nd.kind == nodeSchema:
			return m.toggleNode(nd)
		case nd.kind == nodeTable:
			return m.activateNode(nd, false)
		}
		return nil
	}

	mr := m.mainRect()
	if !mr.contains(x, y) {
		return nil
	}
	m.focusSide = false
	b := m.curBuf()
	if b == nil || b.Kind != kindData {
		return nil
	}
	if y == mr.y {
		l := m.layoutBar(b, mr.w)
		rx := x - mr.x
		editing := (m.mode == modeWhere || m.mode == modeOrder) && m.editBuf == b.ID
		switch {
		case l.pagerX >= 0 && rx == l.pagerX:
			return m.page(b, -1)
		case l.pagerX >= 0 && rx == l.pagerX+2:
			return m.page(b, 1)
		case l.pagerX >= 0 && rx >= l.orderX+l.orderW:
			return nil // the row range
		case l.whereClear >= 0 && rx >= l.whereClear && rx < l.whereClear+2:
			return m.applyWhere(b, "")
		case l.orderClear >= 0 && rx >= l.orderClear && rx < l.orderClear+2:
			return m.applyOrder(b, "")
		case rx < l.orderX:
			if editing {
				m.saveDraft()
				m.switchField(modeWhere)
			} else {
				m.startEdit(b, modeWhere)
			}
		default:
			if editing {
				m.saveDraft()
				m.switchField(modeOrder)
			} else {
				m.startEdit(b, modeOrder)
			}
		}
		return nil
	}
	gr := m.gridRect()
	p := m.gridParams(b)
	g := grid.Layout(p)
	row, ok := g.RowAt(y-gr.y, b.Top, len(b.Rows))
	if !ok {
		return nil
	}
	col, ok := g.ColumnAt(x - gr.x)
	if !ok {
		if row < 0 || x-gr.x > g.RowNumW {
			return nil
		}
		col = b.CurCol // click on the row number selects the row
	}
	if row < 0 {
		return m.toggleSort(b, col)
	}
	b.CurRow, b.CurCol = row, col
	if double && len(b.Rows) > 0 {
		m.popup = &recordPopup{bufID: b.ID}
	}
	return nil
}

func (m *Model) popupClick(mm tea.Mouse, double bool) tea.Cmd {
	r := m.popupRect()
	x, y := mm.X, mm.Y
	if f, ok := m.popup.(*connForm); ok {
		// never close the form by a stray click: it would lose the input
		if r.contains(x, y) && mm.Button == tea.MouseLeft {
			f.click(y - r.y)
		}
		return nil
	}
	if !r.contains(x, y) {
		m.popup = nil
		return nil
	}
	if mm.Button != tea.MouseLeft {
		return nil
	}
	switch p := m.popup.(type) {
	case *pickerPopup:
		if p.p.ClickRow(y - r.y - picker.ListTop) {
			it, _ := p.p.Selected()
			return m.pickerChoose(p, it)
		}
	case *helpPopup:
		m.helpClick(p, y-r.y-1)
	}
	return nil
}

func (m *Model) wheel(mm tea.Mouse) tea.Cmd {
	up := mm.Button == tea.MouseWheelUp
	down := mm.Button == tea.MouseWheelDown
	horizontal := mm.Button == tea.MouseWheelLeft || mm.Button == tea.MouseWheelRight || mm.Mod.Contains(tea.ModShift)
	d := 3
	if up || mm.Button == tea.MouseWheelLeft {
		d = -3
	}
	if m.popup != nil {
		switch p := m.popup.(type) {
		case *pickerPopup:
			p.p.Scroll(d)
		case *textPopup:
			p.scroll = max(p.scroll+d, 0)
		case *helpPopup:
			m.helpMove(p, d)
		case *recordPopup:
			p.scroll = max(p.scroll+d, 0)
		}
		return nil
	}
	if (m.mode == modeWhere || m.mode == modeOrder) && m.comp.open {
		m.moveComp(d / 3)
		return nil
	}
	if !up && !down && !horizontal {
		return nil
	}
	if mm.Y == tabsY {
		m.tabLeft = max(m.tabLeft+d, 0) // tabLayout keeps it within the strip
		return nil
	}
	if sr := m.sideRect(); m.sideVisible && sr.contains(mm.X, mm.Y) {
		nodes := m.sideNodes()
		m.sideCursor += d
		m.clampSide(nodes)
		return nil
	}
	b := m.curBuf()
	if b == nil {
		return nil
	}
	if b.Kind != kindData {
		m.textScroll(b, "text.down", d)
		return nil
	}
	if horizontal {
		step := 1
		if d < 0 {
			step = -1
		}
		b.CurCol = max(0, min(b.CurCol+step, len(b.Cols)-1))
		return nil
	}
	return m.moveRows(b, d)
}
