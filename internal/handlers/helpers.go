package handlers

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/fault"
	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/web"
)

func path(format string, args ...any) string { return fmt.Sprintf(format, args...) }

// round and dec give figures with two decimals for JSON and CSV.
func round(v float64) float64 {
	x, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'f', 2, 64), 64)
	return x
}

func dec(v float64) string { return web.FormatFloat(round(v)) }

// formFault turns the errors of a small form into one message.
func formFault(f *web.Form) error {
	msgs := make([]string, 0, len(f.Errors))
	for _, m := range f.Errors {
		msgs = append(msgs, m)
	}
	sort.Strings(msgs)
	return fault.Invalid("", "%s", strings.Join(msgs, " "))
}

// act reads a small form on a record page, runs one change and returns to
// the page with a message.
func act(c *web.Ctx, back, done string, do func(id int64, f *web.Form) error) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	if err := do(id, c.Form()); err != nil {
		return err
	}
	return c.Redirect(path(back, id), "ok", done)
}

// finish completes a form page: it saves when the form is valid, and shows
// the form again with its errors otherwise.
func finish(c *web.Ctx, f *web.Form, page, title string, data any, done string, save func() (string, error)) error {
	if f.OK() {
		to, err := save()
		if err == nil {
			return c.Redirect(to, "ok", done)
		}
		if !f.Absorb(err) {
			return err
		}
	}
	return c.RenderInvalid(page, title, data)
}

// reason reads the text that explains a decision.
func reason(f *web.Form, required bool) (string, error) {
	r := f.Text("reason", "Reason", 300, required)
	if !f.OK() {
		return "", formFault(f)
	}
	return r, nil
}

func options[T any](list []T, err error, label func(T) (int64, string)) ([]web.Option, error) {
	out := make([]web.Option, 0, len(list))
	for _, x := range list {
		id, text := label(x)
		out = append(out, web.Option{Value: web.IDString(id), Label: text})
	}
	return out, err
}

// masterForm is the add or edit page of a master record.
type masterForm struct {
	F    *web.Form
	New  bool
	Back string
}

func newMaster(back string, values map[string]string) masterForm {
	return masterForm{web.NewForm(values), true, back}
}

func oldMaster(back string, values map[string]string) masterForm {
	return masterForm{web.NewForm(values), false, back}
}

// savedMaster reads the posted form. The ID is 0 on an add page.
func savedMaster(c *web.Ctx, back string) (masterForm, int64, error) {
	m := masterForm{c.Form(), c.R.PathValue("id") == "", back}
	if m.New {
		return m, 0, nil
	}
	id, err := c.PathID()
	return m, id, err
}

// active is true for a new record, and the check box otherwise.
func (m masterForm) active() bool { return m.New || m.F.Bool("active") }

// lines splits a text area into its rows without empty ones.
func lines(text string) []string {
	var out []string
	for _, l := range strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' }) {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}
