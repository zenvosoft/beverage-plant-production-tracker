package domain

import (
	"math"
	"testing"
	"time"
)

func near(a, b, tol float64) bool { return math.Abs(a-b) <= tol }

func TestDensityAndMixing(t *testing.T) {
	// Values of the sucrose tables at 20 °C: 10 Brix 1.0400, 55 Brix 1.2598, 65 Brix 1.3190 (specific gravity)
	for brix, want := range map[float64]float64{0: 1, 10: 1.0400, 55: 1.2598, 65: 1.3190} {
		if got := Density(brix); !near(got, want, 0.004) {
			t.Errorf("density at %v Brix is %v, want about %v", brix, got, want)
		}
	}
	b := Beverage{SyrupBrix: 55, Ratio: 5, Brix: 11.1, BrixTol: 0.1}
	// 1.26163 × 55 ÷ (1.26163 + 5 × 0.9982) = 11.098
	if got := b.MixedBrix(); !near(got, 11.098, 0.001) || !b.MixFits() {
		t.Fatalf("mixed Brix %v", got)
	}
	b.Ratio = 4
	if b.MixFits() {
		t.Fatal("one part to four gives a stronger drink")
	}
}

func TestCorrection(t *testing.T) {
	b := SyrupBatch{BrixMin: 54.5, BrixMax: 55.5, Brix: 58, Litres: 1000, TestedAt: time.Now()}
	w := b.Water()
	// The solids stay the same and are 55% of the new mass.
	mass := 1000*Density(58) + w*waterDensity
	if w <= 0 || !near(b.Solids()/mass*100, 55, 1e-9) || b.Sugar() != 0 {
		t.Fatalf("water %v gives %v Brix", w, b.Solids()/mass*100)
	}
	b.Brix = 50
	kg := b.Sugar()
	mass = 1000*Density(50) + kg
	if kg <= 0 || !near((b.Solids()+kg)/mass*100, 55, 1e-9) || b.Water() != 0 {
		t.Fatalf("sugar %v gives %v Brix", kg, (b.Solids()+kg)/mass*100)
	}
	b.Brix = 55.2
	if b.Water() != 0 || b.Sugar() != 0 {
		t.Fatal("a good batch needs no correction")
	}
}

func TestCleaningBetweenDrinks(t *testing.T) {
	drink := func(id, strength int64, allergen string) Beverage {
		b := Beverage{Strength: strength, Allergen: allergen}
		b.ID = id
		return b
	}
	cola, lemon, milk := drink(1, 5, ""), drink(2, 2, ""), drink(3, 2, "Milk")
	for _, c := range []struct {
		before, next Beverage
		want         string
	}{{cola, cola, CleanNone}, {lemon, cola, CleanRinse}, {cola, lemon, CleanCIP}, {milk, cola, CleanCIP}, {lemon, milk, CleanRinse}, {milk, milk, CleanNone}} {
		if got := needed(c.before, c.next); got != c.want {
			t.Errorf("%d to %d needs %q, want %q", c.before.ID, c.next.ID, got, c.want)
		}
	}
	at := time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)
	h := Hygiene{Last: &cola, LastEnd: at.Add(-2 * time.Hour), LastCIP: at.Add(-10 * time.Hour), Rinsed: at.Add(-time.Hour), CIPHours: 72}
	if h.Missing(lemon, at) != CleanCIP || h.Missing(cola, at) != CleanNone {
		t.Fatal("a rinse is not enough after cola")
	}
	h.LastCIP = at.Add(-time.Hour)
	if h.Missing(lemon, at) != CleanNone || h.Missing(cola, at.Add(80*time.Hour)) != CleanCIP {
		t.Fatal("CIP counts, and only for 72 hours")
	}
}

func TestSuspect(t *testing.T) {
	t0 := time.Date(2026, 5, 4, 8, 0, 0, 0, time.UTC)
	at := func(h int) time.Time { return t0.Add(time.Duration(h) * time.Hour) }
	checks := []Check{{At: at(1), OK: true}, {At: at(3), OK: false}, {At: at(4), OK: true}}
	for h, want := range map[int]bool{0: false, 1: true, 2: true, 3: true, 4: false, 5: false} {
		if got := suspect(checks, at(h)); got != want {
			t.Errorf("pallet at %d: held %v, want %v", h, got, want)
		}
	}
	if suspect(nil, at(1)) {
		t.Error("without a check nothing is held")
	}
}

func TestFigures(t *testing.T) {
	from := time.Date(2026, 5, 4, 22, 0, 0, 0, time.UTC) // a night shift
	r := Run{State: RunDone, From: from, To: from.Add(8 * time.Hour), Speed: 10000, Ratio: 5, Ml: 500, PerCase: 24, Filled: 60000, Rejected: 600}
	stops := []Stop{{Planned: true, From: from.Add(3 * time.Hour), To: from.Add(4 * time.Hour)}, {From: from.Add(5 * time.Hour), To: from.Add(5*time.Hour + 42*time.Minute)}}
	pallets := []Pallet{{Cases: 1000, State: PalletFree}, {Cases: 1000, State: PalletHeld}, {Cases: 100, State: PalletScrapped}}
	x := figures(r, []Draw{{Litres: 5200}}, []Check{{Fill: 501}, {Fill: 503}}, stops, pallets, from)
	// 7 h × 10000 = 70000 nominal, 6.3 h running, 48000 packed
	if !near(x.Nominal, 70000, 1e-6) || !near(x.Availability(), 90, 1e-9) || !near(x.Performance(), 60000.0/63000*100, 1e-9) || !near(x.Quality(), 80, 1e-9) {
		t.Fatalf("got %+v", x)
	}
	if !near(x.Efficiency(), 48000.0/70000*100, 1e-9) || !near(x.Availability()*x.Performance()*x.Quality()/1e4, x.Efficiency(), 1e-9) {
		t.Fatalf("efficiency %v", x.Efficiency())
	}
	if x.Drink != 31200 || x.Litres != 24000 || !near(x.SyrupYield(), 24000.0/31200*100, 1e-9) || !near(x.Overfill, 120, 1e-9) {
		t.Fatalf("yield %v, overfill %v", x.SyrupYield(), x.Overfill)
	}
	if x.Scrapped != 2400 || x.Held != 24000 || x.Missing() != 60000-600-48000-2400 {
		t.Fatalf("containers %+v", x)
	}
	if e := (Result{}); e.Efficiency() != 0 || e.SyrupYield() != 0 || e.Quality() != 0 {
		t.Fatal("no division by zero")
	}
}

func TestJudgeAndImport(t *testing.T) {
	r := Run{Brix: 11, BrixTol: 0.2, CO2: 3.8, CO2Tol: 0.2, MinFill: 498}
	c := Check{Brix: 11.2, CO2: 3.6, Fill: 498, Caps: true}
	if judge(r, &c); !c.OK {
		t.Fatalf("on the limit is good: %s", c.Faults)
	}
	c = Check{Brix: 11.3, CO2: 3.8, Fill: 497, Caps: false}
	if judge(r, &c); c.OK || c.Faults == "" {
		t.Fatal("three faults")
	}
	r.CO2 = 0
	c = Check{Brix: 11, Fill: 500, Caps: true}
	if judge(r, &c); !c.OK {
		t.Fatal("a still drink has no CO2 limit")
	}
	l, err := ReadCounters("\ufefflot;filled;rejected\r\nL1; 100 ;2\r\n")
	if err != nil || len(l) != 1 || l[0] != (Counter{"L1", 100, 2}) {
		t.Fatalf("got %v, %v", l, err)
	}
	for _, bad := range []string{"", "a,b\n1,2", "lot,filled,rejected", "lot,filled,rejected\nL1,x,1", "lot,filled,rejected\nL1,1.5,0"} {
		if _, err := ReadCounters(bad); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}
