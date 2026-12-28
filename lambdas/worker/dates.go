package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

const monthName = `(?:janvier|février|mars|avril|mai|juin|juillet|août|septembre|octobre|novembre|décembre)`
const dayNumber = `(?:[12][0-9]|3[01]|0?[1-9](?:er)?)`

var dateRange = regexp.MustCompile(`\bdu (` + dayNumber + ` ` + monthName + `)(?: (20[0-9]{2}))? au (` + dayNumber + ` ` + monthName + ` 20[0-9]{2})\b`)
var calendarHeading = regexp.MustCompile(`\bcalendrier (?:suivant )?(?:pour |de )?(20[0-9]{2}) *:`)
var calendarDays = regexp.MustCompile(`\b(` + dayNumber + `(?:(?:, | et )` + dayNumber + `)*) (` + monthName + `)\b`)
var daySeparator = regexp.MustCompile(`, | et `)

func dateText(text string) string {
	return strings.ReplaceAll(strings.ToLower(canonicalQuote(text)), "aout", "août")
}

// A year omitted on the first date can be shared within a calendar year.
func periods(text string) map[string]string {
	out := map[string]string{}
	for _, m := range dateRange.FindAllStringSubmatch(text, -1) {
		year := m[2]
		if year == "" {
			year = m[3][len(m[3])-4:]
		}
		out[m[1]+" "+year+" au "+m[3]] = m[3]
	}
	return out
}

func days(text string) []string {
	var out []string
	for _, m := range calendarDays.FindAllStringSubmatch(text, -1) {
		for _, d := range daySeparator.Split(m[1], -1) {
			out = append(out, strings.TrimSuffix(strings.TrimLeft(d, "0"), "er")+" "+m[2])
		}
	}
	return out
}

// A lower bound for each operative calendar. Separate labels may cover
// different dates. The verifier still checks the public and year of each.
func missingCalendar(source string, fields []string) bool {
	for _, article := range strings.Split(source, "article ")[1:] {
		header := calendarHeading.FindStringSubmatch(article)
		if header == nil {
			continue
		}
		list := days(strings.SplitN(article, header[0], 2)[1])
		if len(list) < 3 {
			continue
		}
		printed := map[string]bool{}
		for _, field := range fields {
			if strings.Contains(field, header[1]) {
				for _, d := range days(dateText(field)) {
					printed[d] = true
				}
			}
		}
		for _, d := range list {
			if !printed[d] {
				return true
			}
		}
	}
	return false
}

func checkPublicDates(ctx context.Context, pdf []byte, r *GeminiResult) error {
	fields := append([]string{r.Title, r.Summary}, r.KeyPoints...)
	for _, p := range []*string{r.AnalysisData.Decision, r.AnalysisData.Contexte, r.AnalysisData.Impacts, r.AnalysisData.PointsDebattus} {
		if p != nil {
			fields = append(fields, *p)
		}
	}
	var pages []int
	calendar := false
	for _, f := range r.CriticalFacts {
		if f.Audience != "EXTRACTION" {
			fields = append(fields, f.Text())
		}
		if f.Kind == "DECISION" || f.Kind == "DATE" || f.Kind == "CIVIC_SCOPE" || f.Kind == "IMPACT" {
			pages = append(pages, f.Evidence.Page)
			calendar = calendar || strings.Contains(dateText(f.Evidence.Excerpt), "calendrier")
		}
	}
	text := dateText(strings.Join(fields, " | "))
	shown := periods(text)
	calendar = calendar || strings.Contains(text, "calendrier") || strings.Contains(text, "dimanches")
	if !calendar && len(shown) == 0 {
		return nil
	}
	seen := map[int]bool{}
	for _, n := range pages {
		// An article listing successive phases can continue on the next page.
		for _, page := range []int{n, n + 1} {
			if seen[page] {
				continue
			}
			seen[page] = true
			raw, err := fundingPageText(ctx, pdf, page)
			if err != nil {
				continue
			}
			source := dateText(raw)
			for period, end := range periods(source) {
				if _, ok := shown[period]; ok {
					continue
				}
				for _, printedEnd := range shown {
					if printedEnd == end {
						return fmt.Errorf("%w: distinct period omitted on page %d", errFactCheckReview, page)
					}
				}
			}
			if calendar && missingCalendar(source, fields) {
				return fmt.Errorf("%w: public calendar incomplete on page %d", errFactCheckReview, page)
			}
		}
	}
	return nil
}
