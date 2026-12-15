package main

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type columnFilter struct {
	Field, Op, A, B string
	Low, High       float64
	Start, End      time.Time
	Status          []string
}
type filterDraft struct {
	columnFilter
	Focus int
	Error string
}

func filterOperators(field string) []string {
	switch field {
	case "Age":
		return []string{"older than", "newer than", "between"}
	case "Date":
		return []string{"before", "after", "between"}
	case "Size":
		return []string{"greater than", "less than", "between"}
	case "Used":
		return []string{"any of"}
	default:
		return []string{"contains", "starts with", "ends with", "equals"}
	}
}

var quantityPattern = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)\s*([a-zA-Z]*)$`)

func parseQuantity(value string, age bool) (float64, error) {
	parts := quantityPattern.FindStringSubmatch(strings.TrimSpace(value))
	if parts == nil {
		return 0, fmt.Errorf("Enter a positive number with a unit.")
	}
	n, err := strconv.ParseFloat(parts[1], 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, fmt.Errorf("Number is too large.")
	}
	units := map[string]float64{"": 1, "b": 1, "kb": 1e3, "mb": 1e6, "gb": 1e9, "tb": 1e12, "kib": 1024, "mib": 1048576, "gib": 1073741824, "tib": 1099511627776}
	if age {
		units = map[string]float64{"h": 3600, "d": 86400, "w": 604800, "mo": 2592000, "y": 31536000}
	}
	factor, ok := units[strings.ToLower(parts[2])]
	if !ok {
		if age {
			return 0, fmt.Errorf("Use h, d, w, mo (30 days), or y (365 days).")
		}
		return 0, fmt.Errorf("Use B, KB, MB, GB, TB, KiB, MiB, GiB, or TiB.")
	}
	result := n * factor
	if math.IsInf(result, 0) {
		return 0, fmt.Errorf("Number is too large.")
	}
	return result, nil
}
func compileFilter(d filterDraft) (columnFilter, error) {
	f := d.columnFilter
	valid := false
	for _, op := range filterOperators(f.Field) {
		if f.Op == op {
			valid = true
		}
	}
	if !valid {
		return f, fmt.Errorf("Choose a filter operation.")
	}
	f.A = strings.TrimSpace(f.A)
	f.B = strings.TrimSpace(f.B)
	if f.Field == "Used" {
		if len(f.Status) == 0 {
			return f, fmt.Errorf("Choose at least one status, or clear this filter.")
		}
		return f, nil
	}
	if f.A == "" || f.Op == "between" && f.B == "" {
		return f, fmt.Errorf("Enter a value in each required field.")
	}
	var err error
	switch f.Field {
	case "Age", "Size":
		f.Low, err = parseQuantity(f.A, f.Field == "Age")
		if err != nil {
			return f, err
		}
		if f.Op == "between" {
			f.High, err = parseQuantity(f.B, f.Field == "Age")
			if err != nil {
				return f, err
			}
			if f.Low > f.High {
				return f, fmt.Errorf("The lower bound must not exceed the upper bound.")
			}
		}
	case "Date":
		f.Start, err = time.ParseInLocation("2006-01-02", f.A, time.Local)
		if err != nil {
			return f, fmt.Errorf("Use dates in YYYY-MM-DD format.")
		}
		if f.Op == "between" {
			f.End, err = time.ParseInLocation("2006-01-02", f.B, time.Local)
			if err != nil {
				return f, fmt.Errorf("Use dates in YYYY-MM-DD format.")
			}
			if f.Start.After(f.End) {
				return f, fmt.Errorf("The first date must not follow the second.")
			}
			f.End = f.End.AddDate(0, 0, 1)
		}
	}
	return f, nil
}
func (f columnFilter) matches(r Row, now time.Time) bool {
	switch f.Field {
	case "Used":
		for _, s := range f.Status {
			if s == "No containers" && len(r.Containers) == 0 || s == "Container referenced" && len(r.Containers) > 0 || s == "Build intermediate" && r.Image.Kind == kindIntermediate {
				return true
			}
		}
		return false
	case "Date":
		switch f.Op {
		case "before":
			return r.Image.Created.Before(f.Start)
		case "after":
			return !r.Image.Created.Before(f.Start.AddDate(0, 0, 1))
		default:
			return !r.Image.Created.Before(f.Start) && r.Image.Created.Before(f.End)
		}
	case "Age", "Size":
		value := float64(r.Image.Size)
		if f.Field == "Age" {
			value = now.Sub(r.Image.Created).Seconds()
		}
		switch f.Op {
		case "older than", "greater than":
			return value > f.Low
		case "newer than", "less than":
			return value < f.Low
		default:
			return value >= f.Low && value <= f.High
		}
	default:
		value := r.Repo
		if f.Field == "Tag" {
			value = r.Tag
		} else if f.Field == "ID" {
			value = r.Image.ID
		}
		value = strings.ToLower(value)
		query := strings.ToLower(f.A)
		switch f.Op {
		case "starts with":
			return strings.HasPrefix(value, query)
		case "ends with":
			return strings.HasSuffix(value, query)
		case "equals":
			return value == query
		default:
			return strings.Contains(value, query)
		}
	}
}
func fieldLabel(field string) string {
	for _, c := range columns {
		if c.Field == field {
			return c.Label
		}
	}
	return field
}
func (f columnFilter) label() string {
	if f.Field == "Used" {
		return "Status: " + strings.Join(f.Status, " / ")
	}
	label := fieldLabel(f.Field) + " " + f.Op + " " + f.A
	if f.Op == "between" {
		label += " and " + f.B
	}
	return label
}
func (m *model) openColumnFilter(field string) {
	f, ok := m.filters[field]
	if !ok {
		f = columnFilter{Field: field, Op: filterOperators(field)[0]}
	}
	f.Status = append([]string(nil), f.Status...)
	m.draft = filterDraft{columnFilter: f, Focus: 1}
	if field == "Used" {
		m.draft.Focus = 0
	}
	m.panel = "filter"
	m.filterEditing = false
}
func (m *model) setColumnFilter(f columnFilter) {
	// Copy on change so draft edits and cached model values cannot mutate an
	// already applied query. Column predicates combine with AND.
	next := make(map[string]columnFilter, len(m.filters)+1)
	for k, v := range m.filters {
		next[k] = v
	}
	next[f.Field] = f
	m.filters = next
}
func (m *model) clearColumnFilter(field string) {
	next := make(map[string]columnFilter, len(m.filters))
	for k, v := range m.filters {
		if k != field {
			next[k] = v
		}
	}
	m.filters = next
}
func (m *model) filterKey(key tea.KeyMsg) {
	switch key.Type {
	case tea.KeyEsc:
		m.panel = ""
		return
	case tea.KeyEnter:
		f, err := compileFilter(m.draft)
		if err != nil {
			m.draft.Error = err.Error()
			return
		}
		m.setColumnFilter(f)
		m.panel = ""
		m.top = 0
		m.focus = 0
		m.clamp()
		return
	case tea.KeyTab:
		if m.draft.Op == "between" {
			m.draft.Focus = 3 - max(1, m.draft.Focus)
		} else {
			m.draft.Focus = 1
		}
		return
	}
	var value *string
	if m.draft.Focus == 1 {
		value = &m.draft.A
	} else if m.draft.Focus == 2 {
		value = &m.draft.B
	}
	if value == nil {
		return
	}
	switch key.Type {
	case tea.KeyBackspace:
		runes := []rune(*value)
		if len(runes) > 0 {
			*value = string(runes[:len(runes)-1])
		}
	case tea.KeyCtrlU:
		*value = ""
	case tea.KeyRunes:
		*value += string(key.Runes)
	}
	m.draft.Error = ""
}
