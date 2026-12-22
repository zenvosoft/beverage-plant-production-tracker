package domain

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/audit"
	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/fault"
	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/store"
)

// Service is the entry point to all operations.
type Service struct {
	db        *store.DB
	log       *audit.Log
	settings  *store.Table[Settings, *Settings]
	beverages *store.Table[Beverage, *Beverage]
	materials *store.Table[Material, *Material]
	equipment *store.Table[Equipment, *Equipment]
	articles  *store.Table[Article, *Article]
	cleanings *store.Table[Cleaning, *Cleaning]
	batches   *store.Table[SyrupBatch, *SyrupBatch]
	runs      *store.Table[Run, *Run]
	draws     *store.Table[Draw, *Draw]
	checks    *store.Table[Check, *Check]
	stops     *store.Table[Stop, *Stop]
	pallets   *store.Table[Pallet, *Pallet]
}

// New registers the tables.
func New(db *store.DB, log *audit.Log) *Service {
	return &Service{
		db: db, log: log,
		settings:  store.NewTable[Settings](db, "settings"),
		beverages: store.NewTable[Beverage](db, "beverages"),
		materials: store.NewTable[Material](db, "materials"),
		equipment: store.NewTable[Equipment](db, "equipment"),
		articles:  store.NewTable[Article](db, "articles"),
		cleanings: store.NewTable[Cleaning](db, "cleanings"),
		batches:   store.NewTable[SyrupBatch](db, "syrup_batches"),
		runs:      store.NewTable[Run](db, "runs"),
		draws:     store.NewTable[Draw](db, "draws"),
		checks:    store.NewTable[Check](db, "checks"),
		stops:     store.NewTable[Stop](db, "stops"),
		pallets:   store.NewTable[Pallet](db, "pallets"),
	}
}

func (s *Service) rules(tx *store.Tx) Settings {
	if v, ok := s.settings.First(tx, func(Settings) bool { return true }); ok {
		return v
	}
	return DefaultSettings()
}

// Settings returns the rules of the plant.
func (s *Service) Settings() (Settings, error) {
	var v Settings
	err := s.db.View(func(tx *store.Tx) error { v = s.rules(tx); return nil })
	return v, err
}

// SaveSettings replaces the rules of the plant.
func (s *Service) SaveSettings(actor string, n Settings) error {
	if len(n.Unplanned) == 0 {
		return fault.Invalid("unplanned", "Enter at least one reason.")
	}
	for _, r := range n.Planned {
		if slices.ContainsFunc(n.Unplanned, func(u string) bool { return same(u, r) }) {
			return fault.Invalid("planned", "%s is in both lists.", r)
		}
	}
	return s.db.Update(func(tx *store.Tx) error {
		old, _ := s.settings.First(tx, func(Settings) bool { return true })
		n.Meta = old.Meta
		if err := put(tx, s.settings, &n); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "changed", "settings", n.ID, fmt.Sprintf("doses %s%%, check every %d min, CIP every %s h, planned: %s, unplanned: %s",
			f3(n.DoseTol), n.CheckMinutes, f3(n.CIPHours), strings.Join(n.Planned, ", "), strings.Join(n.Unplanned, ", ")))
	})
}

// put inserts a record without an ID and updates it otherwise.
func put[T any, P store.Row[T]](tx *store.Tx, t *store.Table[T, P], v *T) error {
	if P(v).GetMeta().ID == 0 {
		return t.Insert(tx, v)
	}
	return t.Update(tx, v)
}

// save adds or changes a master record with a unique code. allow sees the
// record as it is stored now and can refuse the change.
func save[T any, P store.Row[T]](s *Service, t *store.Table[T, P], actor, entity string, v *T, codeOf func(T) string, allow func(tx *store.Tx, old T) error) error {
	return s.db.Update(func(tx *store.Tx) error {
		m, action := P(v).GetMeta(), "created"
		if _, dup := t.First(tx, func(x T) bool { return P(&x).GetMeta().ID != m.ID && same(codeOf(x), codeOf(*v)) }); dup {
			return fault.Invalid("code", "Code %s is already used.", codeOf(*v))
		}
		var old T
		if m.ID != 0 {
			var err error
			if old, err = t.Get(tx, m.ID); err != nil {
				return err
			}
			*m, action = *P(&old).GetMeta(), "changed"
		}
		if allow != nil {
			if err := allow(tx, old); err != nil {
				return err
			}
		}
		if err := put(tx, t, v); err != nil {
			return err
		}
		return s.log.Add(tx, actor, action, entity, m.ID, codeOf(*v))
	})
}

func list[T any, P store.Row[T]](s *Service, t *store.Table[T, P], keep func(T) bool, less func(a, b T) bool) ([]T, error) {
	var out []T
	err := s.db.View(func(tx *store.Tx) error { out = t.List(tx, keep); return nil })
	sort.SliceStable(out, func(i, j int) bool { return less(out[i], out[j]) })
	return out, err
}

func one[T any, P store.Row[T]](s *Service, t *store.Table[T, P], id int64) (T, error) {
	var v T
	err := s.db.View(func(tx *store.Tx) (err error) { v, err = t.Get(tx, id); return })
	return v, err
}

// Beverages lists drinks by code.
func (s *Service) Beverages(activeOnly bool) ([]Beverage, error) {
	return list(s, s.beverages, func(b Beverage) bool { return b.Active || !activeOnly }, func(a, b Beverage) bool { return a.Code < b.Code })
}

// SaveBeverage adds or changes a drink. Batches and runs that have started
// keep their limits.
func (s *Service) SaveBeverage(actor string, b Beverage) (int64, error) {
	err := save(s, s.beverages, actor, "beverage", &b, func(x Beverage) string { return x.Code }, nil)
	return b.ID, err
}

// BeveragePage is a drink with its recipe.
type BeveragePage struct {
	Beverage  Beverage
	Materials []Material
	Articles  []Article
	History   []audit.Entry
}

func (s *Service) recipe(tx *store.Tx, beverage int64) []Material {
	return s.materials.List(tx, func(m Material) bool { return m.BeverageID == beverage })
}

// BeverageDetail loads the page of a drink.
func (s *Service) BeverageDetail(id int64) (BeveragePage, error) {
	var v BeveragePage
	err := s.db.View(func(tx *store.Tx) (err error) {
		if v.Beverage, err = s.beverages.Get(tx, id); err != nil {
			return err
		}
		v.Materials = s.recipe(tx, id)
		v.Articles = s.articles.List(tx, func(a Article) bool { return a.BeverageID == id })
		v.History = s.log.For(tx, "beverage", id)
		return nil
	})
	return v, err
}

// SetMaterial adds a material to a recipe or changes its amount.
func (s *Service) SetMaterial(actor string, m Material) error {
	return s.db.Update(func(tx *store.Tx) error {
		if _, err := s.beverages.Get(tx, m.BeverageID); err != nil {
			return err
		}
		old, found := s.materials.First(tx, func(x Material) bool { return x.BeverageID == m.BeverageID && same(x.Name, m.Name) })
		m.Meta = old.Meta
		if err := put(tx, s.materials, &m); err != nil {
			return err
		}
		detail := fmt.Sprintf("%s %s %s for 1000 L", m.Name, f3(m.Per1000), m.Unit)
		if found {
			detail += fmt.Sprintf(", before %s %s", f3(old.Per1000), old.Unit)
		}
		return s.log.Add(tx, actor, "set material", "beverage", m.BeverageID, detail)
	})
}

// RemoveMaterial takes a material out of a recipe and returns the drink.
func (s *Service) RemoveMaterial(actor string, id int64) (int64, error) {
	var m Material
	err := s.db.Update(func(tx *store.Tx) (err error) {
		if m, err = s.materials.Get(tx, id); err != nil {
			return err
		}
		if err = s.materials.Delete(tx, id); err != nil {
			return err
		}
		return s.log.Add(tx, actor, "removed material", "beverage", m.BeverageID, m.Name)
	})
	return m.BeverageID, err
}

// Articles lists articles by code.
func (s *Service) Articles(activeOnly bool) ([]Article, error) {
	return list(s, s.articles, func(a Article) bool { return a.Active || !activeOnly }, func(a, b Article) bool { return a.Code < b.Code })
}

// Article returns one article.
func (s *Service) Article(id int64) (Article, error) { return one(s, s.articles, id) }

// SaveArticle adds or changes an article.
func (s *Service) SaveArticle(actor string, a Article) error {
	if a.MinFill > a.Ml {
		return fault.Invalid("min_fill", "The lowest mean fill cannot be above the nominal content.")
	}
	return save(s, s.articles, actor, "article", &a, func(x Article) string { return x.Code }, func(tx *store.Tx, old Article) error {
		if _, err := s.beverages.Get(tx, a.BeverageID); err != nil {
			return fault.Invalid("beverage_id", "Choose a drink.")
		}
		if _, used := s.runs.First(tx, func(r Run) bool { return r.ArticleID == a.ID }); used && a.ID != 0 && old.BeverageID != a.BeverageID {
			return fault.Invalid("beverage_id", "This article was filled already. Add a new article for another drink.")
		}
		return nil
	})
}

// SaveEquipment adds or changes a line or a tank.
func (s *Service) SaveEquipment(actor string, e Equipment) (int64, error) {
	if e.Kind == KindLine && e.Speed <= 0 {
		return 0, fault.Invalid("speed", "A line needs its nominal speed.")
	}
	if e.Kind == KindTank && e.Capacity <= 0 {
		return 0, fault.Invalid("capacity", "A tank needs its capacity.")
	}
	err := save(s, s.equipment, actor, "equipment", &e, func(x Equipment) string { return x.Code }, func(tx *store.Tx, old Equipment) error {
		if e.ID == 0 {
			return nil
		}
		if old.Kind != e.Kind {
			return fault.Invalid("kind", "The kind cannot be changed. Add a new tank or line.")
		}
		if !e.Active && s.busy(tx, e) != "" {
			return fault.Invalid("active", "%s is in use by %s.", e.Code, s.busy(tx, e))
		}
		return nil
	})
	return e.ID, err
}

// busy names the batch or run that uses the equipment now.
func (s *Service) busy(tx *store.Tx, e Equipment) string {
	if e.Kind == KindTank {
		if b, ok := s.batches.First(tx, func(b SyrupBatch) bool {
			return b.TankID == e.ID && (b.State == SyrupMaking || b.State == SyrupReady)
		}); ok {
			return b.Number
		}
		return ""
	}
	r, _ := s.runs.First(tx, func(r Run) bool { return r.LineID == e.ID && r.State == RunOpen })
	return r.Lot
}

// needed is the cleaning between two drinks. The same drink needs nothing.
// An allergen that the next drink does not have, or a stronger flavour or
// colour before it, needs CIP. Everything else needs a rinse.
func needed(before, next Beverage) string {
	switch {
	case before.ID == next.ID:
		return CleanNone
	case before.Allergen != "" && !same(before.Allergen, next.Allergen), before.Strength > next.Strength:
		return CleanCIP
	}
	return CleanRinse
}

// Hygiene is what was in a tank or on a line, and how it was cleaned since.
type Hygiene struct {
	Last     *Beverage // nil if it was never used
	LastEnd  time.Time
	LastCIP  time.Time
	Rinsed   time.Time // last cleaning of any kind
	Busy     string
	CIPHours float64
}

// CIPDue is the time when the next CIP is due at the latest.
func (h Hygiene) CIPDue() time.Time {
	return h.LastCIP.Add(time.Duration(h.CIPHours * float64(time.Hour)))
}

// CIPLate reports whether the CIP is overdue at a time.
func (h Hygiene) CIPLate(at time.Time) bool { return h.LastCIP.IsZero() || at.After(h.CIPDue()) }

// Overdue reports whether the CIP is overdue now.
func (h Hygiene) Overdue() bool { return h.CIPLate(now()) }

// Missing is the cleaning that is still missing before a drink at a time.
func (h Hygiene) Missing(next Beverage, at time.Time) string {
	if h.CIPLate(at) {
		return CleanCIP
	}
	if h.Last == nil {
		return CleanNone
	}
	switch need := needed(*h.Last, next); {
	case need == CleanCIP && h.LastCIP.Before(h.LastEnd):
		return CleanCIP
	case need == CleanRinse && h.Rinsed.Before(h.LastEnd):
		return CleanRinse
	}
	return CleanNone
}

func (s *Service) hygiene(tx *store.Tx, e Equipment) Hygiene {
	h := Hygiene{Busy: s.busy(tx, e), CIPHours: s.rules(tx).CIPHours}
	last := int64(0)
	if e.Kind == KindTank {
		for _, b := range s.batches.List(tx, func(b SyrupBatch) bool { return b.TankID == e.ID }) {
			last, h.LastEnd = b.BeverageID, b.EndedAt
		}
	} else {
		for _, r := range s.runs.List(tx, func(r Run) bool { return r.LineID == e.ID && r.State != RunVoid }) {
			last, h.LastEnd = r.BeverageID, r.To
		}
	}
	if b, err := s.beverages.Get(tx, last); err == nil {
		h.Last = &b
	}
	for _, c := range s.cleanings.List(tx, func(c Cleaning) bool { return c.EquipmentID == e.ID && c.OK }) {
		if c.To.After(h.Rinsed) {
			h.Rinsed = c.To
		}
		if c.Kind == CleanCIP && c.To.After(h.LastCIP) {
			h.LastCIP = c.To
		}
	}
	return h
}

// free checks that equipment can take a drink at a time.
func (s *Service) free(tx *store.Tx, id int64, kind, field string, next Beverage, at time.Time) (Equipment, error) {
	e, err := s.equipment.Get(tx, id)
	if err != nil || e.Kind != kind || !e.Active {
		return e, fault.Invalid(field, "Choose a %s.", kind)
	}
	h := s.hygiene(tx, e)
	if h.Busy != "" {
		return e, fault.Invalid(field, "%s is in use by %s.", e.Code, h.Busy)
	}
	if at.Before(h.LastEnd) {
		return e, fault.Invalid("at", "%s was in use until %s.", e.Code, local(h.LastEnd))
	}
	if at.Before(h.Rinsed) {
		return e, fault.Invalid("at", "%s was cleaned until %s.", e.Code, local(h.Rinsed))
	}
	switch h.Missing(next, at) {
	case CleanCIP:
		if h.CIPLate(at) {
			return e, fault.Invalid(field, "%s needs CIP. There was none in the last %s hours.", e.Code, f3(h.CIPHours))
		}
		return e, fault.Invalid(field, "%s needs CIP between %s and %s.", e.Code, h.Last.Name, next.Name)
	case CleanRinse:
		return e, fault.Invalid(field, "%s needs a rinse between %s and %s.", e.Code, h.Last.Name, next.Name)
	}
	return e, nil
}

func local(t time.Time) string { return t.Local().Format("2 Jan 15:04") }

// AddCleaning books a finished rinse or CIP.
func (s *Service) AddCleaning(actor string, c Cleaning) error {
	c.By = actor
	return s.db.Update(func(tx *store.Tx) error {
		e, err := s.equipment.Get(tx, c.EquipmentID)
		if err != nil {
			return err
		}
		if c.Kind != CleanRinse && c.Kind != CleanCIP {
			return fault.Invalid("kind", "Choose rinse or CIP.")
		}
		if !c.To.After(c.From) || c.To.After(now()) {
			return fault.Invalid("to", "The end must be after the start and not in the future.")
		}
		h := s.hygiene(tx, e)
		if h.Busy != "" {
			return fault.Invalid("", "%s is in use by %s. Finish it first.", e.Code, h.Busy)
		}
		if c.From.Before(h.LastEnd) {
			return fault.Invalid("from", "%s was in use until %s.", e.Code, local(h.LastEnd))
		}
		if err := s.cleanings.Insert(tx, &c); err != nil {
			return err
		}
		result := "final rinse clean"
		if !c.OK {
			result = "final rinse NOT clean, does not count"
		}
		return s.log.Add(tx, actor, "cleaned", "equipment", e.ID, fmt.Sprintf("%s, %s to %s, %s", c.Kind, local(c.From), local(c.To), result))
	})
}

// EquipmentRow is a tank or line in a list.
type EquipmentRow struct {
	Equipment
	Hygiene Hygiene
}

func (s *Service) equipmentRows(tx *store.Tx, keep func(Equipment) bool) []EquipmentRow {
	var out []EquipmentRow
	for _, e := range s.equipment.List(tx, keep) {
		out = append(out, EquipmentRow{Equipment: e, Hygiene: s.hygiene(tx, e)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Kind+out[i].Code < out[j].Kind+out[j].Code })
	return out
}

// EquipmentList lists tanks and lines. An empty kind means both.
func (s *Service) EquipmentList(kind string, activeOnly bool) ([]EquipmentRow, error) {
	var out []EquipmentRow
	err := s.db.View(func(tx *store.Tx) error {
		out = s.equipmentRows(tx, func(e Equipment) bool { return (kind == "" || e.Kind == kind) && (e.Active || !activeOnly) })
		return nil
	})
	return out, err
}

// Next is a drink with the cleaning that is missing before it.
type Next struct {
	Beverage Beverage
	Missing  string
}

// EquipmentPage is everything about one tank or line.
type EquipmentPage struct {
	EquipmentRow
	Cleanings []Cleaning // newest first
	Next      []Next
	History   []audit.Entry
}

// EquipmentDetail loads the page of a tank or line.
func (s *Service) EquipmentDetail(id int64) (EquipmentPage, error) {
	var v EquipmentPage
	err := s.db.View(func(tx *store.Tx) error {
		if _, err := s.equipment.Get(tx, id); err != nil {
			return err
		}
		v.EquipmentRow = s.equipmentRows(tx, func(e Equipment) bool { return e.ID == id })[0]
		v.Cleanings = s.cleanings.List(tx, func(c Cleaning) bool { return c.EquipmentID == id })
		slices.Reverse(v.Cleanings)
		for _, b := range s.beverages.List(tx, func(b Beverage) bool { return b.Active }) {
			v.Next = append(v.Next, Next{b, v.Hygiene.Missing(b, now())})
		}
		v.History = s.log.For(tx, "equipment", id)
		return nil
	})
	return v, err
}
