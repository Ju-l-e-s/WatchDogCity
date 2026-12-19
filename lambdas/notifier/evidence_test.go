package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
	"github.com/watchdog/shared"
)

// Only the IDs come from the archives. The page, PDFs and proofs are synthetic.
func TestMunicipalManifest(t *testing.T) {
	var ids []string
	for _, file := range []string{"validator_archive_v1", "brevo46_manuel"} {
		raw, err := os.ReadFile("../../docs/archive/newsletter_2026-11-16_" + file + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var p NewsletterParams
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		var current []string
		for _, a := range p.Adopted {
			current = append(current, a.SourceID)
		}
		for _, b := range p.Briefs {
			current = append(current, b.SourceID)
		}
		for _, s := range p.Tensions {
			current = append(current, s.SourceID)
		}
		slices.Sort(current)
		if len(current) != 12 || current[11] != "MOTION-2026_130.pdf" || (ids != nil && !slices.Equal(ids, current)) {
			t.Fatal("unexpected November IDs")
		}
		ids = current
	}
	for _, tc := range []struct {
		name, last string
		valid      bool
	}{
		{"November", ids[11], true}, {"atypical", "Vote-exceptionnel.PDF", true},
		{"non PDF link", "Vote.html", false},
		{"duplicate number", "D11-other.pdf", false}, {"out of range", "D13-other.pdf", false},
		{"missing motion", ids[11], false}, {"duplicate link", ids[11], false}, {"changed motion", ids[11], false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := scenario(t)
			w.c.Manifest = slices.Clone(ids)
			w.c.Manifest[11] = tc.last
			w.c.Processed, w.c.Total = 12, 12
			w.c.Site.Manifest, w.c.Site.Seen, w.c.Site.Files = w.c.Manifest, 12, map[string]string{}
			rows := map[string]map[string]types.AttributeValue{}
			w.manifest = ""
			for _, id := range w.c.Manifest {
				url := "https://www.mairie-begles.fr/" + id
				row := maps.Clone(w.row)
				row["id"], row["pdf_url"] = str(id), str(url)
				rows[id] = row
				w.c.Site.Files[id] = shared.SiteFingerprint(row)
				if id == tc.last {
					if tc.name == "missing motion" {
						continue
					}
					if tc.name == "duplicate link" {
						url = "https://www.mairie-begles.fr/" + ids[0]
					}
				}
				w.manifest += fmt.Sprintf(`<div class="telecharger-item"><span class="telecharger-item__title">%s</span><a class="telecharger-item__link" href="%s"></a></div>`, id, url)
			}
			if !w.c.ready() {
				t.Fatal("invalid fixture")
			}
			w.d.ddb = &fakeDDB{getResponse: func(in *dynamodb.GetItemInput) (*dynamodb.GetItemOutput, error) {
				return &dynamodb.GetItemOutput{Item: rows[in.Key["id"].(*types.AttributeValueMemberS).Value]}, nil
			}}
			w.http.route = func(req *http.Request) fakeResp {
				if req.URL.String() == w.c.CouncilID {
					return fakeResp{200, w.manifest}
				}
				if tc.name == "changed motion" && req.URL.Path == "/"+tc.last {
					return fakeResp{200, w.pdf + "!"}
				}
				return fakeResp{200, w.pdf}
			}
			if err := w.d.checkSources(t.Context(), &w.c); (err == nil) != tc.valid {
				t.Fatalf("source check: %v", err)
			}
		})
	}
}

func TestSourcePDFLimits(t *testing.T) {
	for _, tc := range []struct {
		name, header string
		size         int
		valid        bool
	}{
		{"worker maximum", "%PDF-", 50 << 20, true},
		{"too large", "%PDF-", 50<<20 + 1, false},
		{"worker header", "\r\n%PDF-", 128, true},
		{"not PDF", "html", 128, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := scenario(t)
			w.pdf = tc.header + strings.Repeat("x", tc.size-len(tc.header))
			h := sha256.New()
			io.WriteString(h, w.pdf)
			w.row["source_facts"].(*types.AttributeValueMemberM).Value["pdf_sha256"] = str(fmt.Sprintf("%x", h.Sum(nil)))
			w.c.Site.Files[w.c.Manifest[0]] = shared.SiteFingerprint(w.row)
			if err := w.d.checkSources(t.Context(), &w.c); (err == nil) != tc.valid {
				t.Fatalf("source check: %v", err)
			}
		})
	}
}
