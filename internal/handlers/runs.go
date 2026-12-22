package handlers

import (
	"strconv"
	"strings"

	"zenvosoft.com/beverage-plant-production-tracker/internal/domain"
	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/web"
)

var runStates = []web.Option{{Value: domain.RunOpen, Label: "Running"}, {Value: domain.RunDone, Label: "Finished"}, {Value: domain.RunVoid, Label: "Cancelled"}}

func (h *handler) runList(c *web.Ctx) error {
	flt, d, err := h.readFilter(c, 0, "/runs.csv", runStates)
	if err != nil {
		return err
	}
	out := struct {
		filterForm
		Rows  []domain.RunRow
		Pager web.Pager
	}{filterForm: d}
	if !d.F.OK() {
		return c.RenderInvalid("runs", "Filling runs", out)
	}
	list, err := h.svc.Runs(flt)
	if err != nil {
		return err
	}
	out.Rows, out.Pager = web.Paginate(c, list, 30)
	return c.Render("runs", "Filling runs", out)
}

func (h *handler) runCSV(c *web.Ctx) error {
	flt, d, err := h.readFilter(c, 0, "", runStates)
	if err != nil {
		return err
	}
	if !d.F.OK() {
		return formFault(d.F)
	}
	list, err := h.svc.Runs(flt)
	if err != nil {
		return err
	}
	n := func(v int64) string { return strconv.FormatInt(v, 10) }
	rows := make([][]string, 0, len(list))
	for _, r := range list {
		x := r.Result
		rows = append(rows, []string{r.Lot, r.Article.Code, r.Line.Code, r.State, web.FormatDateTime(r.From), web.FormatDateTime(r.To), web.FormatDate(r.BestBy), n(x.Filled), n(x.Rejected), n(x.Packed), n(x.Held), n(x.Scrapped),
			dec(x.Syrup), dec(x.SyrupYield()), dec(x.Planned), dec(x.Unplanned), dec(x.Efficiency()), r.Cause})
	}
	return c.CSV("filling-runs.csv", []string{"Lot", "Article", "Line", "State", "Start", "End", "Best before", "Filled", "Rejected", "Packed", "Held", "Scrapped", "Syrup L", "Syrup yield percent", "Planned stops h", "Other stops h", "Efficiency percent", "Note"}, rows)
}

type runForm struct {
	F               *web.Form
	Lines, Articles []web.Option
}

func (h *handler) runForm(f *web.Form) (runForm, error) {
	d := runForm{F: f}
	var err error
	if d.Lines, err = h.equipmentOptions(domain.KindLine, true); err != nil {
		return d, err
	}
	l, err := h.svc.Articles(true)
	d.Articles, err = options(l, err, func(a domain.Article) (int64, string) { return a.ID, a.Label() })
	return d, err
}

func (h *handler) runNew(c *web.Ctx) error {
	d, err := h.runForm(web.NewForm(map[string]string{"at": nowText(), "line_id": c.Query("line")}))
	if err != nil {
		return err
	}
	return c.Render("run_form", "Start filling run", d)
}

func (h *handler) runStart(c *web.Ctx) error {
	d, err := h.runForm(c.Form())
	if err != nil {
		return err
	}
	f := d.F
	lot, line, article, at := f.Text("lot", "Lot", 30, true), f.ID("line_id", "Line", true), f.ID("article_id", "Article", true), f.DateTime("at", "Start", true)
	return finish(c, f, "run_form", "Start filling run", d, "Lot started.", func() (string, error) {
		id, err := h.svc.StartRun(c.Actor(), lot, line, article, at)
		return path("/runs/%d", id), err
	})
}

type runPage struct {
	domain.RunPage
	F       *web.Form
	Syrup   []web.Option
	Reasons []web.Option
}

func (h *handler) runShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := h.svc.RunDetail(id)
	if err != nil {
		return err
	}
	set, err := h.svc.Settings()
	if err != nil {
		return err
	}
	d := runPage{RunPage: v, F: web.NewForm(map[string]string{"at": nowText(), "from": nowText(), "filled": web.IDString(v.Filled), "rejected": strconv.FormatInt(v.Rejected, 10), "cases": web.IDString(v.Article.PerPallet)})}
	if d.Syrup, err = options(v.Ready, nil, func(b domain.BatchRow) (int64, string) {
		return b.ID, path("%s in %s, %s L left, use by %s", b.Number, b.Tank.Code, dec(b.Rest()), b.UseBy.Local().Format("2 Jan 15:04"))
	}); err != nil {
		return err
	}
	for _, r := range set.Unplanned {
		d.Reasons = append(d.Reasons, web.Option{Value: r, Label: r})
	}
	for _, r := range set.Planned {
		d.Reasons = append(d.Reasons, web.Option{Value: r, Label: r + " (planned)"})
	}
	return c.Render("run", "Lot "+v.Lot, d)
}

func (h *handler) runDraw(c *web.Ctx) error {
	return act(c, "/runs/%d", "Syrup booked.", func(id int64, f *web.Form) error {
		batch, litres, at := f.ID("batch_id", "Syrup batch", true), f.Float("litres", "Syrup", 0.1, 1e6, true), f.DateTime("at", "Time", true)
		if !f.OK() {
			return formFault(f)
		}
		return h.svc.DrawSyrup(c.Actor(), id, batch, litres, at)
	})
}

func (h *handler) runCheck(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	x := domain.Check{At: f.DateTime("at", "Time", true), Brix: f.Float("brix", "Brix", 0, 90, true), CO2: f.Float("co2", "CO2", 0, 10, false), Fill: f.Float("fill", "Mean fill", 1, 100000, true), Caps: f.Bool("caps")}
	if !f.OK() {
		return formFault(f)
	}
	held, err := h.svc.AddCheck(c.Actor(), id, x)
	if err != nil {
		return err
	}
	if held > 0 {
		return c.Redirect(path("/runs/%d", id), "info", path("Check saved. It is not good. Pallets held: %d.", held))
	}
	return c.Redirect(path("/runs/%d", id), "ok", "Check saved.")
}

func (h *handler) runCounters(c *web.Ctx) error {
	return act(c, "/runs/%d", "Counters saved.", func(id int64, f *web.Form) error {
		filled, rejected := f.Int("filled", "Filled", 0, 1e9, true), f.Int("rejected", "Rejected", 0, 1e9, true)
		if !f.OK() {
			return formFault(f)
		}
		return h.svc.SetCounters(c.Actor(), id, filled, rejected)
	})
}

func (h *handler) runPallet(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	cases, at := f.Int("cases", "Cases", 1, 100000, true), f.DateTime("at", "Time", true)
	if !f.OK() {
		return formFault(f)
	}
	p, err := h.svc.AddPallet(c.Actor(), id, cases, at)
	if err != nil {
		return err
	}
	if p.State == domain.PalletHeld {
		return c.Redirect(path("/runs/%d", id), "info", path("Pallet %d saved and held, because a check around this time was not good.", p.Number))
	}
	return c.Redirect(path("/runs/%d", id), "ok", path("Pallet %d saved.", p.Number))
}

func (h *handler) runStop(c *web.Ctx) error {
	return act(c, "/runs/%d", "Stop saved.", func(id int64, f *web.Form) error {
		x := domain.Stop{Reason: f.Text("reason", "Reason", 60, true), From: f.DateTime("from", "From", true), To: f.DateTime("to", "To", false), Note: f.Text("note", "Note", 200, false)}
		if !f.OK() {
			return formFault(f)
		}
		return h.svc.AddStop(c.Actor(), id, x)
	})
}

func (h *handler) runResume(c *web.Ctx) error {
	return act(c, "/runs/%d", "The line runs again.", func(id int64, f *web.Form) error {
		at, err := when(f, "at")
		if err != nil {
			return err
		}
		return h.svc.EndStop(c.Actor(), id, at)
	})
}

func (h *handler) runFinish(c *web.Ctx) error {
	return act(c, "/runs/%d", "Lot finished. Clean the line before the next drink.", func(id int64, f *web.Form) error {
		note := f.Text("cause", "Note", 300, false)
		at, err := when(f, "at")
		if err != nil {
			return err
		}
		return h.svc.FinishRun(c.Actor(), id, at, note)
	})
}

func (h *handler) runCancel(c *web.Ctx) error {
	return act(c, "/runs/%d", "Lot cancelled.", func(id int64, f *web.Form) error {
		why, err := reason(f, true)
		if err != nil {
			return err
		}
		return h.svc.VoidRun(c.Actor(), id, why)
	})
}

func (h *handler) palletDecide(scrap bool) web.Handler {
	return func(c *web.Ctx) error {
		id, err := c.PathID()
		if err != nil {
			return err
		}
		why, err := reason(c.Form(), true)
		if err != nil {
			return err
		}
		run, err := h.svc.DecidePallet(c.Actor(), id, scrap, why)
		if err != nil {
			return err
		}
		text := "Pallet is free."
		if scrap {
			text = "Pallet scrapped."
		}
		return c.Redirect(path("/runs/%d", run), "ok", text)
	}
}

func (h *handler) importForm(c *web.Ctx) error {
	return c.Render("import", "Import counters", web.NewForm(nil))
}

func (h *handler) importRun(c *web.Ctx) error {
	f := c.Form()
	text := f.Get("text")
	if text == "" {
		raw, err := c.Upload("file")
		if err != nil {
			if !f.Absorb(err) {
				return err
			}
			return c.RenderInvalid("import", "Import counters", f)
		}
		text = strings.ToValidUTF8(string(raw), "?")
	}
	n, err := h.svc.ImportCounters(c.Actor(), text)
	if err == nil {
		return c.Redirect("/runs", "ok", path("Lots updated: %d.", n))
	}
	if !f.Absorb(err) {
		return err
	}
	return c.RenderInvalid("import", "Import counters", f)
}
