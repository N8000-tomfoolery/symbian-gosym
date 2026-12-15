package main

import (
	"fmt"
	"strings"
	"time"

	"gosym/symbian"
	"gosym/symbian/metrics"
	"gosym/symbian/ui"
)

// Menu commands.
const (
	cmdRefresh = 1
	cmdByName  = 2
	cmdByCPU   = 3
	cmdByHeap  = 4
	cmdDetails = 5
	cmdAll     = 6
)

// The app: an overview (one row per program) and a details view of one program. All UI calls come from this
// goroutine.
type gui struct {
	app    *ui.App
	s      *sampler
	ps     []program // last sample, in display order
	order  int
	detail uint32 // PID in the details view, 0 in the overview
	selPID uint32 // highlighted program in the overview (kept across refreshes and sorting)
	all    bool   // details: all metrics
	err    error
}

func run(app *ui.App, s *sampler, every time.Duration) error {
	g := &gui{app: app, s: s, order: byName}
	g.refresh()
	g.overview()
	tick := time.After(every)
	for {
		select {
		case <-tick:
			g.refresh()
			g.show()
			tick = time.After(every)
		case ev, ok := <-app.Events():
			if !ok {
				return nil
			}
			if done := g.handle(ev); done {
				return nil
			}
		}
	}
}

func (g *gui) refresh() {
	g.ps, g.err = g.s.sample()
	sortPrograms(g.ps, g.order)
}

func (g *gui) find(pid uint32) *program {
	for i := range g.ps {
		if g.ps[i].PID == pid {
			return &g.ps[i]
		}
	}
	return nil
}

func (g *gui) show() {
	if g.detail != 0 {
		g.showDetail()
	} else {
		g.showOverview()
	}
}

// handle reacts to one event; true ends the app.
func (g *gui) handle(ev ui.Event) bool {
	switch ev.Kind {
	case ui.Exit:
		return true
	case ui.Back:
		g.overview()
	case ui.Select:
		if g.detail == 0 && ev.Index >= 0 && ev.Index < len(g.ps) {
			g.selPID = g.ps[ev.Index].PID
		}
	case ui.Open:
		if g.detail == 0 && ev.Index >= 0 && ev.Index < len(g.ps) {
			g.details(g.ps[ev.Index].PID)
		}
	case ui.Command:
		switch ev.ID {
		case cmdRefresh:
			g.refresh()
			g.show()
		case cmdByName, cmdByCPU, cmdByHeap:
			g.order = ev.ID - cmdByName
			sortPrograms(g.ps, g.order)
			g.overview() // also sets the menu (the current order is not offered)
		case cmdDetails:
			if ev.Index >= 0 && ev.Index < len(g.ps) {
				g.details(g.ps[ev.Index].PID)
			}
		case cmdAll:
			g.all = !g.all
			g.detailMenu()
			g.showDetail()
		}
	}
	return false
}

func (g *gui) check(what string, err error) {
	if err != nil {
		symbian.Log("gotop: " + what + ": " + err.Error())
	}
}

// ---- overview ----

func (g *gui) overview() {
	g.detail = 0
	items := []ui.Item{{ID: cmdDetails, Text: "Details"}, {ID: cmdRefresh, Text: "Refresh"}}
	for o, name := range sortNames {
		if o != g.order {
			items = append(items, ui.Item{ID: cmdByName + o, Text: "Sort by " + name})
		}
	}
	g.check("menu", g.app.SetMenu(items...))
	g.check("softkeys", g.app.SetSoftkeys(ui.OptionsExit))
	g.showOverview()
}

func (g *gui) showOverview() {
	n := len(g.ps)
	title := fmt.Sprintf("gotop: %d programs", n)
	if n == 1 {
		title = "gotop: 1 program"
	}
	g.check("title", g.app.SetTitle(title))
	rows := make([]ui.Row, 0, n)
	sel := -1
	for i := range g.ps {
		p := &g.ps[i]
		if p.PID == g.selPID {
			sel = i
		}
		name := p.Name
		if p.Self {
			name += " (this app)"
		}
		if p.CPUPct >= 0 {
			name += "  " + cpuText(p)
		}
		rows = append(rows, ui.Row{Text: name, Detail: summary(p)})
	}
	if n == 0 {
		msg := "No Go programs"
		if g.err != nil {
			msg = g.err.Error()
		}
		rows = append(rows, ui.Row{Text: msg})
	}
	list := g.app.List()
	g.check("items", list.SetItems(ui.Double, rows))
	if sel >= 0 {
		if cur, _ := list.Current(); cur != sel {
			g.check("current", list.SetCurrent(sel))
		}
	}
}

// summary is the second line of an overview row.
func summary(p *program) string {
	parts := []string{fmt.Sprintf("pid %d", p.PID)}
	if p.Metrics == nil {
		parts = append(parts, "no metrics")
	}
	if v, ok := p.metric("heap_alloc"); ok {
		parts = append(parts, "heap "+size(v))
	}
	if v, ok := p.metric("goroutines"); ok {
		parts = append(parts, fmt.Sprintf("%d gr", v))
	}
	if v, ok := p.metric("uptime_s"); ok {
		parts = append(parts, "up "+(time.Duration(v)*time.Second).String())
	}
	return strings.Join(parts, ", ")
}

// ---- details ----

func (g *gui) details(pid uint32) {
	g.detail = pid
	g.selPID = pid
	g.detailMenu()
	g.check("softkeys", g.app.SetSoftkeys(ui.OptionsBack))
	g.showDetail()
	g.check("current", g.app.List().SetCurrent(0))
}

func (g *gui) detailMenu() {
	all := "All metrics"
	if g.all {
		all = "Main metrics only"
	}
	g.check("menu", g.app.SetMenu(ui.Item{ID: cmdRefresh, Text: "Refresh"}, ui.Item{ID: cmdAll, Text: all}))
}

func (g *gui) showDetail() {
	p := g.find(g.detail)
	if p == nil {
		g.check("title", g.app.SetTitle(fmt.Sprintf("pid %d", g.detail)))
		g.check("items", g.app.List().SetItems(ui.Double, []ui.Row{{"Ended", "the program is no longer running"}}))
		return
	}
	g.check("title", g.app.SetTitle(p.Name))
	cpu := "not counted by this kernel"
	if p.CPU >= 0 {
		cpu = fmt.Sprintf("%.1f s", p.CPU.Seconds())
		if p.CPUPct >= 0 {
			cpu += ", " + cpuText(p) + " now"
		}
	}
	rows := []ui.Row{
		{"Process", p.FullName},
		{"PID, UID", fmt.Sprintf("%d, %08x", p.PID, p.SID)},
		{"CPU (Go thread)", cpu},
		{"Threads", fmt.Sprint(p.Threads)},
		{"Code, data", size(int64(p.Code)) + ", " + size(int64(p.Data))},
		{"Priority", fmt.Sprintf("process %d, Go thread %d", p.Priority, p.ThreadPriority)},
	}
	switch {
	case p.MErr == metrics.ErrNone:
		rows = append(rows, ui.Row{"Metrics", "none (the program does not use gosym/symbian/metrics)"})
	case p.MErr != nil:
		rows = append(rows, ui.Row{"Metrics", p.MErr.Error()})
	default:
		for _, v := range p.Metrics {
			if !g.all && hidden[v.Name] {
				continue
			}
			rows = append(rows, ui.Row{v.Name, value(v)})
		}
	}
	g.check("items", g.app.List().SetItems(ui.Double, rows))
}
