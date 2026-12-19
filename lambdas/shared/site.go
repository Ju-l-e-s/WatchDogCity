package shared

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// SiteApproval authorizes only this subset of the municipal manifest. It never
// grants permission to generate or send a newsletter.
type SiteApproval struct {
	Status   string            `dynamodbav:"status"`
	Manifest []string          `dynamodbav:"manifest"`
	Files    map[string]string `dynamodbav:"files"`
	Seen     int               `dynamodbav:"seen"`
	Complete bool              `dynamodbav:"complete"`
}

func ValidManifest(ids []string, total int) bool {
	if total <= 0 || len(ids) != total {
		return false
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if strings.TrimSpace(id) == "" || seen[id] || strings.Contains(id, "/") {
			return false
		}
		seen[id] = true
	}
	return true
}

func (a *SiteApproval) Matches(ids []string, total int) bool {
	if a == nil || a.Status != "APPROVED" || !ValidManifest(ids, total) || !slices.Equal(a.Manifest, ids) || len(a.Files) == 0 || len(a.Files) > a.Seen || a.Seen > total {
		return false
	}
	for id, sum := range a.Files {
		if !slices.Contains(ids, id) || !isSHA256(sum) {
			return false
		}
	}
	return !a.Complete || len(a.Files) == total
}

// Both reads use the full row. JSON sorts map keys, including nested maps.
// Preserve the DynamoDB types (e.g. a string is not a number).
func SiteFingerprint(row map[string]types.AttributeValue) string {
	b, err := json.Marshal(typedRow(row))
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
func typedRow(row map[string]types.AttributeValue) map[string]any {
	m := make(map[string]any, len(row))
	for k, v := range row {
		m[k] = typedValue(v)
	}
	return m
}
func typedValue(v types.AttributeValue) any {
	switch x := v.(type) {
	case *types.AttributeValueMemberM:
		return typedRow(x.Value)
	case *types.AttributeValueMemberL:
		list := make([]any, len(x.Value))
		for i, entry := range x.Value {
			list[i] = typedValue(entry)
		}
		return list
	default:
		return []any{fmt.Sprintf("%T", v), v}
	}
}

// Revision identifies the precise set of approved document fingerprints.
func (a *SiteApproval) Revision() string {
	if a == nil {
		return ""
	}
	b, _ := json.Marshal(a)
	return fmt.Sprintf("%x", sha256.Sum256(b))
}

// NewsletterProof binds the Validator's exact output to a session and a
// document revision, independently of any later draft or template edits.
func NewsletterProof(id, date string, site *SiteApproval, params string) string {
	b, _ := json.Marshal([]string{id, date, site.Revision(), params})
	return fmt.Sprintf("%x", sha256.Sum256(b))
}
