// Command beverage-plant-production-tracker follows soft drinks from the syrup
// room through filling to the pallet.
package main

import (
	"log"

	"zenvosoft.com/beverage-plant-production-tracker/internal/domain"
	"zenvosoft.com/beverage-plant-production-tracker/internal/handlers"
	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/auth"
	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/web"
	"zenvosoft.com/beverage-plant-production-tracker/ui"
)

func main() {
	app, err := web.New(web.Config{
		Name:    "Beverage Plant Production Tracker",
		Tagline: "Follow syrup, filling and packing runs",
		Accent:  "#9f1239",
		Port:    8081,
		RoleNames: map[string]string{
			auth.Viewer:     "Viewer",
			auth.Operator:   "Operator",
			auth.Supervisor: "Shift leader",
		},
		Nav: []web.NavItem{
			{Label: "Plant now", Path: "/dashboard", Role: auth.Viewer},
			{Label: "Syrup batches", Path: "/syrup", Role: auth.Viewer},
			{Label: "Filling runs", Path: "/runs", Role: auth.Viewer},
			{Label: "Tanks and lines", Path: "/equipment", Role: auth.Viewer},
			{Label: "Trace a lot", Path: "/trace", Role: auth.Viewer},
			{Label: "Report", Path: "/report", Role: auth.Viewer},
			{Label: "Import counters", Path: "/import", Role: auth.Operator},
			{Label: "Drinks", Path: "/beverages", Role: auth.Viewer},
			{Label: "Articles", Path: "/articles", Role: auth.Viewer},
			{Label: "Plant rules", Path: "/settings", Role: auth.Supervisor},
		},
		Templates: ui.Templates,
		Static:    ui.Static,
	})
	if err != nil {
		log.Fatal(err)
	}
	svc := domain.New(app.DB, app.Audit)
	handlers.Register(app, svc)
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
