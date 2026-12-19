package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/watchdog/dispatcher"
)

type controls interface {
	Policy(context.Context) (dispatcher.Policy, error)
	Mark(context.Context, string, []byte) error
	Alert(context.Context, string) error
}

func str(s string) *types.AttributeValueMemberS { return &types.AttributeValueMemberS{Value: s} }
func councilKey(id string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{"council_id": str(id)}
}
func idSet(id string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{":id": &types.AttributeValueMemberSS{Value: []string{id}}}
}

func eligible(c *councilRec, p dispatcher.Policy, now time.Time) bool {
	created, err := time.Parse(time.RFC3339, c.Created)
	return err == nil && c.Policy == p.Version && c.Date == c.Session && p.Eligible(c.Date, created, now)
}
func stable(c *councilRec, now time.Time) bool {
	start, e := time.Parse(time.RFC3339, c.Observed)
	created, err := time.Parse(time.RFC3339, c.Created)
	return c.ObservedRevision != "" && c.ObservedRevision == c.Site.Revision() && e == nil && err == nil && !start.Before(created) && now.Sub(start) >= 24*time.Hour
}

func (d *notifierDeps) clearShadowDraft(ctx context.Context, id string) error {
	_, err := d.ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{TableName: &d.councilsTable, Key: councilKey(id), UpdateExpression: aws.String("REMOVE qc_draft_pending"), ConditionExpression: aws.String("attribute_exists(council_id)")})
	return err
}

// A periodic tick consumes only trusted persisted IDs. No event payload can
// choose the mode, campaign, recipients, or trigger the production path.
func (d *notifierDeps) tick(ctx context.Context) error {
	q, err := d.ddb.GetItem(ctx, &dynamodb.GetItemInput{TableName: &d.councilsTable, Key: councilKey(dispatcher.Queue), ConsistentRead: aws.Bool(true)})
	if err != nil {
		return err
	}
	var problems []error
	if ids, ok := q.Item["pending_ids"].(*types.AttributeValueMemberSS); ok {
		for _, id := range ids.Value {
			child, cancel := context.WithTimeout(ctx, 150*time.Second)
			err = d.process(child, id)
			cancel()
			if err != nil {
				problems = append(problems, err)
			}
		}
	}
	if len(problems) > 0 {
		return errors.Join(problems...)
	}
	now := d.now().Unix()
	last, _ := q.Item["heartbeat_at"].(*types.AttributeValueMemberN)
	if last != nil {
		t, _ := strconv.ParseInt(last.Value, 10, 64)
		if now >= t && now-t < 43200 && q.Item["heartbeat_alert"] == nil {
			return nil
		}
	}
	_, err = d.ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{TableName: &d.councilsTable, Key: councilKey(dispatcher.Queue), UpdateExpression: aws.String("SET heartbeat_at = :now REMOVE heartbeat_alert"), ExpressionAttributeValues: map[string]types.AttributeValue{":now": &types.AttributeValueMemberN{Value: strconv.FormatInt(now, 10)}}})
	return err
}

func (d *notifierDeps) dequeue(ctx context.Context, id string) error {
	_, e := d.ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{TableName: &d.councilsTable, Key: councilKey(dispatcher.Queue), UpdateExpression: aws.String("DELETE pending_ids :id"), ExpressionAttributeValues: idSet(id)})
	return e
}

func (d *notifierDeps) state(ctx context.Context, c *councilRec, state string, done bool) error {
	vars := map[string]types.AttributeValue{":s": str(state)}
	update := "SET newsletter_state = :s"
	guard := "attribute_exists(council_id)"
	if done {
		update += ", newsletter_done = :yes"
		vars[":yes"] = &types.AttributeValueMemberBOOL{Value: true}
	}
	switch state {
	case "SENT":
		guard += " AND attribute_exists(newsletter_sent_at)"
	case "ACCEPTED", "UNCERTAIN":
		guard += " AND attribute_exists(newsletter_reserved) AND attribute_not_exists(newsletter_sent_at) AND newsletter_campaign_id = :campaign"
		vars[":campaign"] = &types.AttributeValueMemberN{Value: strconv.Itoa(c.NewsletterCampaignID)}
	default:
		guard += " AND attribute_not_exists(newsletter_reserved) AND attribute_not_exists(newsletter_sent_at) AND attribute_not_exists(newsletter_done) AND newsletter_policy = :policy"
		vars[":policy"] = str(c.Policy)
	}
	if state == "WAITING" {
		guard += " AND newsletter_proof = :proof AND attribute_not_exists(newsletter_observed)"
		vars[":proof"] = str(c.Proof)
		update += ", newsletter_observed = :time, newsletter_observed_revision = :revision"
		vars[":revision"] = str(c.Site.Revision())
		vars[":time"] = str(d.now().UTC().Format(time.RFC3339))
	}
	notify := state == "UNCERTAIN" || state == "EXPIRED" || state == "BLOCKED"
	if notify {
		update += ", newsletter_alert_pending = :s"
		guard += " AND (attribute_not_exists(newsletter_state) OR newsletter_state <> :s)"
	}
	_, err := d.ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{TableName: &d.councilsTable, Key: councilKey(c.CouncilID), UpdateExpression: &update, ConditionExpression: &guard, ExpressionAttributeValues: vars})
	if err != nil {
		return err
	}
	log.Printf("newsletter session=%s state=%s", c.Date, state)
	if notify {
		if err := d.notify(ctx, c, state); err != nil {
			return err
		}
	}
	if done {
		return d.dequeue(ctx, c.CouncilID)
	}
	return nil
}

// A failed SNS publication remains pending independently of the release.
func (d *notifierDeps) notify(ctx context.Context, c *councilRec, state string) error {
	if err := d.controls.Alert(ctx, fmt.Sprintf("WatchDogCity — séance %s, campagne %d, état %s", c.Date, c.NewsletterCampaignID, state)); err != nil {
		return err
	}
	_, err := d.ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{TableName: &d.councilsTable, Key: councilKey(c.CouncilID), UpdateExpression: aws.String("REMOVE newsletter_alert_pending"), ConditionExpression: aws.String("newsletter_alert_pending = :s"), ExpressionAttributeValues: map[string]types.AttributeValue{":s": str(state)}})
	return err
}

func (d *notifierDeps) follow(ctx context.Context, c *councilRec) error {
	if c.NewsletterCampaignID <= 0 || d.brevoListID != 2 {
		return errors.New("invalid reserved campaign")
	}
	sent, e := d.syncSentCampaign(ctx, c.CouncilID, c.NewsletterCampaignID)
	if sent {
		return d.state(ctx, c, "SENT", true)
	}
	start, parseErr := time.Parse(time.RFC3339, c.Reserved)
	if c.State != "UNCERTAIN" && (e != nil || c.State == "RESERVED" || parseErr != nil || d.now().Sub(start) >= 24*time.Hour) {
		return d.state(ctx, c, "UNCERTAIN", false)
	}
	// Keep polling by ID even after expiration, deactivation or webhook loss.
	return nil
}

func (d *notifierDeps) process(ctx context.Context, id string) error {
	c, e := d.fetchCouncil(ctx, id)
	if e != nil {
		return e
	}
	if c.CouncilID != id || id == "" {
		return errMismatch
	}
	if c.AlertPending != "" {
		if err := d.notify(ctx, c, c.AlertPending); err != nil {
			return err
		}
	}
	if c.NewsletterSentAt != "" {
		return d.state(ctx, c, "SENT", true)
	}
	if c.Reserved != "" {
		// Concurrent ticks must not change RESERVED while its owner is
		// writing the markers and making the final verification.
		if at, err := time.Parse(time.RFC3339, c.Reserved); err == nil && c.State == "RESERVED" && d.now().Sub(at) < 5*time.Minute {
			return nil
		}
		return d.follow(ctx, c)
	}
	if c.Done {
		return d.dequeue(ctx, id)
	}
	p, e := d.controls.Policy(ctx)
	if e != nil {
		return e
	}
	if !eligible(c, p, d.now()) {
		return d.state(ctx, c, "EXPIRED", true)
	}
	if c.QCStatus == "QUARANTINED" || c.Site != nil && c.Site.Status == "STALE" {
		return d.state(ctx, c, "BLOCKED", true)
	}
	if c.QCStatus != "APPROVED" {
		return nil
	}
	if _, e = c.verified(); e != nil {
		return d.state(ctx, c, "BLOCKED", true)
	}
	// Recover a lost webhook or council write before acquiring any right
	// to send. This lookup is read-only at the provider.
	if p.Mode == dispatcher.Auto && c.NewsletterCampaignID > 0 && d.brevoListID == 2 {
		sent, err := d.syncSentCampaign(ctx, id, c.NewsletterCampaignID)
		if err != nil {
			return d.wait(ctx, c, err)
		}
		if sent {
			return d.state(ctx, c, "SENT", true)
		}
	}
	if c.Observed == "" {
		if e = d.checkSources(ctx, c); e != nil {
			return d.sourceFailure(ctx, c, e)
		}
		return d.state(ctx, c, "WAITING", false)
	}
	if c.ObservedRevision != c.Site.Revision() {
		return d.state(ctx, c, "BLOCKED", true)
	}
	if !stable(c, d.now()) {
		return nil
	}
	if p.Mode == dispatcher.Shadow {
		if e = d.checkSources(ctx, c); e != nil {
			return d.sourceFailure(ctx, c, e)
		}
		if e = d.checkSite(ctx, c); e != nil {
			return d.wait(ctx, c, e)
		}
		log.Printf("SHADOW session=%s locally eligible, no Brevo mutation", c.Date)
		return d.state(ctx, c, "SHADOW_READY", true)
	}
	if c.NewsletterPendingAt != "" && c.NewsletterCampaignID > 0 {
		at, err := time.Parse(time.RFC3339, c.NewsletterPendingAt)
		if err != nil || d.now().Sub(at) <= pendingClaimTTL {
			return nil
		}
		// A killed Notifier may have saved the draft but not released its lease.
		// Do not remove any subsequent lease or a permanent reservation.
		_, err = d.ddb.UpdateItem(ctx, &dynamodb.UpdateItemInput{TableName: &d.councilsTable, Key: councilKey(id), UpdateExpression: aws.String("REMOVE newsletter_pending_at"), ConditionExpression: aws.String("newsletter_pending_at = :old AND attribute_not_exists(newsletter_reserved)"), ExpressionAttributeValues: map[string]types.AttributeValue{":old": str(c.NewsletterPendingAt)}})
		return err
	}
	if !d.autoEnabled || c.NewsletterCampaignID == 0 || c.SitePending || c.PublishPending {
		return nil
	}
	store, ok := d.ddb.(releaseStore)
	if !ok {
		return errors.New("missing transactional store")
	}
	r := releaseRequest{CouncilID: id, CampaignID: c.NewsletterCampaignID, AutoVersion: p.Version, Expires: d.now().Add(5 * time.Minute)}
	_, digest, e := d.releaseSnapshot(ctx, r)
	if e != nil {
		return d.sourceFailure(ctx, c, e)
	}
	if c.State != "READY" {
		if e = d.state(ctx, c, "READY", false); e != nil {
			return e
		}
	}
	if e = d.release(ctx, store, r, digest); e != nil {
		// A transaction timeout can hide a committed reservation.
		latest, readErr := d.fetchCouncil(ctx, id)
		if readErr != nil {
			return readErr
		}
		if latest.Reserved != "" {
			if !errors.Is(e, errConsumed) {
				return nil
			}
			return d.follow(ctx, latest)
		}
		return d.sourceFailure(ctx, c, e)
	}
	return nil
}

func (d *notifierDeps) sourceFailure(ctx context.Context, c *councilRec, e error) error {
	if errors.Is(e, errMismatch) {
		return d.state(ctx, c, "BLOCKED", true)
	}
	return d.wait(ctx, c, e)
}
func (d *notifierDeps) wait(_ context.Context, c *councilRec, e error) error {
	log.Printf("newsletter session=%s waiting: %v", c.Date, e)
	return nil
}
