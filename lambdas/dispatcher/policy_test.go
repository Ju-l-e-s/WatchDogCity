package dispatcher

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type cloudStub struct {
	raw      string
	err      error
	restored bool
	puts     int
}

func (s *cloudStub) GetObject(context.Context, *s3.GetObjectInput, ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	when := time.Date(2027, 2, 7, 10, 0, 0, 0, time.UTC)
	return &s3.GetObjectOutput{VersionId: aws.String("epoch"), LastModified: &when, Body: io.NopCloser(strings.NewReader(s.raw))}, s.err
}
func (s *cloudStub) PutObject(_ context.Context, in *s3.PutObjectInput, options ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	o := s3.Options{}
	for _, set := range options {
		set(&o)
	}
	if aws.ToString(in.IfNoneMatch) != "*" || o.Retryer == nil || o.Retryer.MaxAttempts() != 1 {
		return nil, errors.New("unsafe marker")
	}
	s.puts++
	return &s3.PutObjectOutput{}, nil
}
func (s *cloudStub) DescribeTable(_ context.Context, in *dynamodb.DescribeTableInput, _ ...func(*dynamodb.Options)) (*dynamodb.DescribeTableOutput, error) {
	id := *in.TableName
	if s.restored && id == "councils" {
		id = "restored"
	}
	return &dynamodb.DescribeTableOutput{Table: &types.TableDescription{TableId: &id}}, nil
}

func TestAuthorizationAndRestore(t *testing.T) {
	const valid = `{"mode":"AUTO","authorization_id":"a","valid_from":"2027-01-01T00:00:00Z","valid_until":"2027-03-01T00:00:00Z","production_list_id":2,"table_ids":["councils","decisions","releases"]}`
	stub := &cloudStub{raw: valid}
	c := Cloud{Bucket: "ledger", DB: stub, S3: stub, Tables: [3]string{"councils", "decisions", "releases"}}
	p, err := c.Policy(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 2, 10, 16, 0, 0, 0, time.UTC)
	if !p.Eligible("2027-02-08", now, now) || p.Eligible("2027-02-07", now, now) || p.Eligible("2027-02-11", now, now) || p.Eligible("2027-02-08", now, now.Add(7*24*time.Hour)) || p.Active(p.Until) || p.Eligible("2027-02-08", now.Add(120*time.Hour), now.Add(8*24*time.Hour)) {
		t.Fatal("eligibility window")
	}
	if err = c.Mark(t.Context(), "sessions/begles/2027-02-08.json", nil); err != nil || stub.puts != 1 {
		t.Fatal("conditional PUT", err)
	}
	stub.restored = true
	if p, e := c.Policy(t.Context()); e == nil || p.Active(now) {
		t.Fatal("restored table authorized")
	}
	stub.restored = false
	for _, raw := range []string{"", "{}", valid + valid, strings.Replace(valid, "AUTO", "auto", 1), strings.Replace(valid, ":2,", ":3,", 1), strings.Replace(valid, "2027-03", "2026-03", 1), strings.Replace(valid, "{", `{"mode":"MANUAL",`, 1), strings.Replace(valid, "{", `{"unknown":true,`, 1)} {
		stub.raw = raw
		if p, e := c.Policy(t.Context()); e == nil || p.Version != "" || p.Mode != Manual {
			t.Fatal("malformed policy accepted")
		}
	}
	stub.err = &s3types.NoSuchKey{}
	if p, e := c.Policy(t.Context()); e != nil || p.Mode != Manual || p.Version != "" {
		t.Fatal("missing policy must default to manual preparation")
	}
	stub.err = errors.New("access denied")
	if p, e := c.Policy(t.Context()); e == nil || p.Version != "" {
		t.Fatal("access failure granted release")
	}
}
