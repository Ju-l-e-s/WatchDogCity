package main

import (
	"bytes"
	_ "embed"
	"errors"
	"html/template"
	"strings"
)

const website = "https://lobservatoiredebegles.fr"
const senderName = "L'Observatoire de Bègles"

// Static, reviewed adaptation of docs/email-templates/brevo_template_active_7.html.
// Never execute provider expressions interpolated from municipal content.
//
//go:embed production.gohtml
var productionHTML string

var productionTemplate = template.Must(template.New("production").Parse(productionHTML))

func render(p NewsletterParams) (string, error) {
	var buf bytes.Buffer
	if p.WebsiteURL != website || p.FactCheckVersion != 2 || p.EmailSubject == "" || strings.ContainsAny(p.EmailSubject, "{}\r\n") || p.CouncilDate == "" || p.TotalDelibsInCouncil < 1 || len(p.Adopted)+len(p.Tensions)+len(p.Briefs) == 0 {
		return "", errors.New("incomplete validated content or unexpected public destination")
	}
	if err := productionTemplate.Execute(&buf, p.WithArchivedBudgetLabels()); err != nil {
		return "", err
	}
	s := buf.String()
	if strings.Contains(s, "{{") || strings.Contains(s, "{%") || strings.Contains(s, "{#") || strings.Contains(s, "ZgotmplZ") || strings.Count(s, "BREVO_UNSUBSCRIBE_URL") != 1 {
		return "", errors.New("unsafe dynamic newsletter content")
	}
	return strings.Replace(s, "BREVO_UNSUBSCRIBE_URL", "{{ unsubscribe }}", 1), nil
}

func (d *notifierDeps) freezeProduction(body map[string]any, p *NewsletterParams) error {
	if d.brevoListID != 2 || p.FactCheckVersion != 2 {
		return nil
	} // legacy drafts and isolated previews are never releasable
	html, err := render(*p)
	if err != nil {
		return err
	}
	delete(body, "templateId")
	delete(body, "params")
	body["htmlContent"] = html
	return nil
}
