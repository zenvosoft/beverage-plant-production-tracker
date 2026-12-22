package domain

import (
	"encoding/csv"
	"strconv"
	"strings"

	"zenvosoft.com/beverage-plant-production-tracker/internal/platform/fault"
)

// Counter is a line of the counter file.
type Counter struct {
	Lot              string
	Filled, Rejected int64
}

// ReadCounters reads a CSV text with the columns lot, filled and rejected.
// Commas and semicolons are accepted.
func ReadCounters(text string) ([]Counter, error) {
	text = strings.TrimSpace(strings.TrimPrefix(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text), "\ufeff"))
	if text == "" {
		return nil, fault.Invalid("text", "Choose a file or paste the lines.")
	}
	first, _, _ := strings.Cut(text, "\n")
	r := csv.NewReader(strings.NewReader(text))
	r.TrimLeadingSpace = true
	if strings.Contains(first, ";") {
		r.Comma = ';'
	}
	rows, err := r.ReadAll()
	if err != nil {
		return nil, fault.Invalid("text", "The file is not a valid table: %v", err)
	}
	if !same(strings.Join(rows[0], ","), "lot,filled,rejected") {
		return nil, fault.Invalid("text", "The first line must be lot,filled,rejected.")
	}
	if len(rows) == 1 {
		return nil, fault.Invalid("text", "The file has no lines after the header.")
	}
	out := make([]Counter, 0, len(rows)-1)
	for i, row := range rows[1:] {
		filled, e1 := strconv.ParseInt(strings.TrimSpace(row[1]), 10, 64)
		rejected, e2 := strconv.ParseInt(strings.TrimSpace(row[2]), 10, 64)
		if e1 != nil || e2 != nil || filled < 0 || rejected < 0 {
			return nil, fault.Invalid("text", "Line %d: the counters must be whole numbers.", i+2)
		}
		out = append(out, Counter{strings.TrimSpace(row[0]), filled, rejected})
	}
	return out, nil
}
