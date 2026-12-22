package handlers

import (
	"time"

	"zenvosoft.com/beverage-plant-production-tracker/internal/domain"
	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/web"
)

var syrupStates = []web.Option{{Value: domain.SyrupMaking, Label: "Being made"}, {Value: domain.SyrupReady, Label: "Ready"}, {Value: domain.SyrupEmpty, Label: "Empty"}, {Value: domain.SyrupDumped, Label: "Dumped"}}

func (h *handler) syrupList(c *web.Ctx) error {
	flt, d, err := h.readFilter(c, 0, "/syrup.csv", syrupStates)
	if err != nil {
		return err
	}
	out := struct {
		filterForm
		Rows  []domain.BatchRow
		Pager web.Pager
	}{filterForm: d}
	if !d.F.OK() {
		return c.RenderInvalid("syrup_list", "Syrup batches", out)
	}
	list, err := h.svc.Batches(flt)
	if err != nil {
		return err
	}
	out.Rows, out.Pager = web.Paginate(c, list, 30)
	return c.Render("syrup_list", "Syrup batches", out)
}

func (h *handler) syrupCSV(c *web.Ctx) error {
	flt, d, err := h.readFilter(c, 0, "", syrupStates)
	if err != nil {
		return err
	}
	if !d.F.OK() {
		return formFault(d.F)
	}
	list, err := h.svc.Batches(flt)
	if err != nil {
		return err
	}
	rows := make([][]string, 0, len(list))
	for _, b := range list {
		rows = append(rows, []string{b.Number, b.Beverage.Code, b.Tank.Code, b.State, web.FormatDateTime(b.StartedAt), dec(b.Planned), dec(b.Brix), dec(b.Litres), web.FormatDateTime(b.UseBy), dec(b.Used), dec(b.Rest()), b.Cause})
	}
	return c.CSV("syrup-batches.csv", []string{"Batch", "Drink", "Tank", "State", "Start", "Planned L", "Brix", "Measured L", "Use by", "Used L", "Rest L", "Cause"}, rows)
}

type syrupForm struct {
	F             *web.Form
	Drinks, Tanks []web.Option
}

func (h *handler) syrupForm(f *web.Form) (syrupForm, error) {
	d := syrupForm{F: f}
	var err error
	if d.Drinks, err = h.beverageOptions(true); err != nil {
		return d, err
	}
	d.Tanks, err = h.equipmentOptions(domain.KindTank, true)
	return d, err
}

func (h *handler) syrupNew(c *web.Ctx) error {
	d, err := h.syrupForm(web.NewForm(map[string]string{"at": nowText(), "tank_id": c.Query("tank")}))
	if err != nil {
		return err
	}
	return c.Render("syrup_form", "Start syrup", d)
}

func (h *handler) syrupStart(c *web.Ctx) error {
	d, err := h.syrupForm(c.Form())
	if err != nil {
		return err
	}
	f := d.F
	number, drink, tank := f.Text("number", "Batch number", 30, true), f.ID("beverage_id", "Drink", true), f.ID("tank_id", "Tank", true)
	litres, at := f.Float("litres", "Volume", 1, 1e6, true), f.DateTime("at", "Start", true)
	return finish(c, f, "syrup_form", "Start syrup", d, "Batch started. Weigh the materials now.", func() (string, error) {
		id, err := h.svc.StartSyrup(c.Actor(), number, drink, tank, litres, at)
		return path("/syrup/%d", id), err
	})
}

func (h *handler) syrupShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := h.svc.BatchDetail(id)
	if err != nil {
		return err
	}
	d := struct {
		domain.BatchPage
		F     *web.Form
		Doses []web.Option
	}{BatchPage: v, F: web.NewForm(map[string]string{"at": nowText()})}
	switch {
	case v.Water() > 0:
		d.F.Values.Set("material", "Water")
		d.F.Values.Set("unit", "L")
		d.F.Values.Set("amount", dec(v.Water()))
	case v.Sugar() > 0:
		d.F.Values.Set("material", "Sugar")
		d.F.Values.Set("unit", "kg")
		d.F.Values.Set("amount", dec(v.Sugar()))
	}
	for i, x := range v.Doses {
		if !x.Done() {
			d.Doses = append(d.Doses, web.Option{Value: path("%d", i+1), Label: path("%s, %s %s", x.Material, x.PlanText(), x.Unit)})
		}
	}
	return c.Render("syrup", "Syrup "+v.Number, d)
}

func (h *handler) syrupDose(c *web.Ctx) error {
	return act(c, "/syrup/%d", "Material booked.", func(id int64, f *web.Form) error {
		i, amount, lot, cause := f.Int("material", "Material", 1, 1000, true), f.Float("amount", "Amount", 0.001, 1e6, true), f.Text("lot", "Lot", 40, true), f.Text("cause", "Cause", 300, false)
		if !f.OK() {
			return formFault(f)
		}
		return h.svc.AddDose(c.Actor(), id, int(i)-1, amount, lot, cause)
	})
}

func (h *handler) syrupCorrect(c *web.Ctx) error {
	return act(c, "/syrup/%d", "Correction booked. Mix the tank and test again.", func(id int64, f *web.Form) error {
		material, unit := f.Text("material", "Material", 60, true), f.Text("unit", "Unit", 10, true)
		amount, lot := f.Float("amount", "Amount", 0.001, 1e6, true), f.Text("lot", "Lot", 40, true)
		if !f.OK() {
			return formFault(f)
		}
		return h.svc.Correct(c.Actor(), id, material, unit, amount, lot)
	})
}

func (h *handler) syrupTest(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	brix, litres, at := f.Float("brix", "Brix", 0, 90, true), f.Float("litres", "Volume", 1, 1e6, true), f.DateTime("at", "Time", true)
	if !f.OK() {
		return formFault(f)
	}
	ready, err := h.svc.TestSyrup(c.Actor(), id, brix, litres, at)
	if err != nil {
		return err
	}
	if !ready {
		return c.Redirect(path("/syrup/%d", id), "info", "Test saved. Brix is outside the limits. Correct the batch and test again.")
	}
	return c.Redirect(path("/syrup/%d", id), "ok", "The syrup is ready.")
}

func (h *handler) syrupExtend(c *web.Ctx) error {
	return act(c, "/syrup/%d", "The syrup can be used longer.", func(id int64, f *web.Form) error {
		hours, why := f.Float("hours", "Hours", 0.5, 72, true), f.Text("reason", "Reason", 300, true)
		if !f.OK() {
			return formFault(f)
		}
		return h.svc.ExtendSyrup(c.Actor(), id, hours, why)
	})
}

// when reads the time of a small form.
func when(f *web.Form, name string) (time.Time, error) {
	at := f.DateTime(name, "Time", true)
	if !f.OK() {
		return at, formFault(f)
	}
	return at, nil
}

func (h *handler) syrupEmpty(c *web.Ctx) error {
	return act(c, "/syrup/%d", "The tank is empty.", func(id int64, f *web.Form) error {
		at, err := when(f, "at")
		if err != nil {
			return err
		}
		return h.svc.CloseSyrup(c.Actor(), id, false, "", at)
	})
}

func (h *handler) syrupDump(c *web.Ctx) error {
	return act(c, "/syrup/%d", "The syrup was dumped.", func(id int64, f *web.Form) error {
		at, err := when(f, "at")
		if err != nil {
			return err
		}
		why, err := reason(f, true)
		if err != nil {
			return err
		}
		return h.svc.CloseSyrup(c.Actor(), id, true, why, at)
	})
}
