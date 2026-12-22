// Package handlers connects HTTP routes to the production service.
package handlers

import (
	"net/url"
	"strings"
	"time"

	"zenvosoft.com/beverage-plant-production-tracker/internal/domain"
	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/auth"
	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/web"
)

type handler struct{ svc *domain.Service }

// Register adds every route of the application.
func Register(app *web.App, svc *domain.Service) {
	h := &handler{svc: svc}

	app.Page("GET /dashboard", auth.Viewer, h.dashboard)

	app.Page("GET /syrup", auth.Viewer, h.syrupList)
	app.Page("GET /syrup.csv", auth.Viewer, h.syrupCSV)
	app.Page("GET /syrup/new", auth.Operator, h.syrupNew)
	app.Page("POST /syrup/new", auth.Operator, h.syrupStart)
	app.Page("GET /syrup/{id}", auth.Viewer, h.syrupShow)
	app.Page("POST /syrup/{id}/dose", auth.Operator, h.syrupDose)
	app.Page("POST /syrup/{id}/correct", auth.Operator, h.syrupCorrect)
	app.Page("POST /syrup/{id}/test", auth.Operator, h.syrupTest)
	app.Page("POST /syrup/{id}/empty", auth.Operator, h.syrupEmpty)
	app.Page("POST /syrup/{id}/extend", auth.Supervisor, h.syrupExtend)
	app.Page("POST /syrup/{id}/dump", auth.Supervisor, h.syrupDump)

	app.Page("GET /runs", auth.Viewer, h.runList)
	app.Page("GET /runs.csv", auth.Viewer, h.runCSV)
	app.Page("GET /runs/new", auth.Operator, h.runNew)
	app.Page("POST /runs/new", auth.Operator, h.runStart)
	app.Page("GET /runs/{id}", auth.Viewer, h.runShow)
	app.Page("POST /runs/{id}/draw", auth.Operator, h.runDraw)
	app.Page("POST /runs/{id}/check", auth.Operator, h.runCheck)
	app.Page("POST /runs/{id}/counters", auth.Operator, h.runCounters)
	app.Page("POST /runs/{id}/pallet", auth.Operator, h.runPallet)
	app.Page("POST /runs/{id}/stop", auth.Operator, h.runStop)
	app.Page("POST /runs/{id}/resume", auth.Operator, h.runResume)
	app.Page("POST /runs/{id}/finish", auth.Operator, h.runFinish)
	app.Page("POST /runs/{id}/cancel", auth.Operator, h.runCancel)
	app.Page("POST /pallets/{id}/free", auth.Supervisor, h.palletDecide(false))
	app.Page("POST /pallets/{id}/scrap", auth.Supervisor, h.palletDecide(true))
	app.Page("GET /import", auth.Operator, h.importForm)
	app.Page("POST /import", auth.Operator, h.importRun)

	app.Page("GET /trace", auth.Viewer, h.trace)
	app.Page("GET /report", auth.Viewer, h.report)
	app.Page("GET /report.csv", auth.Viewer, h.reportCSV)

	app.Page("GET /equipment", auth.Viewer, h.equipmentList)
	app.Page("GET /equipment/new", auth.Supervisor, h.equipmentNew)
	app.Page("POST /equipment/new", auth.Supervisor, h.equipmentSave)
	app.Page("GET /equipment/{id}", auth.Viewer, h.equipmentShow)
	app.Page("GET /equipment/{id}/edit", auth.Supervisor, h.equipmentEdit)
	app.Page("POST /equipment/{id}/edit", auth.Supervisor, h.equipmentSave)
	app.Page("POST /equipment/{id}/clean", auth.Operator, h.equipmentClean)
	app.Page("GET /beverages", auth.Viewer, h.beverageList)
	app.Page("GET /beverages/new", auth.Supervisor, h.beverageNew)
	app.Page("POST /beverages/new", auth.Supervisor, h.beverageSave)
	app.Page("GET /beverages/{id}", auth.Viewer, h.beverageShow)
	app.Page("GET /beverages/{id}/edit", auth.Supervisor, h.beverageEdit)
	app.Page("POST /beverages/{id}/edit", auth.Supervisor, h.beverageSave)
	app.Page("POST /beverages/{id}/material", auth.Supervisor, h.materialSet)
	app.Page("POST /materials/{id}/delete", auth.Supervisor, h.materialRemove)
	app.Page("GET /articles", auth.Viewer, h.articleList)
	app.Page("GET /articles/new", auth.Supervisor, h.articleNew)
	app.Page("POST /articles/new", auth.Supervisor, h.articleSave)
	app.Page("GET /articles/{id}/edit", auth.Supervisor, h.articleEdit)
	app.Page("POST /articles/{id}/edit", auth.Supervisor, h.articleSave)
	app.Page("GET /settings", auth.Supervisor, h.settings)
	app.Page("POST /settings", auth.Supervisor, h.settingsSave)

	h.registerAPI(app)
}

func nowText() string { return web.FormatDateTime(time.Now()) }

func (h *handler) beverageOptions(active bool) ([]web.Option, error) {
	l, err := h.svc.Beverages(active)
	return options(l, err, func(b domain.Beverage) (int64, string) { return b.ID, b.Label() })
}

func (h *handler) equipmentOptions(kind string, active bool) ([]web.Option, error) {
	l, err := h.svc.EquipmentList(kind, active)
	return options(l, err, func(e domain.EquipmentRow) (int64, string) {
		text := e.Label()
		if e.Hygiene.Busy != "" {
			text += " (in use by " + e.Hygiene.Busy + ")"
		}
		return e.ID, text
	})
}

// filterForm holds the choices shared by lists and the report.
type filterForm struct {
	F      *web.Form
	Drinks []web.Option
	Lines  []web.Option
	States []web.Option
	Export string
}

// readFilter reads drink, line, state, search and period. days is the default
// length of the period; zero leaves it open.
func (h *handler) readFilter(c *web.Ctx, days int, export string, states []web.Option) (domain.Filter, filterForm, error) {
	d := filterForm{F: web.NewForm(nil), States: states}
	var flt domain.Filter
	var err error
	if d.Drinks, err = h.beverageOptions(false); err != nil {
		return flt, d, err
	}
	if d.Lines, err = h.equipmentOptions(domain.KindLine, false); err != nil {
		return flt, d, err
	}
	f, q := d.F, url.Values{}
	for _, k := range []string{"drink", "line", "state", "q", "from", "to"} {
		f.Values.Set(k, c.Query(k))
	}
	if days > 0 && f.Get("from") == "" {
		f.Values.Set("from", web.FormatDate(time.Now().AddDate(0, 0, 1-days)))
	}
	flt = domain.Filter{BeverageID: f.ID("drink", "Drink", false), LineID: f.ID("line", "Line", false), State: f.Choice("state", "State", states, false),
		Search: f.Text("q", "Search", 80, false), From: f.Date("from", "From", false), To: f.Date("to", "To", false)}
	if !flt.To.IsZero() {
		if flt.To.Before(flt.From) {
			f.Fail("to", "The end date is before the start date.")
		}
		flt.To = flt.To.AddDate(0, 0, 1)
	}
	for k := range f.Values {
		if v := f.Get(k); v != "" {
			q.Set(k, v)
		}
	}
	d.Export = export + "?" + q.Encode()
	return flt, d, nil
}

func (h *handler) dashboard(c *web.Ctx) error {
	o, err := h.svc.Now()
	if err != nil {
		return err
	}
	return c.Render("dashboard", "Plant now", o)
}

func (h *handler) trace(c *web.Ctx) error {
	d := struct {
		F *web.Form
		Q string
		domain.Trace
	}{F: web.NewForm(map[string]string{"q": c.Query("q")}), Q: c.Query("q")}
	if d.Q != "" {
		var err error
		if d.Trace, err = h.svc.TraceLot(d.Q); err != nil {
			return err
		}
	}
	return c.Render("trace", "Trace a lot", d)
}

func (h *handler) report(c *web.Ctx) error {
	flt, d, err := h.readFilter(c, 7, "/report.csv", nil)
	if err != nil {
		return err
	}
	out := struct {
		filterForm
		R    domain.Report
		Bars []web.Point
	}{filterForm: d}
	if !d.F.OK() {
		return c.RenderInvalid("report", "Report", out)
	}
	if out.R, err = h.svc.Report(flt); err != nil {
		return err
	}
	for _, x := range out.R.Stops {
		kind := ""
		if x.Planned {
			kind = ", planned"
		}
		out.Bars = append(out.Bars, web.Point{Label: x.Reason, Value: x.Hours, Text: path("%s h, stops: %d%s", dec(x.Hours), x.Times, kind)})
	}
	return c.Render("report", "Report", out)
}

func (h *handler) reportCSV(c *web.Ctx) error {
	flt, d, err := h.readFilter(c, 7, "", nil)
	if err != nil {
		return err
	}
	if !d.F.OK() {
		return formFault(d.F)
	}
	r, err := h.svc.Report(flt)
	if err != nil {
		return err
	}
	var rows [][]string
	add := func(kind string, list []domain.Group) {
		for _, g := range list {
			rows = append(rows, []string{kind, g.Name, path("%d", g.Runs), dec(g.Hours), dec(g.Planned), dec(g.Unplanned), path("%d", g.Filled), path("%d", g.Packed), dec(g.Efficiency()), dec(g.Availability()), dec(g.Performance()), dec(g.Quality()), dec(g.Syrup), dec(g.Litres), dec(g.SyrupYield()), dec(g.Overfill)})
		}
	}
	add("line", r.Lines)
	add("drink", r.Drinks)
	return c.CSV("production-report.csv", []string{"Kind", "Name", "Lots", "Hours", "Planned stops h", "Other stops h", "Filled", "Packed", "Efficiency percent", "Availability percent", "Performance percent", "Quality percent", "Syrup L", "Packed L", "Syrup yield percent", "Overfill L"}, rows)
}

func (h *handler) settings(c *web.Ctx) error {
	v, err := h.svc.Settings()
	if err != nil {
		return err
	}
	return c.Render("settings", "Plant rules", web.NewForm(map[string]string{"dose_tol": web.FormatFloat(v.DoseTol), "check_minutes": web.IDString(v.CheckMinutes), "cip_hours": web.FormatFloat(v.CIPHours),
		"planned": strings.Join(v.Planned, "\n"), "unplanned": strings.Join(v.Unplanned, "\n")}))
}

func (h *handler) settingsSave(c *web.Ctx) error {
	f := c.Form()
	v := domain.Settings{DoseTol: f.Float("dose_tol", "Tolerance for doses", 0, 20, true), CheckMinutes: f.Int("check_minutes", "Time between checks", 5, 1440, true), CIPHours: f.Float("cip_hours", "Time between CIP", 1, 720, true),
		Planned: lines(f.Text("planned", "Planned stops", 2000, false)), Unplanned: lines(f.Text("unplanned", "Other stops", 2000, true))}
	return finish(c, f, "settings", "Plant rules", f, "Plant rules saved.", func() (string, error) { return "/settings", h.svc.SaveSettings(c.Actor(), v) })
}
