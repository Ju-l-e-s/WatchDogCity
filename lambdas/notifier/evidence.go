package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/watchdog/shared"
)

var errMismatch = errors.New("source or approved content changed")

func (c *councilRec) verified() (NewsletterParams, error) {
	var p NewsletterParams
	if c.CouncilID == "" || c.Category != "Conseil municipal" || c.CompletenessVersion != 3 || !c.ready() ||
		!c.Checks || c.Date != c.Session || c.Unsafe || c.NewsletterDraftOnly || c.NewsletterSentAt != "" || c.Proof != shared.NewsletterProof(c.CouncilID, c.Date, c.Site, c.NewsletterParamsJSON) ||
		json.Unmarshal([]byte(c.NewsletterParamsJSON), &p) != nil || p.TotalDelibsInCouncil != c.Total || p.FactCheckVersion != 2 {
		return p, errMismatch
	}
	if _, err := time.Parse(time.DateOnly, c.Date); err != nil {
		return p, errMismatch
	}
	if _, err := render(p); err != nil {
		return p, err
	}
	return p, nil
}

func (d *notifierDeps) publicRead(ctx context.Context, address string, max int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := d.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("public check HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil || len(raw) == 0 || int64(len(raw)) > max {
		return nil, errors.New("unreadable public resource")
	}
	return raw, nil
}

func (d *notifierDeps) checkSite(ctx context.Context, c *councilRec) error {
	if c.SitePending || c.PublishPending {
		return errors.New("publication pending")
	}
	page, err := d.publicRead(ctx, website+"/", 2<<20)
	if err != nil {
		return err
	}
	if !bytes.Contains(page, []byte("app.js")) {
		return errors.New("public application missing")
	}
	if _, err := d.publicRead(ctx, website+"/app.js", 4<<20); err != nil {
		return err
	}
	raw, err := d.publicRead(ctx, website+"/data.json", 16<<20)
	if err != nil {
		return err
	}
	var data struct {
		Councils []struct {
			ID, Date, Revision string
			Partial            bool
			Expected           int `json:"expected_pdfs"`
			Available          int `json:"available_pdfs"`
			Deliberations      []struct{ ID string }
		}
	}
	if err = json.Unmarshal(raw, &data); err != nil {
		return err
	}
	found := false
	for _, row := range data.Councils {
		if row.ID != c.CouncilID {
			continue
		}
		if found || row.Date != c.Date || row.Partial || row.Revision != c.Site.Revision() || row.Expected != c.Total || row.Available != c.Total || len(row.Deliberations) != c.Total {
			return errors.New("publication incomplete or obsolete")
		}
		seen := map[string]bool{}
		for _, doc := range row.Deliberations {
			if seen[doc.ID] || c.Site.Files[doc.ID] == "" {
				return errors.New("public manifest differs")
			}
			seen[doc.ID] = true
		}
		found = true
	}
	if !found {
		return errors.New("session missing from public site")
	}
	return nil
}

func municipal(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host == "www.mairie-begles.fr" && u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

var decisionNumber = regexp.MustCompile(`(?i)^D([0-9]+)[_-]`)

// The dispatch gate deliberately rejects ambiguous links, including repaired
// duplicates. It never mutates the source, the analysis or the site.
func (d *notifierDeps) checkSources(ctx context.Context, c *councilRec) error {
	if !municipal(c.CouncilID) {
		return errMismatch
	}
	page, err := d.publicRead(ctx, c.CouncilID, 4<<20)
	if err != nil {
		return err
	}
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(page))
	if err != nil {
		return err
	}
	urls := map[string]string{}
	numbers := map[int]bool{}
	invalid := false
	doc.Find(".telecharger-item").Each(func(_ int, s *goquery.Selection) {
		title := strings.ToLower(strings.TrimSpace(s.Find(".telecharger-item__title").Text()))
		if strings.HasPrefix(title, "ordre du jour") || strings.HasPrefix(title, "odj ") || strings.Contains(title, "maquette") {
			return
		}
		links := s.Find("a.telecharger-item__link")
		href, _ := links.Attr("href")
		id := path.Base(href)
		if title == "" || links.Length() != 1 || !municipal(href) || c.Site.Files[id] == "" || urls[id] != "" {
			invalid = true
			return
		}
		if m := decisionNumber.FindStringSubmatch(id); m != nil {
			n, _ := strconv.Atoi(m[1])
			if n < 1 || n > c.Total || numbers[n] {
				invalid = true
			}
			numbers[n] = true
		}
		urls[id] = href
	})
	if invalid || len(urls) != c.Total || len(numbers) != c.Total {
		return errMismatch
	}
	for _, id := range c.Manifest {
		row, err := d.ddb.GetItem(ctx, &dynamodb.GetItemInput{TableName: &d.deliberationsTable, Key: map[string]types.AttributeValue{"id": &types.AttributeValueMemberS{Value: id}}, ConsistentRead: aws.Bool(true)})
		if err != nil {
			return err
		}
		var stored struct {
			Council string              `dynamodbav:"council_id"`
			URL     string              `dynamodbav:"pdf_url"`
			Facts   *shared.SourceFacts `dynamodbav:"source_facts"`
		}
		if attributevalue.UnmarshalMap(row.Item, &stored) != nil || stored.Council != c.CouncilID || stored.URL != urls[id] || !stored.Facts.Reviewed() || shared.SiteFingerprint(row.Item) != c.Site.Files[id] {
			return errMismatch
		}
		pdf, err := d.publicRead(ctx, stored.URL, 32<<20)
		if err != nil {
			return err
		}
		if !bytes.HasPrefix(pdf, []byte("%PDF-")) || fmt.Sprintf("%x", sha256.Sum256(pdf)) != stored.Facts.PDFSHA256 {
			return errMismatch
		}
	}
	return nil
}
