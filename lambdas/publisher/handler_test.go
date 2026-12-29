package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
)

func intPtr(i int) *int       { return &i }
func strPtr(s string) *string { return &s }

// --- JSON schema contract ---
// Verifies that the field names in the JSON output match what the frontend expects.
// A struct tag rename would silently break the frontend — this test catches it.
func TestDataJSONFieldNames(t *testing.T) {
	councils := []CouncilRecord{{
		QCStatus: "APPROVED", CouncilID: "conseil_municipal#2026-03-28",
		Category: "conseil_municipal",
		Date:     "2026-03-28",
		Title:    "Test",
	}}
	pour, contre, abs := 32, 5, 2
	delibs := map[string][]DeliberationRecord{
		"conseil_municipal#2026-03-28": {{
			ID:             "D01.pdf",
			CouncilID:      "conseil_municipal#2026-03-28",
			Title:          "Titre",
			TopicTag:       "Budget",
			BudgetImpact:   100000,
			VotePour:       &pour,
			VoteContre:     &contre,
			VoteAbstention: &abs,
			BudgetBreakdown: []BudgetBreakdownItem{
				{TopicTag: "Sport", Label: "Subventions Sport", Amount: 50000},
			},
		}},
	}

	data, err := buildDataJSON(context.Background(), nil, councils, delibs)
	require.NoError(t, err)

	b, err := json.Marshal(data)
	require.NoError(t, err)

	var raw map[string]interface{}
	require.NoError(t, json.Unmarshal(b, &raw))

	// Top-level fields
	assert.Contains(t, raw, "generated_at")
	assert.Contains(t, raw, "councils")

	councilsArr := raw["councils"].([]interface{})
	require.Len(t, councilsArr, 1)
	c := councilsArr[0].(map[string]interface{})
	assert.Contains(t, c, "id")
	assert.Contains(t, c, "category")
	assert.Contains(t, c, "date")
	assert.Contains(t, c, "deliberations")
	assert.Contains(t, c, "analysis")

	delib := c["deliberations"].([]interface{})[0].(map[string]interface{})
	assert.Contains(t, delib, "id")
	assert.Contains(t, delib, "title")
	assert.Contains(t, delib, "topic_tag")
	assert.Contains(t, delib, "budget_impact")
	assert.Contains(t, delib, "budget_breakdown")
	assert.Contains(t, delib, "vote")

	vote := delib["vote"].(map[string]interface{})
	assert.Contains(t, vote, "has_vote")
	assert.Contains(t, vote, "pour")
	assert.Contains(t, vote, "contre")
	assert.Contains(t, vote, "abstention")

	breakdown := delib["budget_breakdown"].([]interface{})
	require.Len(t, breakdown, 1)
	item := breakdown[0].(map[string]interface{})
	assert.Contains(t, item, "topic_tag")
	assert.Contains(t, item, "label")
	assert.Contains(t, item, "amount")
}

func TestBuildDataJSON(t *testing.T) {
	ctx := context.Background()

	councils := []CouncilRecord{
		{
			QCStatus: "APPROVED", CouncilID: "conseil_municipal#2026-03-28",
			Category:  "conseil_municipal",
			Date:      "2026-03-28",
			Title:     "Délibérations du 28 mars",
			SourceURL: "https://example.com",
			TotalPDFs: 2,
			Processed: 2,
		},
	}
	delibs := map[string][]DeliberationRecord{
		"conseil_municipal#2026-03-28": {
			{
				ID:             "abc",
				CouncilID:      "conseil_municipal#2026-03-28",
				Title:          "Élection du Maire",
				TopicTag:       "politique",
				PDFURL:         "https://example.com/D01.pdf",
				Summary:        "Résumé.",
				AnalysisData:   AnalysisData{Contexte: strPtr("Analyse détaillée.")},
				VotePour:       intPtr(32),
				VoteContre:     intPtr(5),
				VoteAbstention: intPtr(2),
				Disagreements:  strPtr(""),
			},
		},
	}

	data, err := buildDataJSON(ctx, nil, councils, delibs)
	require.NoError(t, err)

	require.Len(t, data.Councils, 1)
	assert.Equal(t, "2026-03-28", data.Councils[0].Date)
	require.Len(t, data.Councils[0].Deliberations, 1)
	assert.Equal(t, "Élection du Maire", data.Councils[0].Deliberations[0].Title)
	assert.Equal(t, "politique", data.Councils[0].Deliberations[0].TopicTag)
	assert.Equal(t, "Analyse détaillée.", *data.Councils[0].Deliberations[0].AnalysisData.Contexte)
	assert.Equal(t, 32, *data.Councils[0].Deliberations[0].Vote.Pour)
}

// Council-level aggregates can mix receipts, expenses and repeated operations.
// The publisher must expose only the classified deliberation-level amounts.
func TestBuildDataJSON_OmitsMisleadingCouncilAggregates(t *testing.T) {
	councils := []CouncilRecord{{
		QCStatus: "APPROVED", CouncilID: "c1",
		Analysis: CouncilAnalysis{
			BudgetImpact: 9_999_999,
			VoteClimat:   "consensus",
			VoteSummary:  "Le budget est concentré sur l'urbanisme.",
		},
	}}
	delibs := map[string][]DeliberationRecord{
		"c1": {
			{ID: "d1", CouncilID: "c1", BudgetImpact: 100_000, BudgetType: "RECETTE"},
			{ID: "d2", CouncilID: "c1", BudgetImpact: 50_000, BudgetType: "DÉPENSE"},
		},
	}
	data, err := buildDataJSON(context.Background(), nil, councils, delibs)
	require.NoError(t, err)
	assert.Equal(t, CouncilAnalysis{}, data.Councils[0].Analysis)
	assert.Equal(t, int64(100_000), data.Councils[0].Deliberations[0].BudgetImpact)
	assert.Equal(t, "RECETTE", data.Councils[0].Deliberations[0].BudgetType)
	raw, err := json.Marshal(data.Councils[0].Analysis)
	require.NoError(t, err)
	assert.JSONEq(t, `{}`, string(raw))
}

func TestBuildDataJSON_SkipsEmptyApprovedCouncil(t *testing.T) {
	councils := []CouncilRecord{{
		QCStatus: "APPROVED", CouncilID: "c1",
		Analysis: CouncilAnalysis{BudgetImpact: 500_000},
	}}
	data, err := buildDataJSON(context.Background(), nil, councils, map[string][]DeliberationRecord{})
	require.NoError(t, err)
	assert.Empty(t, data.Councils)
}

func TestBuildDataJSON_CompletenessGatePreservesLegacy(t *testing.T) {
	councils := []CouncilRecord{
		{QCStatus: "APPROVED", CouncilID: "new-complete", TotalPDFs: 2, Processed: 2, CompletenessVersion: 1},
		{QCStatus: "APPROVED", CouncilID: "new-missing", TotalPDFs: 2, Processed: 2, CompletenessVersion: 1},
		{QCStatus: "APPROVED", CouncilID: "new-overcounted", TotalPDFs: 1, Processed: 3, CompletenessVersion: 1},
		{QCStatus: "APPROVED", CouncilID: "legacy-incomplete", TotalPDFs: 3, Processed: 3},
	}
	delibs := map[string][]DeliberationRecord{
		"new-complete":      {{ID: "a", FactCheckModel: "gemini-2.5-pro", FactCheckedAt: "2026-10-03T10:00:00Z"}, {ID: "b", FactCheckModel: "gemini-2.5-pro", FactCheckedAt: "2026-10-03T10:00:00Z"}},
		"new-missing":       {{ID: "c"}},
		"new-overcounted":   {{ID: "d"}},
		"legacy-incomplete": {{ID: "e"}},
	}
	data, err := buildDataJSON(context.Background(), nil, councils, delibs)
	require.NoError(t, err)
	require.Len(t, data.Councils, 2)
	assert.Equal(t, "new-complete", data.Councils[0].CouncilID)
	assert.Equal(t, "legacy-incomplete", data.Councils[1].CouncilID)
	require.True(t, data.Councils[1].Partial)
	require.Equal(t, 3, data.Councils[1].Expected)
}

func TestBuildDataJSON_ManifestRejectsAnnexAndUncountedPDF(t *testing.T) {
	councils := []CouncilRecord{
		{QCStatus: "APPROVED", CouncilID: "complete", TotalPDFs: 2, Processed: 2, CompletenessVersion: 2, ExpectedPDFIDs: []string{"D01.pdf", "D02.pdf"}},
		{QCStatus: "APPROVED", CouncilID: "annex", TotalPDFs: 2, Processed: 2, CompletenessVersion: 2, ExpectedPDFIDs: []string{"D01.pdf", "D02.pdf"}},
		{QCStatus: "APPROVED", CouncilID: "uncounted", TotalPDFs: 2, Processed: 2, CompletenessVersion: 2, ExpectedPDFIDs: []string{"D01.pdf", "D02.pdf"}},
	}
	verified := func(id string) DeliberationRecord {
		return DeliberationRecord{ID: id, PDFURL: "https://example.test/" + id, Counted: true, FactCheckModel: "gemini-2.5-pro", FactCheckedAt: "2026-10-03T10:00:00Z"}
	}
	annex := verified("Maquette.pdf")
	uncounted := verified("D02.pdf")
	uncounted.Counted = false
	delibs := map[string][]DeliberationRecord{
		"complete":  {verified("D01.pdf"), verified("D02.pdf")},
		"annex":     {verified("D01.pdf"), annex},
		"uncounted": {verified("D01.pdf"), uncounted},
	}
	data, err := buildDataJSON(context.Background(), nil, councils, delibs)
	require.NoError(t, err)
	require.Len(t, data.Councils, 1)
	assert.Equal(t, "complete", data.Councils[0].CouncilID)
}

func TestBuildDataJSON_PublishesOptionalBudgetNote(t *testing.T) {
	data, err := buildDataJSON(context.Background(), nil, []CouncilRecord{{QCStatus: "APPROVED", CouncilID: "legacy"}}, map[string][]DeliberationRecord{
		"legacy": {{ID: "D01.pdf", BudgetNote: "Redevance annuelle, montant minimum."}},
	})
	require.NoError(t, err)
	require.Len(t, data.Councils, 1)
	assert.Equal(t, "Redevance annuelle, montant minimum.", data.Councils[0].Deliberations[0].BudgetNote)
}

func TestBuildDataJSONPublishesStructuredBudgetChanges(t *testing.T) {
	data, err := buildDataJSON(context.Background(), nil, []CouncilRecord{{QCStatus: "APPROVED", CouncilID: "legacy"}}, map[string][]DeliberationRecord{
		"legacy": {{ID: "D10-2026_128.pdf", BudgetChanges: []BudgetChangeItem{{Scope: "CP", Direction: "BAISSE", Label: "Prévert", Amount: 200_000}}}},
	})
	require.NoError(t, err)
	require.Len(t, data.Councils, 1)
	require.Len(t, data.Councils[0].Deliberations[0].BudgetChanges, 1)
	assert.Equal(t, "CP", data.Councils[0].Deliberations[0].BudgetChanges[0].Scope)
}

// --- HasVote detection ---
// HasVote in the output must be true whenever vote counts are present,
// even if the source record has HasVote=false (e.g. reprocessed without the flag).
func TestBuildDataJSON_HasVoteFromVoteCounts(t *testing.T) {
	pour := 32
	councils := []CouncilRecord{{QCStatus: "APPROVED", CouncilID: "c1"}}
	delibs := map[string][]DeliberationRecord{
		"c1": {{
			ID: "d1", CouncilID: "c1",
			HasVote:  false, // explicitly false — but vote counts are present
			VotePour: &pour,
		}},
	}
	data, err := buildDataJSON(context.Background(), nil, councils, delibs)
	require.NoError(t, err)
	assert.True(t, data.Councils[0].Deliberations[0].Vote.HasVote,
		"HasVote must be true when VotePour is present, regardless of the HasVote flag")
}

func TestBuildDataJSON_HasVoteFalseWhenNoCounts(t *testing.T) {
	councils := []CouncilRecord{{QCStatus: "APPROVED", CouncilID: "c1"}}
	delibs := map[string][]DeliberationRecord{
		"c1": {{ID: "d1", CouncilID: "c1", HasVote: false}},
	}
	data, err := buildDataJSON(context.Background(), nil, councils, delibs)
	require.NoError(t, err)
	assert.False(t, data.Councils[0].Deliberations[0].Vote.HasVote)
}

func TestPublicEssentialFactsAreAdditive(t *testing.T) {
	source := &shared.SourceFacts{Version: shared.SourceFactsVersion, ProofStatus: shared.ProofStructural,
		PDFSHA256: strings.Repeat("1", 64), ReviewedPayloadSHA256: strings.Repeat("2", 64),
		Facts: []shared.SourceFact{
			{ID: "grant", Kind: "FINANCE", Audience: "SITE", Label: "Aide plafonnée", Evidence: shared.PDFPassage{Page: 5, Excerpt: "au maximum"}},
			{Kind: "CONDITION", FinancialFactID: "grant", Audience: "SITE", Label: "Versement sur justificatifs", Evidence: shared.PDFPassage{Page: 6, Excerpt: "après obtention des justificatifs"}},
			{Audience: "EXTRACTION", Label: "Repère de tableau", Evidence: shared.PDFPassage{Page: 7, Excerpt: "code"}},
		},
	}
	require.Empty(t, publicSourceFacts(nil))
	require.Empty(t, publicSourceFacts(source))
	source.ProofStatus = shared.ProofModelReviewed
	councils := []CouncilRecord{{QCStatus: "APPROVED", CouncilID: "council", Date: "2026-11-16", Category: "Conseil municipal"}}
	output, err := buildDataJSON(context.Background(), nil, councils, map[string][]DeliberationRecord{
		"council": {{ID: "new", SourceFacts: source}},
	})
	require.NoError(t, err)
	require.Len(t, output.Councils, 1)
	got := output.Councils[0].Deliberations[0]
	require.Equal(t, []PublicSourceFact{
		{Text: "Aide plafonnée", Page: 5, Passage: "au maximum"},
		{Text: "Versement sur justificatifs", Page: 6, Passage: "après obtention des justificatifs"},
	}, got.EssentialFacts)
	require.Equal(t, source.PDFSHA256, got.SourcePDFSHA256)
	legacy, err := json.Marshal(DeliberationOutput{ID: "legacy"})
	require.NoError(t, err)
	require.NotContains(t, string(legacy), "essential_facts")
	require.Contains(t, string(legacy), "budget_impact")
}

func TestPublicationAckRequiresUploadedCouncil(t *testing.T) {
	data := &DataJSON{Councils: []CouncilOutput{{CouncilID: "A"}}}
	ack, err := publicationAck("metadata#next_council", data)
	require.NoError(t, err)
	require.Nil(t, ack)
	ack, err = publicationAck("B", data)
	require.Error(t, err)
	require.Nil(t, ack)
	ack, err = publicationAck("A", data)
	require.NoError(t, err)
	require.Equal(t, "REMOVE qc_publish_pending", *ack.UpdateExpression)
	require.Equal(t, "qc_status = :approved AND attribute_not_exists(site_approval)", *ack.ConditionExpression)
}

func TestPublishSeparateAmountsOnlyAfterReview(t *testing.T) {
	source := &shared.SourceFacts{Version: shared.SourceFactsVersion, ProofStatus: shared.ProofStructural,
		PDFSHA256: strings.Repeat("a", 64), ReviewedPayloadSHA256: strings.Repeat("b", 64)}
	for i, label := range []string{"Investissement", "Fonctionnement", "Hausse en investissement", "Hausse en fonctionnement"} {
		source.Facts = append(source.Facts, shared.SourceFact{Kind: "FINANCE", Audience: "SITE", Label: label,
			Evidence: shared.PDFPassage{Page: i + 1, Excerpt: label}, Money: &shared.SourceMoney{Role: "MONTANT", Cents: new(int64(i+1) * 101)}})
	}
	require.False(t, source.MultipleAmounts())
	source.ProofStatus = shared.ProofModelReviewed
	output, err := buildDataJSON(context.Background(), nil, []CouncilRecord{{QCStatus: "APPROVED", CouncilID: "C", Date: "2026-01-01", Category: "Conseil municipal"}}, map[string][]DeliberationRecord{"C": {{ID: "test.pdf", BudgetType: "AUCUN", SourceFacts: source}}})
	require.NoError(t, err)
	got := output.Councils[0].Deliberations[0]
	require.True(t, got.MultipleAmounts)
	require.Zero(t, got.BudgetImpact)
	require.Len(t, got.EssentialFacts, 4)
	for i, f := range source.Facts {
		require.Equal(t, f.Text(), got.EssentialFacts[i].Text)
		require.Equal(t, i+1, got.EssentialFacts[i].Page)
	}
}

func TestSitePublicationIsBoundToApprovedRows(t *testing.T) {
	ids := []string{"a.pdf", "b.pdf"}
	hash := strings.Repeat("b", 64)
	site := &shared.SiteApproval{Status: "APPROVED", Manifest: ids, Files: map[string]string{"a.pdf": hash}, Seen: 1}
	c := CouncilRecord{CouncilID: "C", Site: site, TotalPDFs: 2, Processed: 1, ExpectedPDFIDs: ids, Summary: "private summary", QCStatus: "QUARANTINED"}
	d := DeliberationRecord{CouncilID: "C", ID: "a.pdf", PDFURL: "https://example.com/a.pdf", Counted: true, FactCheckModel: "verified", FactCheckedAt: "2026", fingerprint: hash,
		SourceFacts: &shared.SourceFacts{Version: shared.SourceFactsVersion, ProofStatus: shared.ProofModelReviewed, PDFSHA256: hash, ReviewedPayloadSHA256: hash, Facts: []shared.SourceFact{{ID: "1"}}}}
	other := d
	other.ID = "b.pdf"
	other.Title = "private candidate"
	other.PDFURL = "https://example.com/b.pdf"
	build := func() *DataJSON {
		data, err := buildDataJSON(t.Context(), nil, []CouncilRecord{c, {CouncilID: "metadata#pdf#private"}}, map[string][]DeliberationRecord{"C": {d, other}, "metadata#pdf#private": {other}})
		require.NoError(t, err)
		return data
	}
	data := build()
	require.Len(t, data.Councils, 1)
	out := data.Councils[0]
	require.Equal(t, site.Revision(), out.Revision)
	require.True(t, out.Partial)
	require.Equal(t, 1, out.Available)
	require.Equal(t, 2, out.Expected)
	body, err := json.Marshal(data)
	require.NoError(t, err)
	for _, value := range []string{"private", "site_approval", "b.pdf", "metadata#"} {
		require.NotContains(t, string(body), value)
	}
	ack, err := publicationAck("C", data)
	require.NoError(t, err)
	require.Equal(t, "REMOVE site_publish_pending", *ack.UpdateExpression)
	require.Contains(t, *ack.ConditionExpression, "site_approval = :site")
	require.Contains(t, *ack.ConditionExpression, "expected_pdf_ids = :ids")
	c.Site = nil
	c.QCStatus = ""
	require.Empty(t, build().Councils)
	c.QCStatus = "APPROVED"
	c.CompletenessVersion = 3
	require.Empty(t, build().Councils)
	c.Site = site
	d.fingerprint = strings.Repeat("c", 64)
	require.Empty(t, build().Councils)
	d.fingerprint = hash
	c.ExpectedPDFIDs = []string{"a.pdf", "new.pdf"}
	require.Empty(t, build().Councils)
	c.ExpectedPDFIDs = ids
	site.Status = "STALE"
	removed := build()
	require.Empty(t, removed.Councils)
	ack, err = publicationAck("C", removed)
	require.NoError(t, err)
	require.Equal(t, "site_approval = :site", *ack.ConditionExpression)
	_, err = publicationAck("absent", removed)
	require.Error(t, err)
	site.Status = "PENDING"
	require.Empty(t, build().Councils)
	site.Status = "APPROVED"
	site.Files["b.pdf"] = hash
	site.Seen = 2
	site.Complete = true
	c.Processed = 2
	require.False(t, build().Councils[0].Partial)
	other.fingerprint = ""
	stale := build()
	require.True(t, stale.Councils[0].Partial)
	_, err = publicationAck("C", stale)
	require.Error(t, err)
}

func TestActCoverageUsesOnlyIdentifiedDocuments(t *testing.T) {
	ids := []string{"D01-2026_001.pdf", "D02-2026_002.pdf", "MOTION-2026_003.pdf", "D04-2026_004-MOTION.pdf"}
	rows := []DeliberationRecord{{ID: ids[1]}, {ID: ids[2]}, {ID: ids[3]}}
	require.Equal(t, &ActCoverage{Deliberations: 1, ExpectedDeliberations: 2, Motions: 2, ExpectedMotions: 2}, actCoverage(ids, rows))
	require.Nil(t, actCoverage(append(ids, "annexe.pdf"), rows))
	require.Nil(t, actCoverage(ids, append(rows, rows[0])))
}

func TestOfflineCanonicalPipeline(t *testing.T) {
	dir := os.Getenv("WDC_SIMULATION_DIR")
	if dir == "" {
		t.Skip("started by Worker simulation")
	}
	var c CouncilRecord
	paths, _ := filepath.Glob(filepath.Join(dir, "*.sim"))
	single := len(paths) == 0
	if single {
		paths = []string{filepath.Join(dir, "row")}
	}
	var rows []DeliberationRecord
	for _, file := range append(paths, filepath.Join(dir, "council")) {
		b, e := os.ReadFile(file)
		require.NoError(t, e)
		item, e := attributevalue.UnmarshalMapJSON(b)
		require.NoError(t, e)
		if filepath.Base(file) == "council" {
			require.NoError(t, attributevalue.UnmarshalMap(item, &c))
			continue
		}
		var d DeliberationRecord
		require.NoError(t, attributevalue.UnmarshalMap(item, &d))
		d.fingerprint = shared.SiteFingerprint(item)
		rows = append(rows, d)
	}
	build := func() *DataJSON {
		out, e := buildDataJSON(t.Context(), nil, []CouncilRecord{c}, map[string][]DeliberationRecord{c.CouncilID: rows})
		require.NoError(t, e)
		return out
	}
	out := build()
	require.Len(t, out.Councils, 1)
	require.False(t, out.Councils[0].Partial)
	b, e := json.Marshal(out)
	require.NoError(t, e)
	if single {
		require.Contains(t, string(b), "Approbation du projet")
		require.NotContains(t, string(b), "Abandon du projet")
		require.Contains(t, string(b), "accès gratuit pour les habitants")
	} else {
		require.NoError(t, os.WriteFile(filepath.Join(dir, "site.sim.json"), b, 0600))
		require.Len(t, out.Councils[0].Deliberations, 12)
		require.Equal(t, &ActCoverage{11, 11, 1, 1}, out.Councils[0].Coverage)
		for _, d := range out.Councils[0].Deliberations {
			require.NotEmpty(t, d.EssentialFacts)
		}
		require.Contains(t, string(b), "Proposition rejetée")
	}
	rows[0].fingerprint = "changed"
	if single {
		require.Empty(t, build().Councils)
		return
	}
	partial := build().Councils[0]
	require.True(t, partial.Partial)
	require.Len(t, partial.Deliberations, 11)
	for _, d := range partial.Deliberations {
		require.NotEqual(t, rows[0].ID, d.ID)
	}
}
