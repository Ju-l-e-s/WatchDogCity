// Package dispatcher contains the controls shared by discovery and delivery.
// Configuration lives outside the databases it authorizes.
package dispatcher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/aws-sdk-go-v2/service/sns"
)

const (
	Manual    = "MANUAL"
	Shadow    = "SHADOW"
	Auto      = "AUTO"
	Queue     = "metadata#newsletter-queue"
	ConfigKey = "control/policy.json"
)

var paris, _ = time.LoadLocation("Europe/Paris")

type Policy struct {
	Mode    string    `json:"mode"`
	ID      string    `json:"authorization_id"`
	From    time.Time `json:"valid_from"`
	Until   time.Time `json:"valid_until"`
	List    int       `json:"production_list_id"`
	Tables  [3]string `json:"table_ids"`
	Version string    `json:"-"`
}

func (p Policy) Active(now time.Time) bool {
	return (p.Mode == Auto || p.Mode == Shadow) && p.ID != "" && p.Version != "" && p.List == 2 &&
		!p.From.IsZero() && !now.Before(p.From) && now.Before(p.Until)
}

func (p Policy) Eligible(date string, discovered, now time.Time) bool {
	session, err := time.ParseInLocation(time.DateOnly, date, paris)
	return err == nil && p.Active(now) && !session.Before(p.From) && !discovered.Before(session) &&
		!discovered.After(now) && now.Before(discovered.Add(7*24*time.Hour)) && now.Before(session.AddDate(0, 0, 10))
}

type objects interface {
	GetObject(context.Context, *s3.GetObjectInput, ...func(*s3.Options)) (*s3.GetObjectOutput, error)
	PutObject(context.Context, *s3.PutObjectInput, ...func(*s3.Options)) (*s3.PutObjectOutput, error)
}
type tables interface {
	DescribeTable(context.Context, *dynamodb.DescribeTableInput, ...func(*dynamodb.Options)) (*dynamodb.DescribeTableOutput, error)
}

type Cloud struct {
	S3            objects
	DB            tables
	SNS           *sns.Client
	Topic, Bucket string
	Tables        [3]string
}

func (c Cloud) Policy(ctx context.Context) (Policy, error) {
	// Missing configuration permits ordinary manual preparation only. A
	// production reservation always requires an explicit bound policy.
	fallback := Policy{Mode: Manual}
	if c.Bucket == "" || c.S3 == nil || c.DB == nil {
		return fallback, errors.New("missing private ledger bucket")
	}
	out, err := c.S3.GetObject(ctx, &s3.GetObjectInput{Bucket: &c.Bucket, Key: aws.String(ConfigKey)})
	var missing *s3types.NoSuchKey
	if errors.As(err, &missing) {
		return fallback, nil
	}
	if err != nil {
		return fallback, fmt.Errorf("read delivery policy: %w", err)
	}
	defer out.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(out.Body, 8193))
	if err != nil || len(raw) > 8192 {
		return fallback, errors.New("invalid policy size")
	}
	// encoding/json normally accepts duplicate and case-insensitive keys.
	// No ambiguous policy may grant access to the production list.
	keys := json.NewDecoder(bytes.NewReader(raw))
	if tok, e := keys.Token(); e != nil || tok != json.Delim('{') {
		return fallback, errors.New("expected policy object")
	}
	allowed := map[string]bool{"mode": true, "authorization_id": true, "valid_from": true, "valid_until": true, "production_list_id": true, "table_ids": true}
	for keys.More() {
		key, e := keys.Token()
		name, ok := key.(string)
		if e != nil || !ok || !allowed[name] || keys.Decode(new(json.RawMessage)) != nil {
			return fallback, errors.New("ambiguous policy key")
		}
		delete(allowed, name)
	}
	var p Policy
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF || p.List != 2 || (p.Mode != Manual && p.Mode != Shadow && p.Mode != Auto) ||
		(p.Mode != Manual && (strings.TrimSpace(p.ID) == "" || p.From.IsZero() || !p.From.Before(p.Until))) {
		return fallback, errors.New("invalid delivery policy")
	}
	// A backdated file or a copy of an earlier authorization may never
	// enroll sessions predating the actual activation.
	if p.Mode != Manual {
		if out.LastModified == nil || out.LastModified.IsZero() {
			return fallback, errors.New("missing activation time")
		}
		if out.LastModified.After(p.From) {
			p.From = *out.LastModified
		}
	}
	p.Version = aws.ToString(out.VersionId)
	if p.Version == "" || p.Version == "null" {
		return fallback, errors.New("unversioned policy")
	}
	for i, name := range c.Tables {
		if name == "" || p.Tables[i] == "" {
			return fallback, errors.New("missing physical table identity")
		}
		t, e := c.DB.DescribeTable(ctx, &dynamodb.DescribeTableInput{TableName: &name})
		if e != nil || t.Table == nil || p.Tables[i] != aws.ToString(t.Table.TableId) {
			return fallback, errors.New("table identity unavailable or changed")
		}
	}
	return p, nil
}

// Never retry a write with an uncertain result. Neither an existing marker
// nor a subsequent GET is a capability to send.
func (c Cloud) Mark(ctx context.Context, key string, body []byte) error {
	if c.Bucket == "" || c.S3 == nil || c.DB == nil {
		return errors.New("missing ledger")
	}
	_, err := c.S3.PutObject(ctx, &s3.PutObjectInput{Bucket: &c.Bucket, Key: &key, Body: bytes.NewReader(body), IfNoneMatch: aws.String("*")},
		func(o *s3.Options) { o.Retryer = aws.NopRetryer{} })
	return err
}
func (c Cloud) Alert(ctx context.Context, msg string) error {
	_, err := c.SNS.Publish(ctx, &sns.PublishInput{TopicArn: &c.Topic, Message: &msg})
	return err
}
