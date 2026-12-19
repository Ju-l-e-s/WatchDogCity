package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/watchdog/dispatcher"
)

var errConsumed = errors.New("reserved attempt requires reconciliation")

const maxConfirmationAge = 15 * time.Minute

type releaseRequest struct {
	AutoVersion string
	CouncilID   string
	CampaignID  int
	Schedule    time.Time
	Expires     time.Time
}

type releaseStore interface {
	TransactWriteItems(context.Context, *dynamodb.TransactWriteItemsInput, ...func(*dynamodb.Options)) (*dynamodb.TransactWriteItemsOutput, error)
}

func releaseKey(id int) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{"campaign_id": &types.AttributeValueMemberN{Value: strconv.Itoa(id)}}
}

func (d *notifierDeps) releaseRecorded(ctx context.Context, campaignID int) (bool, error) {
	out, err := d.ddb.GetItem(ctx, &dynamodb.GetItemInput{
		TableName: aws.String(d.releasesTable), Key: releaseKey(campaignID), ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return false, fmt.Errorf("read campaign release record: %w", err)
	}
	return len(out.Item) > 0, nil
}

func (d *notifierDeps) releaseSnapshot(ctx context.Context, request releaseRequest) (brevoCampaignInfo, string, error) {
	if request.CouncilID == "" || request.CampaignID <= 0 || d.brevoListID != 2 {
		return brevoCampaignInfo{}, "", errors.New("release requires a council, campaign ID and production list #2")
	}
	now := d.now()
	if !request.Expires.After(now) || request.Expires.After(now.Add(maxConfirmationAge)) {
		return brevoCampaignInfo{}, "", errors.New("confirmation must expire within the next 15 minutes")
	}
	if !request.Schedule.IsZero() && (!request.Schedule.After(now) || request.Schedule.Nanosecond() != 0) {
		return brevoCampaignInfo{}, "", errors.New("scheduled release must be in the future with whole-second precision")
	}
	council, err := d.fetchCouncil(ctx, request.CouncilID)
	if err != nil {
		return brevoCampaignInfo{}, "", err
	}
	params, err := council.verified()
	if err != nil || council.CouncilID != request.CouncilID || council.NewsletterCampaignID != request.CampaignID || council.SitePending || council.PublishPending {
		return brevoCampaignInfo{}, "", errMismatch
	}
	if err := d.authorize(ctx, request, council); err != nil {
		return brevoCampaignInfo{}, "", err
	}
	html, err := render(params)
	if err != nil {
		return brevoCampaignInfo{}, "", err
	}
	info, err := d.getCampaignInfo(ctx, request.CampaignID)
	if err != nil {
		return brevoCampaignInfo{}, "", err
	}
	var sender struct{ Name, Email string }
	if d.senderEmail == "" || json.Unmarshal(info.Sender, &sender) != nil || sender.Email != d.senderEmail || sender.Name != senderName ||
		len(info.Params) > 0 || info.TemplateID != 0 || info.Preview != "" || info.AB || info.VariantA != "" || info.VariantB != "" || info.Type != "classic" ||
		info.ID != request.CampaignID || info.Status != "draft" || info.ScheduledAt != "" || info.SendAtBestTime || !info.targetsOnly(2) ||
		info.Subject == "" || info.Subject != params.EmailSubject || info.ModifiedAt == "" ||
		!matchesDraftHTML(info.HTML, html, "Newsletter-"+council.CouncilID+"-"+council.Date, request.CampaignID) {
		return brevoCampaignInfo{}, "", fmt.Errorf("%w: unverified Brevo draft, content or recipients", errMismatch)
	}
	fingerprint, err := json.Marshal(struct {
		Request       releaseRequest
		Draft         brevoCampaignInfo
		CheckedParams string
		Proof         string
	}{request, info, council.NewsletterParamsJSON, council.Proof})
	if err != nil {
		return brevoCampaignInfo{}, "", err
	}
	digest := sha256.Sum256(fingerprint)
	info.council = council
	return info, hex.EncodeToString(digest[:]), nil
}

func (d *notifierDeps) release(ctx context.Context, store releaseStore, request releaseRequest, confirmation string) error {
	if len(confirmation) != sha256.Size*2 {
		return errors.New("explicit campaign confirmation is required")
	}
	info, digest, err := d.releaseSnapshot(ctx, request)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(confirmation), []byte(digest)) != 1 {
		return errors.New("campaign or requested action changed; obtain a new confirmation")
	}
	c := info.council
	if c.Reserved != "" || c.NewsletterPendingAt != "" {
		return errors.New("already reserved or draft busy")
	}
	if err = d.checkSources(ctx, c); err != nil {
		return err
	}
	if err = d.checkSite(ctx, c); err != nil {
		return err
	}
	if err = d.authorize(ctx, request, c); err != nil {
		return err
	}
	if err = d.reserve(ctx, store, c, request, digest); err != nil {
		return fmt.Errorf("reservation unavailable, reconcile only: %w", err)
	}
	// From here on, every interruption consumes the attempt, even before POST.
	if err = d.mark(ctx, c, request, digest); err != nil {
		return fmt.Errorf("%w: %w", errConsumed, err)
	}
	final, latest, err := d.releaseSnapshot(ctx, request)
	if err != nil || latest != digest || final.council.Reserved == "" || final.council.State != "RESERVED" ||
		d.authorize(ctx, request, final.council) != nil || !request.Expires.After(d.now()) {
		return fmt.Errorf("%w: final revalidation failed", errConsumed)
	}
	if err := d.mutateDelivery(ctx, request.CampaignID, request.Schedule); err != nil {
		return fmt.Errorf("%w for campaign %d: %w", errConsumed, request.CampaignID, err)
	}
	if err := d.state(ctx, c, "ACCEPTED", false); err != nil {
		return fmt.Errorf("%w: %w", errConsumed, err)
	}
	return nil
}

func (d *notifierDeps) authorize(ctx context.Context, r releaseRequest, c *councilRec) error {
	if d.controls == nil {
		return errors.New("no ledger configured")
	}
	p, e := d.controls.Policy(ctx)
	if e != nil || p.Version == "" || p.List != 2 {
		return errors.New("missing or invalid release policy")
	}
	if r.AutoVersion == "" {
		if p.Mode != dispatcher.Manual {
			return errors.New("manual release requires MANUAL")
		}
		return nil
	}
	if !d.autoEnabled || !r.Schedule.IsZero() || p.Mode != dispatcher.Auto || r.AutoVersion != p.Version || !eligible(c, p, d.now()) || !stable(c, d.now()) || !c.Checks || c.Done {
		return errors.New("automatic delivery not authorized")
	}
	return nil
}

func (d *notifierDeps) reserve(ctx context.Context, store releaseStore, c *councilRec, r releaseRequest, digest string) error {
	now := d.now().UTC().Format(time.RFC3339)
	data := map[string]any{"campaign_id": r.CampaignID, "council_id": r.CouncilID, "confirmation_sha256": digest, "requested_at": now, "action": "send_now", "session": c.Date, "policy_version": r.AutoVersion}
	if !r.Schedule.IsZero() {
		data["scheduled_at"] = r.Schedule.Format(time.RFC3339)
		data["action"] = "schedule"
	}
	item, err := attributevalue.MarshalMap(data)
	if err != nil {
		return err
	}
	vals, err := attributevalue.MarshalMap(map[string]any{
		":id": r.CampaignID, ":date": c.Date, ":proof": c.Proof, ":params": c.NewsletterParamsJSON,
		":site": c.Site, ":ids": c.Manifest, ":n": c.Total, ":approved": "APPROVED",
		":reserved": "RESERVED", ":now": now, ":false": false, ":yes": true,
		":category": "Conseil municipal", ":version": 3,
	})
	if err != nil {
		return err
	}
	guard := "qc_status = :approved AND #cat = :category AND #dt = :date AND newsletter_session = :date" +
		" AND newsletter_checks_ok = :yes AND qc_completeness_version = :version" +
		" AND site_approval = :site AND expected_pdf_ids = :ids AND total_pdfs = :n AND processed_pdfs = :n" +
		" AND newsletter_params_json = :params AND newsletter_proof = :proof AND newsletter_campaign_id = :id"
	for _, key := range []string{"newsletter_reserved", "newsletter_pending_at", "newsletter_sent_at", "pdf_reviews_pending", "pdf_review_held"} {
		guard += " AND attribute_not_exists(" + key + ")"
	}
	for _, key := range []string{"site_publish_pending", "qc_publish_pending", "newsletter_draft_only"} {
		guard += " AND (attribute_not_exists(" + key + ") OR " + key + " = :false)"
	}
	if r.AutoVersion != "" {
		guard += " AND newsletter_policy = :policy AND newsletter_observed = :observed AND newsletter_observed_revision = :revision AND created_at = :created AND attribute_not_exists(newsletter_done)"
		vals[":policy"] = str(r.AutoVersion)
		vals[":observed"] = str(c.Observed)
		vals[":revision"] = str(c.ObservedRevision)
		vals[":created"] = str(c.Created)
	}
	session := councilKey("metadata#newsletter#begles#" + c.Date)
	session["newsletter_campaign_id_reserved"] = vals[":id"]
	_, err = store.TransactWriteItems(ctx, &dynamodb.TransactWriteItemsInput{TransactItems: []types.TransactWriteItem{
		{Put: &types.Put{TableName: &d.releasesTable, Item: item, ConditionExpression: aws.String("attribute_not_exists(campaign_id)")}},
		{Put: &types.Put{TableName: &d.councilsTable, Item: session, ConditionExpression: aws.String("attribute_not_exists(council_id)")}},
		{Update: &types.Update{
			TableName: &d.councilsTable, Key: councilKey(r.CouncilID), ConditionExpression: &guard,
			ExpressionAttributeNames:  map[string]string{"#dt": "date", "#cat": "category"},
			UpdateExpression:          aws.String("SET newsletter_reserved = :now, newsletter_state = :reserved REMOVE newsletter_done"),
			ExpressionAttributeValues: vals,
		}},
		{Update: &types.Update{
			TableName: &d.councilsTable, Key: councilKey(dispatcher.Queue),
			UpdateExpression: aws.String("ADD pending_ids :id"), ExpressionAttributeValues: idSet(r.CouncilID),
		}},
	}}, func(o *dynamodb.Options) { o.Retryer = aws.NopRetryer{} })
	return err
}

func (d *notifierDeps) mark(ctx context.Context, c *councilRec, r releaseRequest, digest string) error {
	raw, err := json.Marshal(map[string]any{"session": c.Date, "campaign_id": r.CampaignID, "proof": c.Proof, "snapshot": digest, "reserved_at": d.now().UTC()})
	if err != nil {
		return err
	}
	for _, key := range []string{"sessions/begles/" + c.Date + ".json", fmt.Sprintf("campaigns/%d.json", r.CampaignID)} {
		if err := d.controls.Mark(ctx, key, raw); err != nil {
			return err
		}
	}
	return nil
}

// Only after durable reservation or verification of an isolated list #3 campaign.
func (d *notifierDeps) mutateDelivery(ctx context.Context, campaignID int, schedule time.Time) error {
	campaignURL := fmt.Sprintf("%s/emailCampaigns/%d", brevoBaseURL, campaignID)
	method := http.MethodPost
	url := campaignURL + "/sendNow"
	var body io.Reader
	if !schedule.IsZero() {
		method, url = http.MethodPut, campaignURL
		payload, err := json.Marshal(map[string]string{"scheduledAt": schedule.UTC().Format("2006-01-02T15:04:05.000Z")})
		if err != nil {
			return err
		}
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return err
	}
	req.Header.Set("api-key", d.brevoKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := d.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent && (resp.StatusCode != http.StatusOK || d.brevoListID == 2) {
		return fmt.Errorf("Brevo %s delivery returned HTTP %d", method, resp.StatusCode)
	}
	return nil
}

func (d *notifierDeps) runReleaseCommand(args []string) error {
	if os.Getenv("AWS_LAMBDA_RUNTIME_API") != "" {
		return errors.New("release is available only to an authenticated local operator")
	}
	flags := flag.NewFlagSet("release", flag.ContinueOnError)
	council := flags.String("council-id", "", "approved council ID")
	campaign := flags.Int("campaign-id", 0, "saved Brevo campaign ID")
	scheduled := flags.String("scheduled-at", "", "optional RFC3339 schedule")
	expires := flags.String("expires", "", "RFC3339 expiration printed by preview")
	confirm := flags.String("confirm", "", "campaign fingerprint after separate explicit consent")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *council == "" || *campaign <= 0 || (*confirm != "" && *expires == "") {
		return errors.New("release requires --council-id and --campaign-id; --confirm also requires --expires")
	}
	request := releaseRequest{CouncilID: *council, CampaignID: *campaign, Expires: d.now().UTC().Add(10 * time.Minute).Truncate(time.Second)}
	for _, value := range []struct {
		raw    string
		target *time.Time
	}{
		{*scheduled, &request.Schedule}, {*expires, &request.Expires},
	} {
		if value.raw == "" {
			continue
		}
		parsed, err := time.Parse(time.RFC3339, value.raw)
		if err != nil {
			return err
		}
		*value.target = parsed.UTC()
	}
	admin := *d
	admin.brevoKey = strings.TrimSpace(os.Getenv("WATCHDOG_BREVO_ADMIN_API_KEY"))
	if admin.brevoKey == "" {
		return errors.New("WATCHDOG_BREVO_ADMIN_API_KEY is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if *confirm == "" {
		info, digest, err := admin.releaseSnapshot(ctx, request)
		if err != nil {
			return err
		}
		used, err := admin.releaseRecorded(ctx, request.CampaignID)
		if err != nil {
			return err
		}
		if used {
			return errors.New("campaign already has a release record; reconcile its status")
		}
		action := "envoi immédiat"
		if !request.Schedule.IsZero() {
			action = "programmation à " + request.Schedule.Format(time.RFC3339)
		}
		fmt.Printf("Conseil %q — campagne Brevo %d — sujet %q — liste #2 — %s\nVersion du brouillon : %s\nAprès consentement explicite et distinct : --expires %s --confirm %s\n",
			request.CouncilID, request.CampaignID, info.Subject, action, info.ModifiedAt, request.Expires.Format(time.RFC3339), digest)
		return nil
	}
	store, ok := admin.ddb.(releaseStore)
	if !ok {
		return errors.New("release ledger is unavailable")
	}
	if err := admin.release(ctx, store, request, *confirm); err != nil {
		return err
	}
	fmt.Printf("Brevo a accepté la demande pour la campagne %d. L’état d’envoi se vérifie séparément.\n", request.CampaignID)
	return nil
}
