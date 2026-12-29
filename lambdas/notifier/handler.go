package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	ddbtypes "github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/watchdog/dispatcher"
	"github.com/watchdog/shared"
)

// errClaimAlreadyHeld signals that another invocation already claimed the
// newsletter send slot (either pending or completed). Callers should treat
// this as a clean no-op, not an error worth retrying.
var errClaimAlreadyHeld = errors.New("newsletter claim already held")

const brevoBaseURL = "https://api.brevo.com/v3"

type NewsletterParams = shared.NewsletterParams

// ── Input event ───────────────────────────────────────────────────────────────

type NotifierEvent struct {
	CouncilID        string                   `json:"council_id"`
	TestListID       *int                     `json:"test_list_id"`
	ReconcileOnly    bool                     `json:"reconcile_only,omitempty"`
	DraftOnly        bool                     `json:"draft_only,omitempty"`
	NewsletterParams *shared.NewsletterParams `json:"newsletter_params,omitempty"`
	ScheduledAt      *string                  `json:"scheduled_at,omitempty"`
}

// ── DynamoDB records (minimal projection) ────────────────────────────────────

type councilRec struct {
	AlertPending     string `dynamodbav:"newsletter_alert_pending"`
	ObservedRevision string `dynamodbav:"newsletter_observed_revision"`

	Created        string `dynamodbav:"created_at"`
	Policy         string `dynamodbav:"newsletter_policy"`
	Session        string `dynamodbav:"newsletter_session"`
	Checks         bool   `dynamodbav:"newsletter_checks_ok"`
	Proof          string `dynamodbav:"newsletter_proof"`
	State          string `dynamodbav:"newsletter_state"`
	Reserved       string `dynamodbav:"newsletter_reserved"`
	Observed       string `dynamodbav:"newsletter_observed"`
	Done           bool   `dynamodbav:"newsletter_done"`
	SitePending    bool   `dynamodbav:"site_publish_pending"`
	PublishPending bool   `dynamodbav:"qc_publish_pending"`
	Unsafe         bool   `dynamodbav:"-"`

	Site                *shared.SiteApproval `dynamodbav:"site_approval"`
	Total               int                  `dynamodbav:"total_pdfs"`
	Processed           int                  `dynamodbav:"processed_pdfs"`
	Manifest            []string             `dynamodbav:"expected_pdf_ids"`
	CompletenessVersion int                  `dynamodbav:"qc_completeness_version"`

	CouncilID              string `dynamodbav:"council_id"`
	Title                  string `dynamodbav:"title"`
	Date                   string `dynamodbav:"date"`
	Category               string `dynamodbav:"category"`
	QCStatus               string `dynamodbav:"qc_status"`
	NewsletterDraftOnly    bool   `dynamodbav:"newsletter_draft_only"`
	NewsletterParamsJSON   string `dynamodbav:"newsletter_params_json"`
	NewsletterSentAt       string `dynamodbav:"newsletter_sent_at,omitempty"`
	NewsletterPendingAt    string `dynamodbav:"newsletter_pending_at,omitempty"`
	NewsletterCampaignID   int    `dynamodbav:"newsletter_campaign_id,omitempty"`
	NewsletterDraftRequest string `dynamodbav:"newsletter_draft_request,omitempty"`
}

// ── Interfaces (for testability) ──────────────────────────────────────────────

type councilStore interface {
	GetItem(ctx context.Context, params *dynamodb.GetItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	UpdateItem(ctx context.Context, params *dynamodb.UpdateItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error)
}

type httpDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// ── Deps ──────────────────────────────────────────────────────────────────────

// pendingClaimTTL bounds how long a pending claim is honored before being
// considered stale and recoverable. Set well above the Lambda timeout (15 min
// max for this function) divided by AWS async retry policy, so a crashing
// Lambda can never park the newsletter forever.
const pendingClaimTTL = 10 * time.Minute

type notifierDeps struct {
	controls           controls
	deliberationsTable string
	autoEnabled        bool

	ddb             councilStore
	httpClient      httpDoer
	brevoKey        string
	brevoTemplateID int
	brevoListID     int
	testEmail       string
	releasesTable   string
	senderEmail     string
	councilsTable   string
	now             func() time.Time // injectable for tests; defaults to time.Now
}

// ── Handler ───────────────────────────────────────────────────────────────────

func HandleRequest(ctx context.Context, event NotifierEvent) error {
	return sharedDeps.handle(ctx, event)
}

func (c *councilRec) ready() bool {
	if c.QCStatus != "APPROVED" {
		return false
	}
	if c.Site != nil || c.CompletenessVersion >= 3 {
		return c.Processed == c.Total && c.Site.Matches(c.Manifest, c.Total) && c.Site.Complete
	}
	return c.Total == c.Processed && (c.Manifest == nil || shared.ValidManifest(c.Manifest, c.Total))
}

func (d *notifierDeps) handle(ctx context.Context, event NotifierEvent) error {
	if strings.HasPrefix(event.CouncilID, "metadata#") {
		log.Printf("notifier skip: council_id represents metadata (%q)", event.CouncilID)
		return nil
	}
	if event.DraftOnly && (event.TestListID != nil || event.ReconcileOnly || event.ScheduledAt != nil) {
		return fmt.Errorf("draft_only cannot be combined with test_list_id, reconcile_only or scheduled_at")
	}
	if event.ReconcileOnly && (event.TestListID != nil || event.NewsletterParams != nil || event.ScheduledAt != nil || event.DraftOnly) {
		return fmt.Errorf("reconcile_only requires only council_id")
	}
	if event.ScheduledAt != nil {
		return fmt.Errorf("production scheduling requires the newsletter administration command")
	}
	if event.ReconcileOnly {
		return d.reconcileCampaign(ctx, event.CouncilID)
	}

	if d.brevoListID != 2 && event.TestListID == nil {
		return errors.New("production requires list 2")
	}
	if d.controls != nil {
		p, e := d.controls.Policy(ctx)
		if e != nil {
			return e
		}
		if p.Mode == dispatcher.Shadow {
			// Simulation never creates, edits or sends a Brevo campaign.
			if event.TestListID != nil {
				return errors.New("test delivery disabled in SHADOW")
			}
			return d.clearShadowDraft(ctx, event.CouncilID)
		}
		if p.Mode != dispatcher.Manual && event.TestListID == nil {
			event.DraftOnly = true
		}
	}
	if event.TestListID != nil {
		return d.handleTest(ctx, event)
	}
	council, err := d.fetchCouncil(ctx, event.CouncilID)
	if err != nil {
		return fmt.Errorf("fetch council %s: %w", event.CouncilID, err)
	}
	if !council.ready() || (council.Category != "" && council.Category != "Conseil municipal") {
		return fmt.Errorf("council %s must be an APPROVED Conseil municipal", event.CouncilID)
	}
	if council.NewsletterSentAt != "" {
		return nil
	}
	if council.NewsletterCampaignID != 0 {
		sent, err := d.syncSentCampaign(ctx, event.CouncilID, council.NewsletterCampaignID)
		if err != nil {
			return err
		}
		if sent {
			return nil
		}
	}

	var params *shared.NewsletterParams
	if strings.TrimSpace(council.NewsletterParamsJSON) != "" {
		var stored shared.NewsletterParams
		if err := json.Unmarshal([]byte(council.NewsletterParamsJSON), &stored); err != nil || strings.TrimSpace(stored.EmailSubject) == "" {
			return fmt.Errorf("council %s has invalid Validator newsletter params", event.CouncilID)
		}
		params = &stored
	} else {
		return fmt.Errorf("council %s has no stored Validator newsletter params", event.CouncilID)
	}
	if params.FactCheckVersion < 1 {
		return fmt.Errorf("council %s newsletter params have not passed the fact check; refresh them with Validator", event.CouncilID)
	}

	if council.Reserved != "" {
		return nil
	}
	if err := d.claimPending(ctx, event.CouncilID); err != nil {
		if errors.Is(err, errClaimAlreadyHeld) {
			log.Printf("newsletter already claimed or in-flight for council %s — skipping", event.CouncilID)
			return nil
		}
		return fmt.Errorf("claim newsletter slot: %w", err)
	}

	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := d.releasePending(cleanup, event.CouncilID); err != nil {
			log.Printf("release newsletter claim: %v", err)
		}
	}()
	latest, err := d.fetchCouncil(ctx, event.CouncilID)
	if err != nil {
		return err
	}
	if latest.NewsletterSentAt != "" {
		return nil
	}
	if !latest.ready() || latest.NewsletterParamsJSON != council.NewsletterParamsJSON {
		return errors.New("approved newsletter changed while preparing draft; retry with current content")
	}
	draftOnly := latest.Policy != "" || event.DraftOnly || council.NewsletterDraftOnly || latest.NewsletterDraftOnly
	campaignID, err := d.prepareDraft(ctx, params, event.CouncilID, latest.Date, latest.NewsletterCampaignID, latest.NewsletterDraftRequest, draftOnly)
	if err != nil {
		return fmt.Errorf("prepare Brevo draft: %w", err)
	}
	if err := d.recordCampaignID(ctx, event.CouncilID, campaignID); err != nil {
		return fmt.Errorf("record production campaign ID: %w", err)
	}
	if draftOnly {
		return nil
	}
	sent, err := d.syncSentCampaign(ctx, event.CouncilID, campaignID)
	if err != nil || sent {
		return err
	}
	return d.sendToTestList(ctx, params, event.CouncilID, latest.Date)
}

// handleTest is intended for a synchronous Lambda console test event. It uses
// only content stored by the Validator and gives every run its own Brevo name.
func (d *notifierDeps) handleTest(ctx context.Context, event NotifierEvent) error {
	if *event.TestListID != 3 {
		return fmt.Errorf("test list ID must be 3")
	}
	if strings.TrimSpace(event.CouncilID) == "" || event.NewsletterParams != nil || event.ScheduledAt != nil {
		return fmt.Errorf("test event requires only council_id and test_list_id=3")
	}
	council, err := d.fetchCouncil(ctx, event.CouncilID)
	if err != nil {
		return fmt.Errorf("fetch test council: %w", err)
	}
	if council.NewsletterDraftOnly {
		return errors.New("this council is restricted to draft_only")
	}
	if !council.ready() || council.Category != "Conseil municipal" {
		return fmt.Errorf("test council must be an APPROVED Conseil municipal")
	}
	var params shared.NewsletterParams
	if err := json.Unmarshal([]byte(council.NewsletterParamsJSON), &params); err != nil || strings.TrimSpace(params.EmailSubject) == "" {
		return fmt.Errorf("test council has no valid stored newsletter_params_json")
	}
	if params.FactCheckVersion < 1 {
		return fmt.Errorf("test council newsletter params have not passed the fact check")
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return fmt.Errorf("generate test campaign ID: %w", err)
	}
	testDeps := *d // never mutate the Lambda's shared production configuration
	testDeps.brevoListID = 3
	testCouncilID := fmt.Sprintf("TEST-list-3-%s", hex.EncodeToString(nonce[:]))
	if err := testDeps.sendToTestList(ctx, &params, testCouncilID, council.Date); err != nil {
		return fmt.Errorf("send test campaign for %s: %w", event.CouncilID, err)
	}
	log.Printf("test newsletter campaign prepared for council %s with Brevo list 3", event.CouncilID)
	return nil
}

// sendToTestList creates a separate campaign with the same validated content
// and template, targeting only the fixed test list. Retries reuse its campaign.
func (d *notifierDeps) sendToTestList(ctx context.Context, params *NewsletterParams, councilID, councilDate string) error {
	testDeps := *d
	testDeps.brevoListID = 3
	name := fmt.Sprintf("Newsletter-TEST-list-3-%s-%s", councilID, councilDate)
	id, status, err := testDeps.lookupCampaign(ctx, name)
	if err != nil {
		return fmt.Errorf("lookup test campaign: %w", err)
	}
	if id != 0 && (status == "sent" || status == "queued" || status == "in_process" || status == "scheduled") {
		log.Printf("Brevo test-list campaign %d already %s", id, status)
		return nil
	}
	if id == 0 {
		id, err = testDeps.createCampaign(ctx, params, name)
		if err != nil {
			return fmt.Errorf("create test-list campaign: %w", err)
		}
	}
	if err := testDeps.sendTestCampaignNow(ctx, id); err != nil {
		return fmt.Errorf("send test-list campaign %d: %w", id, err)
	}
	log.Printf("Brevo test-list campaign %d sent to list 3", id)
	return nil
}

// claimPending atomically claims a send slot. Returns errClaimAlreadyHeld
// when another invocation already holds the slot AND its pending claim has
// not expired (or the newsletter is already sent).
func (d *notifierDeps) claimPending(ctx context.Context, councilID string) error {
	now := d.now().UTC()
	staleThreshold := now.Add(-pendingClaimTTL).Format(time.RFC3339)

	_, err := d.ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(d.councilsTable),
		Key: map[string]types.AttributeValue{
			"council_id": &types.AttributeValueMemberS{Value: councilID},
		},
		UpdateExpression: aws.String("SET newsletter_pending_at = :now"),
		ConditionExpression: aws.String(
			"attribute_not_exists(newsletter_sent_at) AND attribute_not_exists(newsletter_reserved) AND " +
				"(attribute_not_exists(newsletter_pending_at) OR newsletter_pending_at < :stale)",
		),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":now":   &types.AttributeValueMemberS{Value: now.Format(time.RFC3339)},
			":stale": &types.AttributeValueMemberS{Value: staleThreshold},
		},
	})
	if err != nil {
		var ccfe *ddbtypes.ConditionalCheckFailedException
		if errors.As(err, &ccfe) {
			return errClaimAlreadyHeld
		}
		return err
	}
	return nil
}

func (d *notifierDeps) confirmSentAt(ctx context.Context, councilID string, campaignID int, sentAt time.Time) error {
	_, err := d.ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(d.councilsTable),
		Key: map[string]types.AttributeValue{
			"council_id": &types.AttributeValueMemberS{Value: councilID},
		},
		UpdateExpression:    aws.String("SET newsletter_sent_at = :ts"),
		ConditionExpression: aws.String("qc_status = :approved AND newsletter_campaign_id = :id AND attribute_not_exists(newsletter_sent_at)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":ts":       &types.AttributeValueMemberS{Value: sentAt.UTC().Format(time.RFC3339)},
			":id":       &types.AttributeValueMemberN{Value: fmt.Sprint(campaignID)},
			":approved": &types.AttributeValueMemberS{Value: "APPROVED"},
		},
	})
	return err
}

// Record the intent before the POST. A retry may find the campaign by name,
// but cannot issue a second creation if Brevo's first response was lost.
func (d *notifierDeps) recordDraftRequest(ctx context.Context, councilID, name string) error {
	_, err := d.ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:           aws.String(d.councilsTable),
		Key:                 map[string]types.AttributeValue{"council_id": &types.AttributeValueMemberS{Value: councilID}},
		UpdateExpression:    aws.String("SET newsletter_draft_request = :name"),
		ConditionExpression: aws.String("qc_status = :approved AND attribute_not_exists(newsletter_campaign_id) AND attribute_not_exists(newsletter_draft_request)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":name":     &types.AttributeValueMemberS{Value: name},
			":approved": &types.AttributeValueMemberS{Value: "APPROVED"},
		},
	})
	return err
}

func (d *notifierDeps) recordCampaignID(ctx context.Context, councilID string, campaignID int) error {
	if campaignID <= 0 {
		return fmt.Errorf("invalid Brevo campaign ID %d", campaignID)
	}
	_, err := d.ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(d.councilsTable),
		Key: map[string]types.AttributeValue{
			"council_id": &types.AttributeValueMemberS{Value: councilID},
		},
		UpdateExpression:    aws.String("SET newsletter_campaign_id = :id REMOVE newsletter_draft_request, qc_draft_pending"),
		ConditionExpression: aws.String("attribute_not_exists(newsletter_sent_at) AND (attribute_not_exists(newsletter_campaign_id) OR newsletter_campaign_id = :id)"),
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":id": &types.AttributeValueMemberN{Value: fmt.Sprint(campaignID)},
		},
	})
	return err
}

// reconcileCampaign is a read-only Brevo check followed by a DynamoDB update
// only when Brevo reports that the production campaign has actually been sent.
func (d *notifierDeps) reconcileCampaign(ctx context.Context, councilID string) error {
	council, err := d.fetchCouncil(ctx, councilID)
	if err != nil {
		return err
	}
	if !council.ready() || council.NewsletterCampaignID == 0 {
		return fmt.Errorf("council %s has no APPROVED production campaign to reconcile", councilID)
	}
	sent, err := d.syncSentCampaign(ctx, councilID, council.NewsletterCampaignID)
	if err != nil {
		return err
	}
	if !sent {
		return fmt.Errorf("production campaign %d has not been sent in Brevo", council.NewsletterCampaignID)
	}
	return nil
}

func (d *notifierDeps) syncSentCampaign(ctx context.Context, councilID string, campaignID int) (bool, error) {
	info, err := d.getCampaignInfo(ctx, campaignID)
	if err != nil {
		return false, fmt.Errorf("check production campaign %d: %w", campaignID, err)
	}
	if info.Status != "sent" {
		return false, nil
	}
	if info.ID != campaignID || !info.targetsOnly(d.brevoListID) {
		return false, fmt.Errorf("sent campaign %d does not match the production campaign and list", campaignID)
	}
	sentAt, err := time.Parse(time.RFC3339, info.SentDate)
	if err != nil {
		return false, fmt.Errorf("campaign %d is sent but has no valid sentDate: %w", campaignID, err)
	}
	if err := d.confirmSentAt(ctx, councilID, campaignID, sentAt); err != nil {
		var conflict *types.ConditionalCheckFailedException
		if errors.As(err, &conflict) {
			return true, nil
		}
		return false, fmt.Errorf("record manual send for council %s: %w", councilID, err)
	}
	log.Printf("production campaign %d sent at %s; DynamoDB reconciled", campaignID, sentAt.Format(time.RFC3339))
	return true, nil
}

func (d *notifierDeps) releasePending(ctx context.Context, councilID string) error {
	_, err := d.ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName: aws.String(d.councilsTable),
		Key: map[string]types.AttributeValue{
			"council_id": &types.AttributeValueMemberS{Value: councilID},
		},
		UpdateExpression: aws.String("REMOVE newsletter_pending_at"),
	})
	return err
}

// ── DynamoDB helpers ──────────────────────────────────────────────────────────

func (d *notifierDeps) fetchCouncil(ctx context.Context, councilID string) (*councilRec, error) {
	out, err := d.ddb.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(d.councilsTable),
		ConsistentRead: aws.Bool(true),
		Key: map[string]types.AttributeValue{
			"council_id": &types.AttributeValueMemberS{Value: councilID},
		},
	})
	if err != nil {
		return nil, err
	}
	if out.Item == nil {
		return nil, fmt.Errorf("council %s not found", councilID)
	}
	var c councilRec
	if err := attributevalue.UnmarshalMap(out.Item, &c); err != nil {
		return nil, err
	}
	c.Unsafe = out.Item["pdf_review_held"] != nil || out.Item["pdf_reviews_pending"] != nil
	return &c, nil
}

// ── Brevo campaign ────────────────────────────────────────────────────────────

func (d *notifierDeps) prepareDraft(ctx context.Context, params *NewsletterParams, councilID, councilDate string, existingID int, draftRequest string, draftOnly bool) (int, error) {
	testEmail := strings.TrimSpace(d.testEmail)
	if draftOnly {
		testEmail = ""
	}
	if testEmail != "" {
		address, err := mail.ParseAddress(testEmail)
		if err != nil || address.Address != testEmail {
			return 0, fmt.Errorf("BREVO_TEST_EMAIL must contain one valid email address")
		}
	}
	name := fmt.Sprintf("Newsletter-%s-%s", councilID, councilDate)
	if draftRequest != "" {
		name = draftRequest
	}
	var status string
	var err error
	if existingID == 0 {
		existingID, status, err = d.lookupCampaign(ctx, name)
	} else {
		status, err = d.getCampaignStatus(ctx, existingID)
	}
	if err != nil {
		return 0, fmt.Errorf("lookup campaign %q: %w", name, err)
	}
	campaignID := existingID
	switch {
	case existingID != 0 && (status == "sent" || status == "queued" || status == "in_process" || status == "scheduled"):
		return existingID, nil
	case existingID != 0 && status == "draft":
		locked, err := d.releaseRecorded(ctx, existingID)
		if err != nil {
			return 0, err
		}
		if locked {
			return existingID, nil
		}
		if err := d.updateDraftCampaign(ctx, existingID, params); err != nil {
			return 0, fmt.Errorf("refresh Brevo draft %d: %w", existingID, err)
		}
	case existingID != 0:
		return 0, fmt.Errorf("Brevo campaign %d has uneditable status %q", existingID, status)
	default:
		if draftRequest != "" {
			return 0, fmt.Errorf("Brevo draft creation for %q is unresolved; reconcile by name before retrying", name)
		}
		if err := d.recordDraftRequest(ctx, councilID, name); err != nil {
			return 0, err
		}
		campaignID, err = d.createCampaign(ctx, params, name)
		if err != nil {
			return 0, fmt.Errorf("create campaign: %w", err)
		}
	}
	if testEmail != "" {
		if err := d.sendTest(ctx, campaignID, testEmail); err != nil {
			return 0, fmt.Errorf("send test for campaign %d: %w", campaignID, err)
		}
	}
	return campaignID, nil
}

func (d *notifierDeps) updateDraftCampaign(ctx context.Context, campaignID int, params *NewsletterParams) error {
	paramsJSON, err := json.Marshal(params.WithArchivedBudgetLabels())
	if err != nil {
		return fmt.Errorf("marshal newsletter params: %w", err)
	}
	var paramsMap map[string]interface{}
	if err := json.Unmarshal(paramsJSON, &paramsMap); err != nil {
		return fmt.Errorf("convert newsletter params: %w", err)
	}
	update := map[string]interface{}{
		"subject": params.EmailSubject,
		"params":  paramsMap,
		"recipients": map[string]interface{}{
			"listIds": []int{d.brevoListID},
		},
	}
	if err := d.freezeProduction(update, params); err != nil {
		return err
	}
	payload, err := json.Marshal(update)
	if err != nil {
		return err
	}
	url := fmt.Sprintf("%s/emailCampaigns/%d", brevoBaseURL, campaignID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("api-key", d.brevoKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("accept", "application/json")
	resp, err := d.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return fmt.Errorf("Brevo update status %d: %s", resp.StatusCode, body)
	}
	return nil
}

func (d *notifierDeps) sendTest(ctx context.Context, campaignID int, email string) error {
	payload, err := json.Marshal(struct {
		EmailTo []string `json:"emailTo"`
	}{EmailTo: []string{email}})
	if err != nil {
		return err
	}
	url := fmt.Sprintf("%s/emailCampaigns/%d/sendTest", brevoBaseURL, campaignID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("api-key", d.brevoKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("accept", "application/json")
	resp, err := d.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("sendTest request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("brevo sendTest status %d: %s", resp.StatusCode, body)
	}
	log.Printf("Brevo test email sent for campaign %d", campaignID)
	return nil
}

func (d *notifierDeps) lookupCampaign(ctx context.Context, name string) (int, string, error) {
	var id int
	var status string
	for offset := 0; ; offset += 50 {
		campaigns, err := d.campaignPage(ctx, offset)
		if err != nil {
			return 0, "", err
		}
		for _, campaign := range campaigns {
			if campaign.Name == name {
				if id != 0 || campaign.ID <= 0 {
					return 0, "", fmt.Errorf("ambiguous Brevo campaign %q", name)
				}
				id, status = campaign.ID, campaign.Status
			}
		}
		if len(campaigns) < 50 {
			return id, status, nil
		}
	}
}

type brevoCampaignSummary struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

func (d *notifierDeps) campaignPage(ctx context.Context, offset int) ([]brevoCampaignSummary, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/emailCampaigns?limit=50&offset=%d", brevoBaseURL, offset), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("api-key", d.brevoKey)
	req.Header.Set("accept", "application/json")

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("list campaigns request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("brevo list campaigns status %d: %s", resp.StatusCode, body)
	}

	var result struct {
		Campaigns []brevoCampaignSummary `json:"campaigns"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("decode campaign list: %w", err)
	}

	return result.Campaigns, nil
}

func (d *notifierDeps) createCampaign(ctx context.Context, params *NewsletterParams, name string) (int, error) {
	// Convert params struct → map[string]interface{} for the Brevo params field
	paramsJSON, err := json.Marshal(params.WithArchivedBudgetLabels())
	if err != nil {
		return 0, fmt.Errorf("marshal newsletter params: %w", err)
	}
	var paramsMap map[string]interface{}
	if err := json.Unmarshal(paramsJSON, &paramsMap); err != nil {
		return 0, fmt.Errorf("unmarshal newsletter params to map: %w", err)
	}

	campaignData := map[string]interface{}{
		"name":       name,
		"subject":    params.EmailSubject,
		"templateId": d.brevoTemplateID,
		"sender": map[string]string{
			"name":  "L'Observatoire de Bègles",
			"email": d.senderEmail,
		},
		"recipients": map[string]interface{}{
			"listIds": []int{d.brevoListID},
		},
		"params": paramsMap,
	}

	if err := d.freezeProduction(campaignData, params); err != nil {
		return 0, err
	}
	payload, err := json.Marshal(campaignData)
	if err != nil {
		return 0, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, brevoBaseURL+"/emailCampaigns", bytes.NewReader(payload))
	if err != nil {
		return 0, err
	}
	req.Header.Set("api-key", d.brevoKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("accept", "application/json")

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("create campaign request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode >= 300 {
		return 0, fmt.Errorf("brevo create campaign status %d: %s", resp.StatusCode, body)
	}

	var result struct {
		ID int `json:"id"`
	}
	if err := json.Unmarshal(body, &result); err != nil || result.ID == 0 {
		return 0, fmt.Errorf("unexpected brevo response (no campaign id): %s", body)
	}

	log.Printf("Brevo campaign created: id=%d subject=%q", result.ID, params.EmailSubject)
	return result.ID, nil
}

// getCampaignStatus returns the current status of a single campaign.
type brevoCampaignInfo struct {
	Params     map[string]json.RawMessage `json:"params"`
	TemplateID int                        `json:"templateId"`
	Preview    string                     `json:"previewText"`

	council *councilRec

	AB       bool   `json:"abTesting"`
	VariantA string `json:"subjectA"`
	VariantB string `json:"subjectB"`
	Type     string `json:"type"`

	ID             int             `json:"id"`
	Subject        string          `json:"subject"`
	HTML           string          `json:"htmlContent"`
	ModifiedAt     string          `json:"modifiedAt"`
	ScheduledAt    string          `json:"scheduledAt"`
	SendAtBestTime bool            `json:"sendAtBestTime"`
	Sender         json.RawMessage `json:"sender"`
	Recipients     struct {
		Lists          []int `json:"lists"`
		ExclusionLists []int `json:"exclusionLists"`
		Segments       []int `json:"segments"`
		SegmentIDs     []int `json:"segmentIds"`
	} `json:"recipients"`
	Status   string `json:"status"`
	SentDate string `json:"sentDate"`
}

func (c brevoCampaignInfo) targetsOnly(list int) bool {
	return list > 0 && len(c.Recipients.Lists) == 1 && c.Recipients.Lists[0] == list &&
		len(c.Recipients.ExclusionLists) == 0 && len(c.Recipients.Segments) == 0 && len(c.Recipients.SegmentIDs) == 0
}

func (d *notifierDeps) getCampaignStatus(ctx context.Context, campaignID int) (string, error) {
	info, err := d.getCampaignInfo(ctx, campaignID)
	return info.Status, err
}

func (d *notifierDeps) getCampaignInfo(ctx context.Context, campaignID int) (brevoCampaignInfo, error) {
	url := fmt.Sprintf("%s/emailCampaigns/%d", brevoBaseURL, campaignID)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return brevoCampaignInfo{}, err
	}
	req.Header.Set("api-key", d.brevoKey)
	req.Header.Set("accept", "application/json")

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return brevoCampaignInfo{}, fmt.Errorf("get campaign request: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode >= 300 {
		return brevoCampaignInfo{}, fmt.Errorf("brevo get campaign status %d", resp.StatusCode)
	}

	var result brevoCampaignInfo
	if err := json.Unmarshal(body, &result); err != nil {
		return brevoCampaignInfo{}, fmt.Errorf("decode campaign: %w", err)
	}
	return result, nil
}

func (d *notifierDeps) sendTestCampaignNow(ctx context.Context, campaignID int) error {
	info, err := d.getCampaignInfo(ctx, campaignID)
	if err != nil {
		return err
	}
	if info.ID != campaignID || !info.targetsOnly(3) || info.ScheduledAt != "" || info.SendAtBestTime {
		return fmt.Errorf("campaign %d does not exclusively target test list 3", campaignID)
	}
	switch info.Status {
	case "sent", "queued", "in_process", "scheduled":
		return nil
	case "draft":
		return d.mutateDelivery(ctx, campaignID, time.Time{})
	default:
		return fmt.Errorf("unexpected test campaign status %q", info.Status)
	}
}
