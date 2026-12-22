package domain

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/audit"
	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/fault"
	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/store"
)

func notFuture(field string, at time.Time) error {
	if at.After(now().Add(time.Minute)) {
		return fault.Invalid(field, "The time is in the future.")
	}
	return nil
}

// StartSyrup opens a batch in a clean and empty tank. The recipe is copied.
func (s *Service) StartSyrup(actor, number string, beverage, tank int64, litres float64, at time.Time) (int64, error) {
	b := SyrupBatch{Number: number, BeverageID: beverage, TankID: tank, Planned: litres, State: SyrupMaking, StartedAt: at}
	err := s.db.Update(func(tx *store.Tx) error {
		if err := notFuture("at", at); err != nil {
			return err
		}
		if _, dup := s.batches.First(tx, func(x SyrupBatch) bool { return same(x.Number, number) }); dup {
			return fault.Invalid("number", "Batch %s already exists.", number)
		}
		d, err := s.beverages.Get(tx, beverage)
		if err != nil || !d.Active {
			return fault.Invalid("beverage_id", "Choose a drink.")
		}
		recipe := s.recipe(tx, beverage)
		if len(recipe) == 0 {
			return fault.Invalid("beverage_id", "%s has no syrup recipe yet.", d.Name)
		}
		e, err := s.free(tx, tank, KindTank, "tank_id", d, at)
		if err != nil {
			return err
		}
		if litres > e.Capacity {
			return fault.Invalid("litres", "%s holds %s litres.", e.Code, f3(e.Capacity))
		}
		for _, m := range recipe {
			b.Doses = append(b.Doses, Dose{Material: m.Name, Unit: m.Unit, Plan: m.Per1000 * litres / 1000})
		}
		b.DoseTol, b.BrixMin, b.BrixMax = s.rules(tx).DoseTol, d.SyrupBrix-d.SyrupTol, d.SyrupBrix+d.SyrupTol
		if err := s.batches.Insert(tx, &b); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "started", "syrup", b.ID, fmt.Sprintf("%s: %s L of %s in %s", number, f3(litres), d.Name, e.Code))
	})
	return b.ID, err
}

// onBatch changes a batch in one transaction.
func (s *Service) onBatch(actor string, id int64, do func(tx *store.Tx, b *SyrupBatch) (action, detail string, err error)) error {
	return s.db.Update(func(tx *store.Tx) error {
		b, err := s.batches.Get(tx, id)
		if err != nil {
			return err
		}
		b.Doses = slices.Clone(b.Doses)
		action, detail, err := do(tx, &b)
		if err != nil {
			return err
		}
		if err := s.batches.Update(tx, &b); err != nil {
			return err
		}
		return s.log.Add(tx, actor, action, "syrup", id, detail)
	})
}

// AddDose books a material of the recipe. index is its position.
func (s *Service) AddDose(actor string, id int64, index int, amount float64, lot, cause string) error {
	return s.onBatch(actor, id, func(_ *store.Tx, b *SyrupBatch) (string, string, error) {
		if b.State != SyrupMaking {
			return "", "", fault.Invalid("", "Batch %s is not being made any more.", b.Number)
		}
		if index < 0 || index >= len(b.Doses) || b.Doses[index].Done() {
			return "", "", fault.Invalid("material", "Choose a material that is still open.")
		}
		d := &b.Doses[index]
		d.Actual, d.Lot, d.Cause, d.By, d.At = amount, lot, cause, actor, now()
		if d.Off(b.DoseTol) && cause == "" {
			return "", "", fault.Invalid("cause", "%s: %s %s is more than %s%% away from the plan of %s. Write down the cause.", d.Material, f3(amount), d.Unit, f3(b.DoseTol), f3(d.Plan))
		}
		detail := fmt.Sprintf("%s %s %s, lot %s", d.Material, f3(amount), d.Unit, lot)
		if cause != "" {
			detail += ": " + cause
		}
		return "dosed", detail, nil
	})
}

// Correct books water or sugar that was added after a test.
func (s *Service) Correct(actor string, id int64, material, unit string, amount float64, lot string) error {
	return s.onBatch(actor, id, func(_ *store.Tx, b *SyrupBatch) (string, string, error) {
		if b.State != SyrupMaking || !b.Tested() {
			return "", "", fault.Invalid("", "A correction is possible after a test that was not good.")
		}
		b.Doses = append(b.Doses, Dose{Material: material, Unit: unit, Plan: amount, Actual: amount, Lot: lot, Extra: true, By: actor, At: now()})
		return "corrected", fmt.Sprintf("%s %s %s, lot %s", material, f3(amount), unit, lot), nil
	})
}

// TestSyrup books Brix and volume. A good result makes the batch ready and
// starts its life.
func (s *Service) TestSyrup(actor string, id int64, brix, litres float64, at time.Time) (ready bool, err error) {
	err = s.onBatch(actor, id, func(tx *store.Tx, b *SyrupBatch) (string, string, error) {
		if b.State != SyrupMaking {
			return "", "", fault.Invalid("", "Batch %s was tested already.", b.Number)
		}
		for _, d := range b.Doses {
			if !d.Done() {
				return "", "", fault.Invalid("", "%s is still missing.", d.Material)
			}
		}
		if err := notFuture("at", at); err != nil {
			return "", "", err
		}
		if at.Before(b.StartedAt) || at.Before(b.TestedAt) {
			return "", "", fault.Invalid("at", "The test cannot be before the start or before the last test.")
		}
		e, err := s.equipment.Get(tx, b.TankID)
		if err != nil {
			return "", "", err
		}
		if litres > e.Capacity {
			return "", "", fault.Invalid("litres", "%s holds %s litres.", e.Code, f3(e.Capacity))
		}
		d, err := s.beverages.Get(tx, b.BeverageID)
		if err != nil {
			return "", "", err
		}
		b.Brix, b.Litres, b.TestedAt, b.TestedBy = brix, litres, at, actor
		detail := fmt.Sprintf("%s Brix, %s L", f3(brix), f3(litres))
		if brix < b.BrixMin-1e-9 || brix > b.BrixMax+1e-9 {
			return "tested, not good", fmt.Sprintf("%s. Limits %s to %s", detail, f3(b.BrixMin), f3(b.BrixMax)), nil
		}
		ready = true
		b.State, b.UseBy = SyrupReady, at.Add(time.Duration(d.HoldHours*float64(time.Hour)))
		return "tested, ready", detail + ", use by " + local(b.UseBy), nil
	})
	return ready, err
}

// ExtendSyrup gives a ready batch more hours, once.
func (s *Service) ExtendSyrup(actor string, id int64, hours float64, reason string) error {
	return s.onBatch(actor, id, func(_ *store.Tx, b *SyrupBatch) (string, string, error) {
		if b.State != SyrupReady {
			return "", "", fault.Invalid("", "Only syrup that is ready can get a longer life.")
		}
		if b.Extended != "" {
			return "", "", fault.Invalid("", "The life of batch %s was extended already.", b.Number)
		}
		b.UseBy, b.Extended = b.UseBy.Add(time.Duration(hours*float64(time.Hour))), reason
		return "extended", fmt.Sprintf("%s hours, use by %s: %s", f3(hours), local(b.UseBy), reason), nil
	})
}

func (s *Service) drawn(tx *store.Tx, batch int64) (litres float64, last time.Time) {
	for _, d := range s.draws.List(tx, func(d Draw) bool { return d.BatchID == batch }) {
		litres += d.Litres
		if d.At.After(last) {
			last = d.At
		}
	}
	return litres, last
}

// CloseSyrup ends a batch: empty when the tank has run dry, or dumped with a
// cause. The rest counts as loss.
func (s *Service) CloseSyrup(actor string, id int64, dump bool, cause string, at time.Time) error {
	return s.onBatch(actor, id, func(tx *store.Tx, b *SyrupBatch) (string, string, error) {
		if b.State != SyrupReady && (b.State != SyrupMaking || !dump) {
			return "", "", fault.Invalid("", "Batch %s cannot be closed in this state.", b.Number)
		}
		if err := notFuture("at", at); err != nil {
			return "", "", err
		}
		used, last := s.drawn(tx, id)
		if at.Before(b.StartedAt) || at.Before(b.TestedAt) || at.Before(last) {
			return "", "", fault.Invalid("at", "The time is before the last test or the last use of the syrup.")
		}
		b.State, b.EndedAt, b.EndedBy, b.Cause = SyrupEmpty, at, actor, cause
		action := "emptied"
		if dump {
			b.State, action = SyrupDumped, "dumped"
		}
		return action, strings.TrimSuffix(fmt.Sprintf("rest %s L: %s", f3(b.Litres-used), cause), ": "), nil
	})
}

// BatchRow is a batch in a list.
type BatchRow struct {
	SyrupBatch
	Beverage Beverage
	Tank     Equipment
	Used     float64
}

// Rest is measured volume − used volume.
func (r BatchRow) Rest() float64 { return cents(r.Litres - r.Used) }

// LossPct is the rest of a closed batch in % of its volume.
func (r BatchRow) LossPct() float64 { return share(r.Rest(), r.Litres) }

// Expired reports whether syrup that is ready is too old now.
func (r BatchRow) Expired() bool { return r.State == SyrupReady && now().After(r.UseBy) }

// RestPct is the fill of the tank in %.
func (r BatchRow) RestPct() float64 { return min(100, max(0, share(r.Rest(), r.Tank.Capacity))) }

// Open reports whether the batch is in its tank.
func (r BatchRow) Open() bool { return r.State == SyrupMaking || r.State == SyrupReady }

func (s *Service) batchRow(tx *store.Tx, b SyrupBatch) BatchRow {
	r := BatchRow{SyrupBatch: b}
	r.Beverage, _ = s.beverages.Get(tx, b.BeverageID)
	r.Tank, _ = s.equipment.Get(tx, b.TankID)
	r.Used, _ = s.drawn(tx, b.ID)
	return r
}

// Filter limits lists and reports. Zero fields do not filter.
type Filter struct {
	BeverageID, LineID int64
	State, Search      string
	From, To           time.Time // To is not included
}

func (f Filter) in(at time.Time) bool {
	return (f.From.IsZero() || !at.Before(f.From)) && (f.To.IsZero() || at.Before(f.To))
}

func contains(q string, texts ...string) bool {
	q = strings.ToLower(q)
	return slices.ContainsFunc(texts, func(t string) bool { return strings.Contains(strings.ToLower(t), q) })
}

// Batches lists syrup batches, newest first. The search also finds lots of
// materials.
func (s *Service) Batches(f Filter) ([]BatchRow, error) {
	var out []BatchRow
	err := s.db.View(func(tx *store.Tx) error {
		for _, b := range s.batches.List(tx, func(b SyrupBatch) bool {
			texts := []string{b.Number}
			for _, d := range b.Doses {
				texts = append(texts, d.Lot)
			}
			return (f.BeverageID == 0 || b.BeverageID == f.BeverageID) && (f.State == "" || b.State == f.State) && f.in(b.StartedAt) && contains(f.Search, texts...)
		}) {
			out = append(out, s.batchRow(tx, b))
		}
		return nil
	})
	slices.Reverse(out)
	return out, err
}

// BatchUse is a run that used a batch.
type BatchUse struct {
	Draw
	Run     Run
	Article Article
}

// BatchPage is everything about one syrup batch.
type BatchPage struct {
	BatchRow
	Uses    []BatchUse
	History []audit.Entry
}

// OpenDoses reports whether materials are missing.
func (v BatchPage) OpenDoses() bool {
	return slices.ContainsFunc(v.Doses, func(d Dose) bool { return !d.Done() })
}

// BatchDetail loads the page of a batch.
func (s *Service) BatchDetail(id int64) (BatchPage, error) {
	var v BatchPage
	err := s.db.View(func(tx *store.Tx) error {
		b, err := s.batches.Get(tx, id)
		if err != nil {
			return err
		}
		v.BatchRow = s.batchRow(tx, b)
		for _, d := range s.draws.List(tx, func(d Draw) bool { return d.BatchID == id }) {
			u := BatchUse{Draw: d}
			u.Run, _ = s.runs.Get(tx, d.RunID)
			u.Article, _ = s.articles.Get(tx, u.Run.ArticleID)
			v.Uses = append(v.Uses, u)
		}
		v.History = s.log.For(tx, "syrup", id)
		return nil
	})
	return v, err
}
