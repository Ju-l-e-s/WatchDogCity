package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
)

type CouncilListing struct {
	CouncilID     string
	Title         string
	Category      string
	Date          string
	DateFromTitle bool
	Unambiguous   bool
	URL           string
	Summary       string
}

type PDFItem struct {
	Title string
	URL   string
}

type Scraper struct {
	listURL string
}

func NewScraper(listURL string) *Scraper {
	return &Scraper{listURL: listURL}
}

func (sc *Scraper) ScrapeCouncilList(ctx context.Context) ([]CouncilListing, error) {
	doc, err := fetchDocument(ctx, sc.listURL)
	if err != nil {
		return nil, fmt.Errorf("http get list page: %w", err)
	}

	var listings []CouncilListing
	doc.Find("li.list__item").Each(func(_ int, s *goquery.Selection) {
		link := s.Find("a.publications-list-item__title-link")
		url, _ := link.Attr("href")
		if url == "" {
			return
		}
		title := strings.TrimSpace(link.Text())

		// Tentative d'extraction du résumé avec plusieurs sélecteurs possibles
		summary := strings.TrimSpace(s.Find(".publications-list-item__excerpt").Text())
		if summary == "" {
			summary = strings.TrimSpace(s.Find(".publications-list-item__text").Text())
		}
		if summary == "" {
			summary = strings.TrimSpace(s.Find(".publications-list-item__content").Text())
		}

		category := strings.TrimSpace(s.Find("span.theme").Text())
		if category == "" {
			category = "Conseil municipal"
		}

		pubDate, _ := s.Find("time").Attr("datetime")
		// The municipality can publish a title with the wrong year. A council
		// cannot take place after its deliberations have been published.
		sessionDate, correctedTitle := councilDateAndTitle(title, pubDate)
		dateFromTitle := sessionDate != ""
		if sessionDate == "" {
			sessionDate = pubDate
		}
		if sessionDate == "" {
			log.Printf("warn: council %q has no date (no <time datetime> and no date in title) — skipping", title)
			return
		}
		listings = append(listings, CouncilListing{
			CouncilID:     url,
			Title:         correctedTitle,
			Category:      normalizeCategory(category, title),
			Date:          sessionDate,
			DateFromTitle: dateFromTitle,
			Unambiguous:   dateFromTitle && title == correctedTitle && sessionDate <= pubDate && strings.Contains(strings.ToLower(title), "conseil municipal"),
			URL:           url,
			Summary:       strings.Replace(summary, title, correctedTitle, 1),
		})
	})
	return listings, nil
}

func (sc *Scraper) ScrapePDFLinks(ctx context.Context, councilURL string) ([]PDFItem, error) {
	doc, err := fetchDocument(ctx, councilURL)
	if err != nil {
		return nil, err
	}

	var items []PDFItem
	doc.Find(".telecharger-item").Each(func(_ int, s *goquery.Selection) {
		title := strings.TrimSpace(s.Find(".telecharger-item__title").Text())
		link := s.Find("a.telecharger-item__link")
		href, exists := link.Attr("href")

		if exists && strings.HasSuffix(strings.ToLower(href), ".pdf") && isDeliberationPDFTitle(title) {
			items = append(items, PDFItem{
				Title: title,
				URL:   href,
			})
		}
	})
	// Distinct documents sometimes point to the same municipal URL. Repair a
	// mismatched link only when the filename implied by its label exists.
	for i := 0; i < len(items); i++ {
		for j := 0; j < i; j++ {
			if items[i].URL != items[j].URL {
				continue
			}
			repaired := false
			for _, index := range []int{j, i} {
				candidate := pdfURLFromTitle(items[index].URL, items[index].Title)
				if candidate != "" && candidate != items[index].URL && pdfURLExists(ctx, candidate) {
					log.Printf("warn: duplicate municipal PDF link %s; using verified %s for %s", items[index].URL, candidate, items[index].Title)
					items[index].URL = candidate
					repaired = true
					break
				}
			}
			if !repaired {
				return nil, fmt.Errorf("duplicate PDF link %s for %q and %q", items[i].URL, items[j].Title, items[i].Title)
			}
		}
	}
	return items, nil
}

// Agendas, budget annexes and maquettes are source documents, not separate
// voted deliberations. Their PDFs must not replace a missing decision in the
// expected-ID manifest or be counted in the newsletter.
func isDeliberationPDFTitle(title string) bool {
	label := strings.ToLower(strings.TrimSpace(title))
	if strings.HasPrefix(label, "ordre du jour") || strings.HasPrefix(label, "odj ") {
		return false
	}
	return !strings.Contains(label, "maquette")
}

func councilDateAndTitle(title, published string) (string, string) {
	session := parseDateFromTitle(title)
	publicationDate, pubErr := time.Parse("2006-01-02", published)
	sessionDate, sessionErr := time.Parse("2006-01-02", session)
	if sessionErr != nil {
		return "", title
	}
	if pubErr != nil || !sessionDate.After(publicationDate) {
		return session, title
	}
	for _, year := range []int{publicationDate.Year(), publicationDate.Year() - 1} {
		candidate := time.Date(year, sessionDate.Month(), sessionDate.Day(), 0, 0, 0, 0, time.UTC)
		if candidate.Month() != sessionDate.Month() || candidate.Day() != sessionDate.Day() || candidate.After(publicationDate) || publicationDate.Sub(candidate) > 365*24*time.Hour {
			continue
		}
		fixed := strings.Replace(title, fmt.Sprint(sessionDate.Year()), fmt.Sprint(year), 1)
		log.Printf("warn: council title date %s is after publication %s; using %s", session, published, candidate.Format("2006-01-02"))
		return candidate.Format("2006-01-02"), fixed
	}
	// No plausible year correction: use the publication date as a fallback,
	// without treating it as a reliable session date on later rescans.
	return "", title
}

var pdfLabelRE = regexp.MustCompile(`(?i)\bD\s*(\d{1,2})\s*[-–—]?\s*(\d{4})[_-](\d{2,3})\b`)

func pdfURLFromTitle(href, title string) string {
	match := pdfLabelRE.FindStringSubmatch(title)
	parsed, err := url.Parse(href)
	if match == nil || err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return ""
	}
	number, _ := strconv.Atoi(match[1])
	sequence, _ := strconv.Atoi(match[3])
	parsed.Path = path.Join(path.Dir(parsed.Path), fmt.Sprintf("D%02d-%s_%03d.pdf", number, match[2], sequence))
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String()
}

func pdfURLExists(ctx context.Context, href string) bool {
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, href, nil)
	if err != nil {
		return false
	}
	response, err := (&http.Client{Timeout: 10 * time.Second}).Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	return response.StatusCode == http.StatusOK && strings.HasPrefix(strings.ToLower(response.Header.Get("Content-Type")), "application/pdf")
}

func (sc *Scraper) ScrapeNextCouncilDate(ctx context.Context, url string) (string, error) {
	doc, err := fetchDocument(ctx, url)
	if err != nil {
		return "", err
	}

	var dates []string
	doc.Find(".infowidget .rte ul li strong").Each(func(_ int, s *goquery.Selection) {
		if text := strings.TrimSpace(s.Text()); text != "" {
			dates = append(dates, text)
		}
	})
	return nextCouncilDateFromTexts(dates, time.Now()), nil
}

func nextCouncilDateFromTexts(dates []string, now time.Time) string {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	year := now.Year()
	previousMonthDay := 0
	var fallback string
	dateRe := regexp.MustCompile(`(?i)(?:lundi|mardi|mercredi|jeudi|vendredi|samedi|dimanche)?\s*(\d{1,2})\s+([a-zéû]+)(?:\s+(\d{4}))?`)

	for _, raw := range dates {
		text := strings.TrimSpace(raw)
		if text == "" {
			continue
		}
		if fallback == "" {
			fallback = text
		}
		m := dateRe.FindStringSubmatch(text)
		if m == nil {
			continue
		}

		day, _ := strconv.Atoi(m[1])
		monthName := strings.ToLower(m[2])
		monthNumStr, ok := frMonthMap[monthName]
		if !ok {
			continue
		}
		month, _ := strconv.Atoi(monthNumStr)

		if m[3] != "" {
			year, _ = strconv.Atoi(m[3])
		} else if previousMonthDay > 0 && month*100+day < previousMonthDay {
			// The list spans a year boundary. Advance the year only when the
			// schedule itself wraps from December back to an earlier month.
			year++
		}

		parsedDate := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
		if !parsedDate.Before(today) {
			return text
		}
		previousMonthDay = month*100 + day
	}

	return fallback
}

func fetchDocument(ctx context.Context, url string) (*goquery.Document, error) {
	client := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	limited := http.MaxBytesReader(nil, resp.Body, 10<<20)
	return goquery.NewDocumentFromReader(limited)
}

var frMonthMap = map[string]string{
	"janvier": "01", "fevrier": "02", "février": "02", "mars": "03",
	"avril": "04", "mai": "05", "juin": "06", "juillet": "07",
	"aout": "08", "août": "08", "septembre": "09", "octobre": "10",
	"novembre": "11", "decembre": "12", "décembre": "12",
}

// parseDateFromTitle extracts the actual council session date from a French title like
// "Délibérations du conseil municipal du 21 avril 2026" → "2026-04-21".
// Returns "" if no date can be parsed.
func parseDateFromTitle(title string) string {
	// Match "du <day> <month> <year>" or "le <day> <month> <year>"
	re := regexp.MustCompile(`(?i)(?:du|le)\s+(\d{1,2})(?:er|ᵉʳ)?\s+([a-zéû]+)\s+(\d{4})`)
	m := re.FindStringSubmatch(strings.ToLower(title))
	if m == nil {
		return ""
	}
	monthNum, ok := frMonthMap[m[2]]
	if !ok {
		return ""
	}
	day, _ := strconv.Atoi(m[1])
	month, _ := strconv.Atoi(monthNum)
	year, _ := strconv.Atoi(m[3])
	date := fmt.Sprintf("%04d-%02d-%02d", year, month, day)
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return ""
	}
	return date
}

func normalizeCategory(cat, title string) string {
	catLow := strings.ToLower(cat)
	titleLow := strings.ToLower(title)
	if strings.Contains(catLow, "ccas") || strings.Contains(catLow, "centre communal") ||
		strings.Contains(titleLow, "ccas") || strings.Contains(titleLow, "centre communal") {
		return "CCAS"
	}
	if strings.Contains(catLow, "estey") || strings.Contains(titleLow, "estey") {
		return "Estey"
	}
	return "Conseil municipal"
}
