// Package domain holds the rules of a soft drink plant: syrup batches, filling
// runs, cleaning between flavours, checks, stops and pallets.
package domain

import (
	"math"
	"strconv"
	"strings"
	"time"

	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/store"
)

// Settings are the rules of the plant. There is one record.
type Settings struct {
	store.Meta
	DoseTol      float64  `json:"dose_tol"`      // % a weighed amount may differ from the recipe
	CheckMinutes int64    `json:"check_minutes"` // longest time between two checks on a running line
	CIPHours     float64  `json:"cip_hours"`     // a line or tank needs CIP at least this often
	Planned      []string `json:"planned"`       // stop reasons that are part of the plan
	Unplanned    []string `json:"unplanned"`     // stop reasons that are losses
}

// DefaultSettings apply until the rules are saved for the first time.
func DefaultSettings() Settings {
	return Settings{DoseTol: 1, CheckMinutes: 60, CIPHours: 72, Planned: []string{"Break", "Planned maintenance"},
		Unplanned: []string{"Filler", "Capper", "Labeller", "Packer", "Conveyor", "No material", "Quality", "Other"}}
}

// Beverage is a drink with its syrup.
type Beverage struct {
	store.Meta
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	SyrupBrix float64 `json:"syrup_brix"`
	SyrupTol  float64 `json:"syrup_tol"`
	Ratio     float64 `json:"ratio"` // parts of water for one part of syrup, by volume
	Brix      float64 `json:"brix"`  // of the drink
	BrixTol   float64 `json:"brix_tol"`
	CO2       float64 `json:"co2"` // volumes; 0 = still
	CO2Tol    float64 `json:"co2_tol"`
	HoldHours float64 `json:"hold_hours"` // life of the finished syrup
	Allergen  string  `json:"allergen"`
	Strength  int64   `json:"strength"` // 1 = neutral ... 5 = strong flavour or colour
	Active    bool    `json:"active"`
}

// Label is the text for lists.
func (b Beverage) Label() string { return b.Code + " " + b.Name }

// Density is the specific gravity of a sugar solution at 20 °C. The formula is
// a common approximation of the sucrose tables.
func Density(brix float64) float64 { return 1 + brix/(258.6-brix/258.2*227.1) }

const waterDensity = 0.9982

// MixedBrix is the Brix of the drink that follows from syrup and ratio:
// solids of one litre of syrup ÷ mass of this litre and its water × 100.
func (b Beverage) MixedBrix() float64 {
	syrup := Density(b.SyrupBrix)
	return syrup * b.SyrupBrix / (syrup + b.Ratio*waterDensity)
}

// MixFits reports whether syrup, ratio and drink agree with each other.
func (b Beverage) MixFits() bool { return math.Abs(b.MixedBrix()-b.Brix) <= b.BrixTol+1e-9 }

// Material is a line of a syrup recipe.
type Material struct {
	store.Meta
	BeverageID int64   `json:"beverage_id"`
	Name       string  `json:"name"`
	Unit       string  `json:"unit"`
	Per1000    float64 `json:"per_1000"` // for 1000 litres of syrup
}

// Text prints the amount with up to three decimals.
func (m Material) Text() string { return f3(m.Per1000) }

// Kinds of equipment.
const (
	KindTank = "tank"
	KindLine = "line"
)

// Equipment is a syrup tank or a filling line.
type Equipment struct {
	store.Meta
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	Speed    float64 `json:"speed"`    // line: containers per hour
	Capacity float64 `json:"capacity"` // tank: litres
	Active   bool    `json:"active"`
}

// Label is the text for lists.
func (e Equipment) Label() string { return e.Code + " " + e.Name }

// Article is a drink in a container.
type Article struct {
	store.Meta
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	BeverageID int64   `json:"beverage_id"`
	Ml         float64 `json:"ml"`
	MinFill    float64 `json:"min_fill"` // lowest mean fill of a check
	PerCase    int64   `json:"per_case"`
	PerPallet  int64   `json:"per_pallet"` // cases
	Months     int64   `json:"months"`     // shelf life
	Active     bool    `json:"active"`
}

// Label is the text for lists.
func (a Article) Label() string { return a.Code + " " + a.Name }

// Kinds of cleaning, weakest first.
const (
	CleanNone  = ""
	CleanRinse = "rinse"
	CleanCIP   = "CIP"
)

// Cleaning is a rinse or a cleaning in place of a tank or a line.
type Cleaning struct {
	store.Meta
	EquipmentID int64     `json:"equipment_id"`
	Kind        string    `json:"kind"`
	From        time.Time `json:"from"`
	To          time.Time `json:"to"`
	Temp        float64   `json:"temp"`
	OK          bool      `json:"ok"` // final rinse is free of chemicals and flavour
	Note        string    `json:"note"`
	By          string    `json:"by"`
}

// Syrup batch states.
//
//	making -> ready -> empty
//	making or ready -> dumped
const (
	SyrupMaking = "making"
	SyrupReady  = "ready"
	SyrupEmpty  = "empty"
	SyrupDumped = "dumped"
)

// Dose is one material of a batch, planned and weighed.
type Dose struct {
	Material string    `json:"material"`
	Unit     string    `json:"unit"`
	Plan     float64   `json:"plan"`
	Actual   float64   `json:"actual"`
	Lot      string    `json:"lot"`
	Cause    string    `json:"cause"`
	Extra    bool      `json:"extra"` // a correction, not part of the recipe
	By       string    `json:"by"`
	At       time.Time `json:"at"`
}

// Done reports whether the material is in the tank.
func (d Dose) Done() bool { return !d.At.IsZero() }

// Off reports whether the amount is outside the tolerance in %.
func (d Dose) Off(tol float64) bool {
	return d.Done() && !d.Extra && math.Abs(d.Actual-d.Plan) > d.Plan*tol/100+1e-9
}

// PlanText prints the planned amount with up to three decimals.
func (d Dose) PlanText() string { return f3(d.Plan) }

// ActualText prints the weighed amount with up to three decimals.
func (d Dose) ActualText() string { return f3(d.Actual) }

// SyrupBatch is one tank of syrup.
type SyrupBatch struct {
	store.Meta
	Number     string    `json:"number"`
	BeverageID int64     `json:"beverage_id"`
	TankID     int64     `json:"tank_id"`
	Planned    float64   `json:"planned"` // litres
	State      string    `json:"state"`
	StartedAt  time.Time `json:"started_at"`
	Doses      []Dose    `json:"doses"`
	DoseTol    float64   `json:"dose_tol"`
	BrixMin    float64   `json:"brix_min"`
	BrixMax    float64   `json:"brix_max"`
	Brix       float64   `json:"brix"`   // last test
	Litres     float64   `json:"litres"` // measured at the last test
	TestedAt   time.Time `json:"tested_at"`
	TestedBy   string    `json:"tested_by"`
	UseBy      time.Time `json:"use_by"`
	Extended   string    `json:"extended"` // reason, if somebody extended the life
	EndedAt    time.Time `json:"ended_at"`
	EndedBy    string    `json:"ended_by"`
	Cause      string    `json:"cause"`
}

// Tested reports whether a test was entered.
func (b SyrupBatch) Tested() bool { return !b.TestedAt.IsZero() }

// Solids is the sugar in kg: litres × density × Brix ÷ 100.
func (b SyrupBatch) Solids() float64 { return b.Litres * Density(b.Brix) * b.Brix / 100 }

// Target is the middle of the Brix limits.
func (b SyrupBatch) Target() float64 { return (b.BrixMin + b.BrixMax) / 2 }

// Water is what brings a syrup that is too strong to the target, in litres:
// mass × (Brix ÷ target − 1).
func (b SyrupBatch) Water() float64 {
	if !b.Tested() || b.Brix <= b.BrixMax || b.Target() <= 0 {
		return 0
	}
	return b.Litres * Density(b.Brix) * (b.Brix/b.Target() - 1) / waterDensity
}

// Sugar is what brings a syrup that is too weak to the target, in kg:
// mass × (target − Brix) ÷ (100 − target).
func (b SyrupBatch) Sugar() float64 {
	if !b.Tested() || b.Brix >= b.BrixMin || b.Target() >= 100 {
		return 0
	}
	return b.Litres * Density(b.Brix) * (b.Target() - b.Brix) / (100 - b.Target())
}

// Run states.
const (
	RunOpen = "running"
	RunDone = "done"
	RunVoid = "void"
)

// Run fills one article on one line. Its lot is printed on the containers.
// The limits are copied, so that later changes do not touch old lots.
type Run struct {
	store.Meta
	Lot        string    `json:"lot"`
	LineID     int64     `json:"line_id"`
	ArticleID  int64     `json:"article_id"`
	BeverageID int64     `json:"beverage_id"`
	State      string    `json:"state"`
	From       time.Time `json:"from"`
	To         time.Time `json:"to"`
	BestBy     time.Time `json:"best_by"`
	Speed      float64   `json:"speed"`
	Ratio      float64   `json:"ratio"`
	Brix       float64   `json:"brix"`
	BrixTol    float64   `json:"brix_tol"`
	CO2        float64   `json:"co2"`
	CO2Tol     float64   `json:"co2_tol"`
	Ml         float64   `json:"ml"`
	MinFill    float64   `json:"min_fill"`
	PerCase    int64     `json:"per_case"`
	Filled     int64     `json:"filled"`   // counter of the filler
	Rejected   int64     `json:"rejected"` // counter of the inspection
	Cause      string    `json:"cause"`
	By         string    `json:"by"`
}

// Draw is syrup that a run took from a batch.
type Draw struct {
	store.Meta
	RunID   int64     `json:"run_id"`
	BatchID int64     `json:"batch_id"`
	Litres  float64   `json:"litres"`
	At      time.Time `json:"at"`
	By      string    `json:"by"`
}

// Check is a quality check on a running line.
type Check struct {
	store.Meta
	RunID  int64     `json:"run_id"`
	At     time.Time `json:"at"`
	Brix   float64   `json:"brix"`
	CO2    float64   `json:"co2"`
	Fill   float64   `json:"fill"` // mean of the sample, ml
	Caps   bool      `json:"caps"` // closures are tight
	OK     bool      `json:"ok"`
	Faults string    `json:"faults"`
	By     string    `json:"by"`
}

// Stop is a time without filling. To is zero while the line stands.
type Stop struct {
	store.Meta
	RunID   int64     `json:"run_id"`
	Reason  string    `json:"reason"`
	Planned bool      `json:"planned"`
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
	Note    string    `json:"note"`
	By      string    `json:"by"`
}

// Pallet states.
const (
	PalletFree     = "free"
	PalletHeld     = "held"
	PalletScrapped = "scrapped"
)

// Pallet is a full or a part pallet of a run.
type Pallet struct {
	store.Meta
	RunID  int64     `json:"run_id"`
	Number int64     `json:"number"`
	Cases  int64     `json:"cases"`
	At     time.Time `json:"at"`
	State  string    `json:"state"`
	Reason string    `json:"reason"` // of the decision
	By     string    `json:"by"`
}

func now() time.Time { return time.Now().UTC().Truncate(time.Second) }

// f3 prints a figure with at most three decimals and never as -0.
func f3(v float64) string {
	v = math.Round(v*1000) / 1000
	if v == 0 {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// cents rounds a difference to two decimals and turns a rounded -0 into 0.
func cents(v float64) float64 {
	v = math.Round(v*100) / 100
	if v == 0 {
		return 0
	}
	return v
}

func same(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }

// share is part ÷ whole × 100, and 0 without a whole.
func share(part, whole float64) float64 {
	if whole == 0 {
		return 0
	}
	return part / whole * 100
}
