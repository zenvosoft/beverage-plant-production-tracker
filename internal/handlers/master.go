package handlers

import (
	"zenvosoft.com/beverage-plant-production-tracker/internal/domain"
	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/store"
	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/web"
)

var equipmentKinds = []web.Option{{Value: domain.KindTank, Label: "Syrup tank"}, {Value: domain.KindLine, Label: "Filling line"}}

type equipmentForm struct {
	masterForm
	Kinds []web.Option
}

func (h *handler) equipmentList(c *web.Ctx) error {
	l, err := h.svc.EquipmentList("", false)
	if err != nil {
		return err
	}
	return c.Render("equipment_list", "Tanks and lines", l)
}

func (h *handler) equipmentShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := h.svc.EquipmentDetail(id)
	if err != nil {
		return err
	}
	return c.Render("equipment", v.Label(), struct {
		domain.EquipmentPage
		F     *web.Form
		Kinds []web.Option
	}{v, web.NewForm(map[string]string{"to": nowText()}), []web.Option{{Value: domain.CleanRinse, Label: "Rinse"}, {Value: domain.CleanCIP, Label: "CIP"}}})
}

func (h *handler) equipmentNew(c *web.Ctx) error {
	return c.Render("equipment_form", "Add tank or line", equipmentForm{newMaster("/equipment", nil), equipmentKinds})
}

func (h *handler) equipmentEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := h.svc.EquipmentDetail(id)
	if err != nil {
		return err
	}
	e := v.Equipment
	return c.Render("equipment_form", "Edit "+e.Code, equipmentForm{oldMaster(path("/equipment/%d", id), map[string]string{"code": e.Code, "name": e.Name, "kind": e.Kind, "speed": web.FormatFloat(e.Speed), "capacity": web.FormatFloat(e.Capacity), "active": web.Checked(e.Active)}), equipmentKinds})
}

func (h *handler) equipmentSave(c *web.Ctx) error {
	m, id, err := savedMaster(c, "/equipment")
	if err != nil {
		return err
	}
	f := m.F
	e := domain.Equipment{Meta: store.Meta{ID: id}, Code: f.Text("code", "Code", 20, true), Name: f.Text("name", "Name", 60, true), Kind: f.Choice("kind", "Kind", equipmentKinds, true),
		Speed: f.Float("speed", "Nominal speed", 0, 200000, false), Capacity: f.Float("capacity", "Capacity", 0, 1e6, false), Active: m.active()}
	return finish(c, f, "equipment_form", "Tank or line", equipmentForm{m, equipmentKinds}, "Saved.", func() (string, error) {
		id, err := h.svc.SaveEquipment(c.Actor(), e)
		return path("/equipment/%d", id), err
	})
}

func (h *handler) equipmentClean(c *web.Ctx) error {
	return act(c, "/equipment/%d", "Cleaning saved.", func(id int64, f *web.Form) error {
		x := domain.Cleaning{EquipmentID: id, Kind: f.Text("kind", "Kind", 10, true), From: f.DateTime("from", "Start", true), To: f.DateTime("to", "End", true),
			Temp: f.Float("temp", "Temperature", 0, 150, false), OK: f.Bool("ok"), Note: f.Text("note", "Note", 200, false)}
		if !f.OK() {
			return formFault(f)
		}
		return h.svc.AddCleaning(c.Actor(), x)
	})
}

func (h *handler) beverageList(c *web.Ctx) error {
	l, err := h.svc.Beverages(false)
	if err != nil {
		return err
	}
	return c.Render("beverages", "Drinks", l)
}

func (h *handler) beverageShow(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := h.svc.BeverageDetail(id)
	if err != nil {
		return err
	}
	return c.Render("beverage", v.Beverage.Label(), struct {
		domain.BeveragePage
		F *web.Form
	}{v, web.NewForm(map[string]string{"unit": "kg"})})
}

func (h *handler) beverageNew(c *web.Ctx) error {
	return c.Render("beverage_form", "Add drink", newMaster("/beverages", map[string]string{"strength": "1"}))
}

func (h *handler) beverageEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := h.svc.BeverageDetail(id)
	if err != nil {
		return err
	}
	b, n := v.Beverage, web.FormatFloat
	return c.Render("beverage_form", "Edit "+b.Code, oldMaster(path("/beverages/%d", id), map[string]string{"code": b.Code, "name": b.Name, "syrup_brix": n(b.SyrupBrix), "syrup_tol": n(b.SyrupTol), "ratio": n(b.Ratio), "brix": n(b.Brix), "brix_tol": n(b.BrixTol),
		"co2": n(b.CO2), "co2_tol": n(b.CO2Tol), "hold_hours": n(b.HoldHours), "allergen": b.Allergen, "strength": web.IDString(b.Strength), "active": web.Checked(b.Active)}))
}

func (h *handler) beverageSave(c *web.Ctx) error {
	m, id, err := savedMaster(c, "/beverages")
	if err != nil {
		return err
	}
	f := m.F
	b := domain.Beverage{Meta: store.Meta{ID: id}, Code: f.Text("code", "Code", 20, true), Name: f.Text("name", "Name", 60, true),
		SyrupBrix: f.Float("syrup_brix", "Brix of the syrup", 0, 80, true), SyrupTol: f.Float("syrup_tol", "Tolerance of the syrup", 0.01, 5, true), Ratio: f.Float("ratio", "Water to syrup", 0, 50, true),
		Brix: f.Float("brix", "Brix of the drink", 0, 80, true), BrixTol: f.Float("brix_tol", "Tolerance of the drink", 0.01, 5, true), CO2: f.Float("co2", "CO2", 0, 8, false), CO2Tol: f.Float("co2_tol", "Tolerance of CO2", 0, 2, false),
		HoldHours: f.Float("hold_hours", "Life of the syrup", 1, 720, true), Allergen: f.Text("allergen", "Allergen", 40, false), Strength: f.Int("strength", "Strength", 1, 5, true), Active: m.active()}
	return finish(c, f, "beverage_form", "Drink", m, "Drink saved.", func() (string, error) {
		id, err := h.svc.SaveBeverage(c.Actor(), b)
		return path("/beverages/%d", id), err
	})
}

func (h *handler) materialSet(c *web.Ctx) error {
	return act(c, "/beverages/%d", "Recipe saved. Batches that have started keep the old one.", func(id int64, f *web.Form) error {
		m := domain.Material{BeverageID: id, Name: f.Text("name", "Material", 60, true), Unit: f.Text("unit", "Unit", 10, true), Per1000: f.Float("per_1000", "Amount", 0.0001, 1e6, true)}
		if !f.OK() {
			return formFault(f)
		}
		return h.svc.SetMaterial(c.Actor(), m)
	})
}

func (h *handler) materialRemove(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	b, err := h.svc.RemoveMaterial(c.Actor(), id)
	if err != nil {
		return err
	}
	return c.Redirect(path("/beverages/%d", b), "ok", "Material removed from the recipe.")
}

type articleForm struct {
	masterForm
	Drinks []web.Option
}

type articleRow struct {
	domain.Article
	Drink string
}

func (h *handler) articleList(c *web.Ctx) error {
	l, err := h.svc.Articles(false)
	if err != nil {
		return err
	}
	drinks, err := h.svc.Beverages(false)
	if err != nil {
		return err
	}
	rows := make([]articleRow, 0, len(l))
	for _, a := range l {
		r := articleRow{Article: a}
		for _, b := range drinks {
			if b.ID == a.BeverageID {
				r.Drink = b.Label()
			}
		}
		rows = append(rows, r)
	}
	return c.Render("articles", "Articles", rows)
}

func (h *handler) articlePage(c *web.Ctx, title string, m masterForm) error {
	drinks, err := h.beverageOptions(true)
	if err != nil {
		return err
	}
	return c.Render("article_form", title, articleForm{m, drinks})
}

func (h *handler) articleNew(c *web.Ctx) error {
	return h.articlePage(c, "Add article", newMaster("/articles", nil))
}

func (h *handler) articleEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	a, err := h.svc.Article(id)
	if err != nil {
		return err
	}
	return h.articlePage(c, "Edit article", oldMaster("/articles", map[string]string{"code": a.Code, "name": a.Name, "beverage_id": web.IDString(a.BeverageID), "ml": web.FormatFloat(a.Ml), "min_fill": web.FormatFloat(a.MinFill),
		"per_case": web.IDString(a.PerCase), "per_pallet": web.IDString(a.PerPallet), "months": web.IDString(a.Months), "active": web.Checked(a.Active)}))
}

func (h *handler) articleSave(c *web.Ctx) error {
	m, id, err := savedMaster(c, "/articles")
	if err != nil {
		return err
	}
	drinks, err := h.beverageOptions(true)
	if err != nil {
		return err
	}
	f := m.F
	a := domain.Article{Meta: store.Meta{ID: id}, Code: f.Text("code", "Code", 20, true), Name: f.Text("name", "Name", 60, true), BeverageID: f.ID("beverage_id", "Drink", true), Ml: f.Float("ml", "Content", 1, 100000, true), MinFill: f.Float("min_fill", "Lowest mean fill", 0, 100000, true),
		PerCase: f.Int("per_case", "Containers in a case", 1, 1000, true), PerPallet: f.Int("per_pallet", "Cases on a pallet", 1, 1000, true), Months: f.Int("months", "Shelf life", 1, 60, true), Active: m.active()}
	return finish(c, f, "article_form", "Article", articleForm{m, drinks}, "Article saved.", func() (string, error) { return "/articles", h.svc.SaveArticle(c.Actor(), a) })
}
