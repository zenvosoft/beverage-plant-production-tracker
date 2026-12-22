package domain

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/fault"
	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/store"
)

// StartRun opens a lot on a clean and free line.
func (s *Service) StartRun(actor, lot string, line, article int64, at time.Time) (int64, error) {
	r := Run{Lot: lot, LineID: line, ArticleID: article, State: RunOpen, From: at, By: actor}
	err := s.db.Update(func(tx *store.Tx) error {
		if err := notFuture("at", at); err != nil {
			return err
		}
		if _, dup := s.runs.First(tx, func(x Run) bool { return same(x.Lot, lot) }); dup {
			return fault.Invalid("lot", "Lot %s already exists.", lot)
		}
		a, err := s.articles.Get(tx, article)
		if err != nil || !a.Active {
			return fault.Invalid("article_id", "Choose an article.")
		}
		d, err := s.beverages.Get(tx, a.BeverageID)
		if err != nil {
			return err
		}
		e, err := s.free(tx, line, KindLine, "line_id", d, at)
		if err != nil {
			return err
		}
		y, m, day := at.Local().Date()
		r.BeverageID, r.BestBy, r.Speed = d.ID, time.Date(y, m+time.Month(a.Months), day, 0, 0, 0, 0, time.Local).UTC(), e.Speed
		r.Ratio, r.Brix, r.BrixTol, r.CO2, r.CO2Tol = d.Ratio, d.Brix, d.BrixTol, d.CO2, d.CO2Tol
		r.Ml, r.MinFill, r.PerCase = a.Ml, a.MinFill, a.PerCase
		if err := s.runs.Insert(tx, &r); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "started", "run", r.ID, fmt.Sprintf("%s: %s on %s", lot, a.Label(), e.Code))
	})
	return r.ID, err
}

// onRun changes a running lot in one transaction. do may store child records
// and returns the text for the audit trail.
func (s *Service) onRun(actor string, id int64, do func(tx *store.Tx, r *Run) (action, detail string, err error)) error {
	return s.db.Update(func(tx *store.Tx) error {
		r, err := s.runs.Get(tx, id)
		if err != nil {
			return err
		}
		if r.State != RunOpen {
			return fault.Invalid("", "Lot %s is closed.", r.Lot)
		}
		action, detail, err := do(tx, &r)
		if err != nil {
			return err
		}
		if err := s.runs.Update(tx, &r); err != nil {
			return err
		}
		return s.log.Add(tx, actor, action, "run", id, detail)
	})
}

func (r Run) inside(field string, at time.Time) error {
	if at.Before(r.From) {
		return fault.Invalid(field, "The time is before the start of the lot.")
	}
	return notFuture(field, at)
}

// DrawSyrup books syrup from a batch into a run.
func (s *Service) DrawSyrup(actor string, id, batch int64, litres float64, at time.Time) error {
	return s.onRun(actor, id, func(tx *store.Tx, r *Run) (string, string, error) {
		b, err := s.batches.Get(tx, batch)
		if err != nil || b.State != SyrupReady {
			return "", "", fault.Invalid("batch_id", "Choose a batch that is ready.")
		}
		if b.BeverageID != r.BeverageID {
			return "", "", fault.Invalid("batch_id", "Batch %s is the syrup of another drink.", b.Number)
		}
		if err := r.inside("at", at); err != nil {
			return "", "", err
		}
		if at.Before(b.TestedAt) {
			return "", "", fault.Invalid("at", "Batch %s was not ready at this time.", b.Number)
		}
		if at.After(b.UseBy) {
			return "", "", fault.Invalid("batch_id", "Batch %s had to be used by %s.", b.Number, local(b.UseBy))
		}
		used, _ := s.drawn(tx, batch)
		if litres > b.Litres-used+1e-6 {
			return "", "", fault.Invalid("litres", "Batch %s has %s litres left.", b.Number, f3(b.Litres-used))
		}
		return "used syrup", fmt.Sprintf("%s L of %s", f3(litres), b.Number), s.draws.Insert(tx, &Draw{RunID: id, BatchID: batch, Litres: litres, At: at, By: actor})
	})
}

// judge compares a check with the limits of the lot.
func judge(r Run, c *Check) {
	var bad []string
	if math.Abs(c.Brix-r.Brix) > r.BrixTol+1e-9 {
		bad = append(bad, fmt.Sprintf("Brix %s, limits %s to %s", f3(c.Brix), f3(r.Brix-r.BrixTol), f3(r.Brix+r.BrixTol)))
	}
	if r.CO2 > 0 && math.Abs(c.CO2-r.CO2) > r.CO2Tol+1e-9 {
		bad = append(bad, fmt.Sprintf("CO2 %s volumes, limits %s to %s", f3(c.CO2), f3(r.CO2-r.CO2Tol), f3(r.CO2+r.CO2Tol)))
	}
	if c.Fill < r.MinFill {
		bad = append(bad, fmt.Sprintf("fill %s ml, lowest %s", f3(c.Fill), f3(r.MinFill)))
	}
	if !c.Caps {
		bad = append(bad, "closures not tight")
	}
	c.OK, c.Faults = len(bad) == 0, strings.Join(bad, "; ")
}

// suspect reports whether a pallet of this time may contain bad product: the
// check before it or the next check after it was not good.
func suspect(checks []Check, at time.Time) bool {
	bad := false
	for _, c := range checks { // in the order of time
		if c.At.After(at) {
			return bad || !c.OK
		}
		bad = !c.OK
	}
	return bad
}

func (s *Service) checksOf(tx *store.Tx, run int64) []Check {
	out := s.checks.List(tx, func(c Check) bool { return c.RunID == run })
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

func (s *Service) palletsOf(tx *store.Tx, run int64) []Pallet {
	return s.pallets.List(tx, func(p Pallet) bool { return p.RunID == run })
}

// AddCheck books a quality check. A bad check holds every pallet since the
// last good one.
func (s *Service) AddCheck(actor string, id int64, c Check) (held int, err error) {
	err = s.onRun(actor, id, func(tx *store.Tx, r *Run) (string, string, error) {
		if err := r.inside("at", c.At); err != nil {
			return "", "", err
		}
		all := s.checksOf(tx, id)
		if n := len(all); n > 0 && !c.At.After(all[n-1].At) {
			return "", "", fault.Invalid("at", "The last check was at %s. Enter checks in the order of time.", local(all[n-1].At))
		}
		c.RunID, c.By = id, actor
		judge(*r, &c)
		if err := s.checks.Insert(tx, &c); err != nil {
			return "", "", err
		}
		all = append(all, c)
		for _, p := range s.palletsOf(tx, id) {
			// Decided pallets keep their state.
			if p.State == PalletFree && p.Reason == "" && suspect(all, p.At) {
				p.State = PalletHeld
				if err := s.pallets.Update(tx, &p); err != nil {
					return "", "", err
				}
				held++
			}
		}
		if c.OK {
			return "checked", "good", nil
		}
		return "checked", fmt.Sprintf("NOT good: %s. Pallets held: %d", c.Faults, held), nil
	})
	return held, err
}

// count puts new counters into a lot after checking them.
func (s *Service) count(tx *store.Tx, r *Run, filled, rejected int64) error {
	if filled < r.Filled || rejected < r.Rejected {
		return fault.Invalid("filled", "The counters of %s are at %d and %d already. They cannot go back.", r.Lot, r.Filled, r.Rejected)
	}
	if rejected > filled {
		return fault.Invalid("rejected", "More containers were rejected than filled.")
	}
	if packed := s.packed(tx, *r); packed > filled-rejected {
		return fault.Invalid("filled", "%d containers of %s are packed already.", packed, r.Lot)
	}
	r.Filled, r.Rejected = filled, rejected
	return nil
}

// SetCounters books the counters of filler and inspection since the start.
func (s *Service) SetCounters(actor string, id, filled, rejected int64) error {
	return s.onRun(actor, id, func(tx *store.Tx, r *Run) (string, string, error) {
		return "counted", fmt.Sprintf("filled %d, rejected %d", filled, rejected), s.count(tx, r, filled, rejected)
	})
}

// ImportCounters books the counters of a file. All lines are booked, or none.
func (s *Service) ImportCounters(actor, text string) (int, error) {
	rows, err := ReadCounters(text)
	if err != nil {
		return 0, err
	}
	err = s.db.Update(func(tx *store.Tx) error {
		for i, c := range rows {
			r, ok := s.runs.First(tx, func(r Run) bool { return same(r.Lot, c.Lot) && r.State == RunOpen })
			if !ok {
				return fault.Invalid("text", "Line %d: lot %s is not running.", i+2, c.Lot)
			}
			if err := s.count(tx, &r, c.Filled, c.Rejected); err != nil {
				if f, ok := fault.As(err); ok {
					return fault.Invalid("text", "Line %d: %s", i+2, f.Message)
				}
				return err
			}
			if err := s.runs.Update(tx, &r); err != nil {
				return err
			}
			if err := s.log.Add(tx, actor, "counted", "run", r.ID, fmt.Sprintf("filled %d, rejected %d, from a file", c.Filled, c.Rejected)); err != nil {
				return err
			}
		}
		return nil
	})
	return len(rows), err
}
func (s *Service) packed(tx *store.Tx, r Run) int64 {
	sum := int64(0)
	for _, p := range s.palletsOf(tx, r.ID) {
		sum += p.Cases * r.PerCase
	}
	return sum
}

// AddPallet books a finished pallet. It is held at once if the line had a bad
// check around that time.
func (s *Service) AddPallet(actor string, id, cases int64, at time.Time) (Pallet, error) {
	p := Pallet{RunID: id, Cases: cases, At: at, State: PalletFree, By: actor}
	err := s.onRun(actor, id, func(tx *store.Tx, r *Run) (string, string, error) {
		if err := r.inside("at", at); err != nil {
			return "", "", err
		}
		a, err := s.articles.Get(tx, r.ArticleID)
		if err != nil {
			return "", "", err
		}
		if cases < 1 || cases > a.PerPallet {
			return "", "", fault.Invalid("cases", "A pallet holds 1 to %d cases.", a.PerPallet)
		}
		if left := r.Filled - r.Rejected - s.packed(tx, *r); cases*r.PerCase > left {
			return "", "", fault.Invalid("cases", "Only %d good containers are left to pack. Enter the counters first.", left)
		}
		p.Number = int64(len(s.palletsOf(tx, id))) + 1
		if suspect(s.checksOf(tx, id), at) {
			p.State = PalletHeld
		}
		return "packed", fmt.Sprintf("pallet %d, %d cases, %s", p.Number, cases, p.State), s.pallets.Insert(tx, &p)
	})
	return p, err
}

// DecidePallet frees or scraps a held pallet, also after the end of the lot.
func (s *Service) DecidePallet(actor string, id int64, scrap bool, reason string) (int64, error) {
	var run int64
	err := s.db.Update(func(tx *store.Tx) error {
		p, err := s.pallets.Get(tx, id)
		if err != nil {
			return err
		}
		run = p.RunID
		if p.State != PalletHeld {
			return fault.Invalid("", "Pallet %d is not held.", p.Number)
		}
		p.State, p.Reason, p.By = PalletFree, reason, actor
		action := "freed pallet"
		if scrap {
			p.State, action = PalletScrapped, "scrapped pallet"
		}
		if err := s.pallets.Update(tx, &p); err != nil {
			return err
		}
		return s.log.Add(tx, actor, action, "run", run, fmt.Sprintf("%d: %s", p.Number, reason))
	})
	return run, err
}

func (s *Service) stopsOf(tx *store.Tx, run int64) []Stop {
	out := s.stops.List(tx, func(x Stop) bool { return x.RunID == run })
	sort.SliceStable(out, func(i, j int) bool { return out[i].From.Before(out[j].From) })
	return out
}

// AddStop books a stop. A zero end means that the line still stands.
func (s *Service) AddStop(actor string, id int64, x Stop) error {
	return s.onRun(actor, id, func(tx *store.Tx, r *Run) (string, string, error) {
		set := s.rules(tx)
		x.RunID, x.By = id, actor
		x.Planned = slices.Contains(set.Planned, x.Reason)
		if !x.Planned && !slices.Contains(set.Unplanned, x.Reason) {
			return "", "", fault.Invalid("reason", "Choose a reason from the plant rules.")
		}
		if err := r.inside("from", x.From); err != nil {
			return "", "", err
		}
		if !x.To.IsZero() {
			if !x.To.After(x.From) {
				return "", "", fault.Invalid("to", "The end must be after the start.")
			}
			if err := notFuture("to", x.To); err != nil {
				return "", "", err
			}
		}
		for _, o := range s.stopsOf(tx, id) {
			if o.To.IsZero() {
				return "", "", fault.Invalid("", "The line stands since %s. End this stop first.", local(o.From))
			}
			if x.From.Before(o.To) && (x.To.IsZero() || x.To.After(o.From)) {
				return "", "", fault.Invalid("from", "The time overlaps with the stop from %s to %s.", local(o.From), local(o.To))
			}
		}
		detail := x.Reason + " from " + local(x.From)
		if !x.To.IsZero() {
			detail += " to " + local(x.To)
		}
		return "stopped", detail, s.stops.Insert(tx, &x)
	})
}

// EndStop ends the stop that is open.
func (s *Service) EndStop(actor string, id int64, at time.Time) error {
	return s.onRun(actor, id, func(tx *store.Tx, _ *Run) (string, string, error) {
		x, ok := s.stops.First(tx, func(x Stop) bool { return x.RunID == id && x.To.IsZero() })
		if !ok {
			return "", "", fault.Invalid("", "The line is not stopped.")
		}
		if !at.After(x.From) {
			return "", "", fault.Invalid("at", "The end must be after the start.")
		}
		if err := notFuture("at", at); err != nil {
			return "", "", err
		}
		x.To = at
		return "started again", x.Reason + " until " + local(at), s.stops.Update(tx, &x)
	})
}

// FinishRun closes a lot.
func (s *Service) FinishRun(actor string, id int64, at time.Time, cause string) error {
	return s.onRun(actor, id, func(tx *store.Tx, r *Run) (string, string, error) {
		if err := r.inside("at", at); err != nil {
			return "", "", err
		}
		if !at.After(r.From) {
			return "", "", fault.Invalid("at", "The end must be after the start.")
		}
		draws := s.draws.List(tx, func(d Draw) bool { return d.RunID == id })
		if r.Filled == 0 || len(draws) == 0 {
			return "", "", fault.Invalid("", "Enter the counters and the syrup first.")
		}
		checks := s.checksOf(tx, id)
		if len(checks) == 0 {
			return "", "", fault.Invalid("", "There is no quality check of this lot.")
		}
		last := checks[len(checks)-1].At
		for _, d := range draws {
			last = later(last, d.At)
		}
		for _, p := range s.palletsOf(tx, id) {
			last = later(last, p.At)
		}
		for _, x := range s.stopsOf(tx, id) {
			if x.To.IsZero() {
				return "", "", fault.Invalid("", "The line stands since %s. End this stop first.", local(x.From))
			}
			last = later(last, x.To)
		}
		if at.Before(last) {
			return "", "", fault.Invalid("at", "There are entries until %s.", local(last))
		}
		r.State, r.To, r.Cause = RunDone, at, cause
		return "finished", fmt.Sprintf("filled %d, packed %d. %s", r.Filled, s.packed(tx, *r), cause), nil
	})
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// VoidRun cancels a lot before anything was filled.
func (s *Service) VoidRun(actor string, id int64, reason string) error {
	return s.onRun(actor, id, func(tx *store.Tx, r *Run) (string, string, error) {
		if _, some := s.draws.First(tx, func(d Draw) bool { return d.RunID == id }); some || r.Filled > 0 {
			return "", "", fault.Invalid("", "Syrup or containers were booked already. Finish the lot instead.")
		}
		r.State, r.To, r.Cause = RunVoid, r.From, reason
		return "cancelled", reason, nil
	})
}

// RunByLot finds a run for the API and the import.
func (s *Service) RunByLot(lot string) (Run, error) {
	var r Run
	err := s.db.View(func(tx *store.Tx) error {
		x, ok := s.runs.First(tx, func(x Run) bool { return same(x.Lot, lot) })
		if !ok {
			return store.ErrNotFound
		}
		r = x
		return nil
	})
	return r, err
}
