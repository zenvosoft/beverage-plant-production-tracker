package domain

import (
	"slices"
	"sort"
	"time"

	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/audit"
	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/store"
)

// Result holds the figures of one lot, or the sum of several.
type Result struct {
	Runs      int
	Hours     float64 // from start to end
	Planned   float64 // hours of planned stops
	Unplanned float64 // hours of other stops
	Nominal   float64 // containers at nominal speed in Hours − Planned
	NomRun    float64 // containers at nominal speed in the running time
	Filled    int64
	Rejected  int64
	Packed    int64 // on pallets that are free or held
	Scrapped  int64
	Held      int64
	Syrup     float64 // litres
	Drink     float64 // litres that the syrup gives with its water
	Litres    float64 // packed × nominal content
	Overfill  float64 // litres, from the mean fill of the checks × filled
}

func (r *Result) add(x Result) {
	r.Runs += x.Runs
	r.Hours += x.Hours
	r.Planned += x.Planned
	r.Unplanned += x.Unplanned
	r.Nominal += x.Nominal
	r.NomRun += x.NomRun
	r.Filled += x.Filled
	r.Rejected += x.Rejected
	r.Packed += x.Packed
	r.Scrapped += x.Scrapped
	r.Held += x.Held
	r.Syrup += x.Syrup
	r.Drink += x.Drink
	r.Litres += x.Litres
	r.Overfill = cents(r.Overfill + x.Overfill)
}

// Efficiency = packed ÷ (nominal speed × (time − planned stops)) × 100.
func (r Result) Efficiency() float64 { return share(float64(r.Packed), r.Nominal) }

// Availability = running time ÷ (time − planned stops) × 100, weighted with
// the nominal speed if several lines are added.
func (r Result) Availability() float64 { return share(r.NomRun, r.Nominal) }

// Performance = filled ÷ (nominal speed × running time) × 100.
func (r Result) Performance() float64 { return share(float64(r.Filled), r.NomRun) }

// Quality = packed ÷ filled × 100.
func (r Result) Quality() float64 { return share(float64(r.Packed), float64(r.Filled)) }

// SyrupYield = packed litres ÷ (syrup × (1 + ratio)) × 100.
func (r Result) SyrupYield() float64 { return share(r.Litres, r.Drink) }

// Missing is filled − rejected − packed − scrapped containers.
func (r Result) Missing() int64 { return r.Filled - r.Rejected - r.Packed - r.Scrapped }

// LostDrink is the drink that did not get into a pack, in litres.
func (r Result) LostDrink() float64 { return cents(r.Drink - r.Litres) }

// FillText compares the filled volume with the nominal content.
func (r Result) FillText() string {
	switch v := cents(r.Overfill); {
	case v > 0:
		return f3(v) + " L above nominal"
	case v < 0:
		return f3(-v) + " L below nominal"
	}
	return "equal to nominal"
}

func hours(from, to time.Time) float64 { return to.Sub(from).Hours() }

// figures calculates one lot. A running lot is calculated until now.
func figures(r Run, draws []Draw, checks []Check, stops []Stop, pallets []Pallet, at time.Time) Result {
	end := r.To
	if r.State == RunOpen {
		end = at
	}
	x := Result{Runs: 1, Hours: hours(r.From, end), Filled: r.Filled, Rejected: r.Rejected}
	for _, p := range stops {
		to := p.To
		if to.IsZero() {
			to = end
		}
		if p.Planned {
			x.Planned += hours(p.From, to)
		} else {
			x.Unplanned += hours(p.From, to)
		}
	}
	x.Nominal = r.Speed * max(0, x.Hours-x.Planned)
	x.NomRun = r.Speed * max(0, x.Hours-x.Planned-x.Unplanned)
	for _, d := range draws {
		x.Syrup += d.Litres
	}
	x.Drink = x.Syrup * (1 + r.Ratio)
	for _, p := range pallets {
		n := p.Cases * r.PerCase
		switch p.State {
		case PalletScrapped:
			x.Scrapped += n
			continue
		case PalletHeld:
			x.Held += n
		}
		x.Packed += n
	}
	x.Litres = float64(x.Packed) * r.Ml / 1000
	if len(checks) > 0 {
		sum := 0.0
		for _, c := range checks {
			sum += c.Fill
		}
		x.Overfill = (sum/float64(len(checks)) - r.Ml) * float64(r.Filled) / 1000
	}
	return x
}

// Source links a draw with its syrup.
type Source struct {
	Draw
	Batch SyrupBatch
}

// RunRow is a lot in a list.
type RunRow struct {
	Run
	Article  Article
	Beverage Beverage
	Line     Equipment
	Result   Result
	Checks   []Check // by time
	Stops    []Stop
	Pallets  []Pallet
	Sources  []Source
	CheckMin int64
}

// Standing returns the open stop, or nil.
func (v RunRow) Standing() *Stop {
	for i := range v.Stops {
		if v.Stops[i].To.IsZero() {
			return &v.Stops[i]
		}
	}
	return nil
}

// LastCheck returns the newest check, or nil.
func (v RunRow) LastCheck() *Check {
	if n := len(v.Checks); n > 0 {
		return &v.Checks[n-1]
	}
	return nil
}

// CheckLate reports whether a running line needs a check now.
func (v RunRow) CheckLate() bool {
	if v.State != RunOpen || v.Standing() != nil {
		return false
	}
	since := v.From
	if c := v.LastCheck(); c != nil {
		since = c.At
	}
	for _, x := range v.Stops { // the clock starts again after a stop
		since = later(since, x.To)
	}
	return now().Sub(since) > time.Duration(v.CheckMin)*time.Minute
}

// MeanFill is the mean of all checks in ml.
func (v RunRow) MeanFill() float64 {
	sum := 0.0
	for _, c := range v.Checks {
		sum += c.Fill
	}
	if len(v.Checks) == 0 {
		return 0
	}
	return sum / float64(len(v.Checks))
}

func (s *Service) runRow(tx *store.Tx, r Run) RunRow {
	v := RunRow{Run: r, CheckMin: s.rules(tx).CheckMinutes, Checks: s.checksOf(tx, r.ID), Stops: s.stopsOf(tx, r.ID), Pallets: s.palletsOf(tx, r.ID)}
	v.Article, _ = s.articles.Get(tx, r.ArticleID)
	v.Beverage, _ = s.beverages.Get(tx, r.BeverageID)
	v.Line, _ = s.equipment.Get(tx, r.LineID)
	draws := s.draws.List(tx, func(d Draw) bool { return d.RunID == r.ID })
	for _, d := range draws {
		b, _ := s.batches.Get(tx, d.BatchID)
		v.Sources = append(v.Sources, Source{d, b})
	}
	v.Result = figures(r, draws, v.Checks, v.Stops, v.Pallets, now())
	return v
}

// Runs lists lots, newest first.
func (s *Service) Runs(f Filter) ([]RunRow, error) {
	var out []RunRow
	err := s.db.View(func(tx *store.Tx) error { out = s.runList(tx, f); return nil })
	return out, err
}

func (s *Service) runList(tx *store.Tx, f Filter) []RunRow {
	var out []RunRow
	for _, r := range s.runs.List(tx, func(r Run) bool {
		return (f.LineID == 0 || r.LineID == f.LineID) && (f.BeverageID == 0 || r.BeverageID == f.BeverageID) && (f.State == "" || r.State == f.State) && f.in(r.From) && contains(f.Search, r.Lot)
	}) {
		out = append(out, s.runRow(tx, r))
	}
	slices.Reverse(out)
	return out
}

// RunPage is everything about one lot.
type RunPage struct {
	RunRow
	Ready   []BatchRow // syrup that fits
	History []audit.Entry
}

// RunDetail loads the page of a lot.
func (s *Service) RunDetail(id int64) (RunPage, error) {
	var v RunPage
	err := s.db.View(func(tx *store.Tx) error {
		r, err := s.runs.Get(tx, id)
		if err != nil {
			return err
		}
		v.RunRow = s.runRow(tx, r)
		for _, b := range s.batches.List(tx, func(b SyrupBatch) bool { return b.State == SyrupReady && b.BeverageID == r.BeverageID }) {
			v.Ready = append(v.Ready, s.batchRow(tx, b))
		}
		v.History = s.log.For(tx, "run", id)
		return nil
	})
	return v, err
}

// Trace is the way of a lot number through the plant.
type Trace struct {
	Batches []BatchRow
	Runs    []RunRow
}

// TraceLot looks for a lot of a material, a syrup batch or a lot of the
// finished drink, and returns every batch and lot that is connected with it.
func (s *Service) TraceLot(q string) (Trace, error) {
	var t Trace
	err := s.db.View(func(tx *store.Tx) error {
		batches, runs := map[int64]bool{}, map[int64]bool{}
		for _, b := range s.batches.List(tx, nil) {
			if same(b.Number, q) || slices.ContainsFunc(b.Doses, func(d Dose) bool { return same(d.Lot, q) }) {
				batches[b.ID] = true
			}
		}
		for _, d := range s.draws.List(tx, nil) {
			if batches[d.BatchID] {
				runs[d.RunID] = true
			}
		}
		for _, r := range s.runs.List(tx, func(r Run) bool { return same(r.Lot, q) }) {
			runs[r.ID] = true
			for _, d := range s.draws.List(tx, func(d Draw) bool { return d.RunID == r.ID }) {
				batches[d.BatchID] = true
			}
		}
		for _, b := range s.batches.List(tx, func(b SyrupBatch) bool { return batches[b.ID] }) {
			t.Batches = append(t.Batches, s.batchRow(tx, b))
		}
		for _, r := range s.runs.List(tx, func(r Run) bool { return runs[r.ID] }) {
			t.Runs = append(t.Runs, s.runRow(tx, r))
		}
		return nil
	})
	return t, err
}

// Group is a line of a report.
type Group struct {
	Name string
	Result
}

// StopSum is the time lost for one reason.
type StopSum struct {
	Reason  string
	Planned bool
	Times   int
	Hours   float64
}

// Report compares lines and drinks in a period.
type Report struct {
	Lines, Drinks []Group
	Stops         []StopSum // longest first
	Total         Result
	SyrupMade     float64 // litres of closed batches
	SyrupLost     float64 // rest of closed batches
}

// LostPct is the syrup that was left in tanks or dumped, in %.
func (r Report) LostPct() float64 { return share(r.SyrupLost, r.SyrupMade) }

// Report adds up finished lots by their start, and syrup batches by their end.
func (s *Service) Report(f Filter) (Report, error) {
	var out Report
	lines, drinks, stops := map[string]*Group{}, map[string]*Group{}, map[string]*StopSum{}
	add := func(m map[string]*Group, name string, r Result) {
		if m[name] == nil {
			m[name] = &Group{Name: name}
		}
		m[name].add(r)
	}
	f.State, f.Search = RunDone, ""
	err := s.db.View(func(tx *store.Tx) error {
		for _, r := range s.runList(tx, f) {
			add(lines, r.Line.Label(), r.Result)
			add(drinks, r.Beverage.Label(), r.Result)
			out.Total.add(r.Result)
			for _, x := range r.Stops {
				if stops[x.Reason] == nil {
					stops[x.Reason] = &StopSum{Reason: x.Reason, Planned: x.Planned}
				}
				stops[x.Reason].Times++
				stops[x.Reason].Hours += hours(x.From, x.To)
			}
		}
		for _, b := range s.batches.List(tx, func(b SyrupBatch) bool {
			return (b.State == SyrupEmpty || b.State == SyrupDumped) && f.in(b.EndedAt) && (f.BeverageID == 0 || b.BeverageID == f.BeverageID)
		}) {
			used, _ := s.drawn(tx, b.ID)
			out.SyrupMade += b.Litres
			out.SyrupLost += cents(b.Litres - used)
		}
		return nil
	})
	out.Lines, out.Drinks = groups(lines), groups(drinks)
	for _, x := range stops {
		out.Stops = append(out.Stops, *x)
	}
	sort.Slice(out.Stops, func(i, j int) bool {
		a, b := out.Stops[i], out.Stops[j]
		return a.Hours > b.Hours || a.Hours == b.Hours && a.Reason < b.Reason
	})
	return out, err
}

func groups(m map[string]*Group) []Group {
	out := make([]Group, 0, len(m))
	for _, g := range m {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// LineNow is a line on the overview.
type LineNow struct {
	Line EquipmentRow
	Run  *RunRow
}

// Overview is the plant at this moment.
type Overview struct {
	Lines   []LineNow
	Tanks   []EquipmentRow
	Syrup   []BatchRow
	Held    []RunRow // lots with held pallets
	Overdue int      // tanks and lines without a CIP in time
}

// Batch finds the syrup in a tank.
func (o Overview) Batch(tank int64) *BatchRow {
	for i := range o.Syrup {
		if o.Syrup[i].TankID == tank {
			return &o.Syrup[i]
		}
	}
	return nil
}

// Now loads the overview.
func (s *Service) Now() (Overview, error) {
	var o Overview
	err := s.db.View(func(tx *store.Tx) error {
		held := map[int64]bool{}
		for _, p := range s.pallets.List(tx, func(p Pallet) bool { return p.State == PalletHeld }) {
			held[p.RunID] = true
		}
		for _, r := range s.runs.List(tx, func(r Run) bool { return held[r.ID] }) {
			o.Held = append(o.Held, s.runRow(tx, r))
		}
		for _, b := range s.batches.List(tx, func(b SyrupBatch) bool { return b.State == SyrupMaking || b.State == SyrupReady }) {
			o.Syrup = append(o.Syrup, s.batchRow(tx, b))
		}
		for _, e := range s.equipmentRows(tx, func(e Equipment) bool { return e.Active }) {
			if e.Hygiene.Overdue() {
				o.Overdue++
			}
			if e.Kind == KindTank {
				o.Tanks = append(o.Tanks, e)
				continue
			}
			n := LineNow{Line: e}
			if r, ok := s.runs.First(tx, func(r Run) bool { return r.LineID == e.ID && r.State == RunOpen }); ok {
				row := s.runRow(tx, r)
				n.Run = &row
			}
			o.Lines = append(o.Lines, n)
		}
		return nil
	})
	return o, err
}
