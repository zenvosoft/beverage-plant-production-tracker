package handlers

import (
	"net/http"
	"time"

	"zenvosoft.com/beverage-plant-production-tracker/internal/domain"
	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/auth"
	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/web"
)

func (h *handler) registerAPI(app *web.App) {
	app.API("GET /api/v1/lines", auth.Viewer, h.apiLines)
	app.API("GET /api/v1/tanks", auth.Viewer, h.apiTanks)
	app.API("GET /api/v1/runs/{lot}", auth.Viewer, h.apiRun)
	app.API("POST /api/v1/runs/{lot}/counters", auth.Operator, h.apiCounters)
	app.API("POST /api/v1/runs/{lot}/checks", auth.Operator, h.apiCheck)
	app.API("POST /api/v1/runs/{lot}/stops", auth.Operator, h.apiStop)
	app.API("POST /api/v1/runs/{lot}/resume", auth.Operator, h.apiResume)
}

func (h *handler) apiLines(c *web.Ctx) error {
	o, err := h.svc.Now()
	if err != nil {
		return err
	}
	out := []map[string]any{}
	for _, l := range o.Lines {
		x := map[string]any{"line": l.Line.Code, "state": "free", "cip_overdue": l.Line.Hygiene.Overdue()}
		if r := l.Run; r != nil {
			x["state"], x["lot"], x["article"], x["filled"], x["efficiency_percent"], x["check_late"] = "running", r.Lot, r.Article.Code, r.Filled, round(r.Result.Efficiency()), r.CheckLate()
			if s := r.Standing(); s != nil {
				x["state"], x["stop_reason"], x["stopped_since"] = "stopped", s.Reason, s.From
			}
		}
		out = append(out, x)
	}
	return c.JSON(http.StatusOK, out)
}

func (h *handler) apiTanks(c *web.Ctx) error {
	o, err := h.svc.Now()
	if err != nil {
		return err
	}
	out := []map[string]any{}
	for _, t := range o.Tanks {
		x := map[string]any{"tank": t.Code, "capacity_l": t.Capacity, "state": "free"}
		if b := o.Batch(t.ID); b != nil {
			x["state"], x["batch"], x["drink"], x["left_l"] = b.State, b.Number, b.Beverage.Code, round(b.Rest())
			if b.State == domain.SyrupReady {
				x["use_by"], x["expired"] = b.UseBy, b.Expired()
			}
		}
		out = append(out, x)
	}
	return c.JSON(http.StatusOK, out)
}

func (h *handler) runJSON(c *web.Ctx, status int, id int64) error {
	v, err := h.svc.RunDetail(id)
	if err != nil {
		return err
	}
	x := v.Result
	syrup := []map[string]any{}
	for _, s := range v.Sources {
		syrup = append(syrup, map[string]any{"batch": s.Batch.Number, "litres": s.Litres})
	}
	pallets := []map[string]any{}
	for _, p := range v.Pallets {
		pallets = append(pallets, map[string]any{"number": p.Number, "cases": p.Cases, "state": p.State})
	}
	return c.JSON(status, map[string]any{"lot": v.Lot, "article": v.Article.Code, "line": v.Line.Code, "state": v.State, "start": v.From, "best_before": web.FormatDate(v.BestBy), "stopped": v.Standing() != nil,
		"filled": x.Filled, "rejected": x.Rejected, "packed": x.Packed, "held": x.Held, "scrapped": x.Scrapped, "efficiency_percent": round(x.Efficiency()), "availability_percent": round(x.Availability()),
		"performance_percent": round(x.Performance()), "quality_percent": round(x.Quality()), "syrup_yield_percent": round(x.SyrupYield()), "syrup": syrup, "pallets": pallets})
}

func (h *handler) apiRun(c *web.Ctx) error {
	r, err := h.svc.RunByLot(c.R.PathValue("lot"))
	if err != nil {
		return err
	}
	return h.runJSON(c, http.StatusOK, r.ID)
}

// apiAct reads the body into in, runs one change and answers with the lot.
func (h *handler) apiAct(c *web.Ctx, in any, do func(id int64) error) error {
	r, err := h.svc.RunByLot(c.R.PathValue("lot"))
	if err != nil {
		return err
	}
	if err := c.ReadJSON(in); err != nil {
		return err
	}
	if err := do(r.ID); err != nil {
		return err
	}
	return h.runJSON(c, http.StatusCreated, r.ID)
}

// orNow is the time of an event. Machines may leave it out.
func orNow(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now().UTC().Truncate(time.Second)
	}
	return t.UTC()
}

func (h *handler) apiCounters(c *web.Ctx) error {
	var in struct {
		Filled   int64 `json:"filled"`
		Rejected int64 `json:"rejected"`
	}
	return h.apiAct(c, &in, func(id int64) error { return h.svc.SetCounters(c.Actor(), id, in.Filled, in.Rejected) })
}

func (h *handler) apiCheck(c *web.Ctx) error {
	var in struct {
		At   time.Time `json:"at"`
		Brix float64   `json:"brix"`
		CO2  float64   `json:"co2"`
		Fill float64   `json:"fill_ml"`
		Caps bool      `json:"caps_tight"`
	}
	return h.apiAct(c, &in, func(id int64) error {
		_, err := h.svc.AddCheck(c.Actor(), id, domain.Check{At: orNow(in.At), Brix: in.Brix, CO2: in.CO2, Fill: in.Fill, Caps: in.Caps})
		return err
	})
}

func (h *handler) apiStop(c *web.Ctx) error {
	var in struct {
		Reason string    `json:"reason"`
		From   time.Time `json:"from"`
		To     time.Time `json:"to"`
		Note   string    `json:"note"`
	}
	return h.apiAct(c, &in, func(id int64) error {
		return h.svc.AddStop(c.Actor(), id, domain.Stop{Reason: in.Reason, From: orNow(in.From), To: in.To.UTC(), Note: in.Note})
	})
}

func (h *handler) apiResume(c *web.Ctx) error {
	var in struct {
		At time.Time `json:"at"`
	}
	return h.apiAct(c, &in, func(id int64) error { return h.svc.EndStop(c.Actor(), id, orNow(in.At)) })
}
