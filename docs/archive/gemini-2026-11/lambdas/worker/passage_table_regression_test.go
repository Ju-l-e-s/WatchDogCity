package main

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/watchdog/shared"
)

func TestPassageTableRecordedD10(t *testing.T) {
	for _, c := range makePassageCases(t) {
		if !strings.HasPrefix(c.sample.ID, "D10") || c.variant == "contradiction" {
			continue
		}
		t.Run(c.variant, func(t *testing.T) {
			file := "D10-control-report-4096.json"
			if c.variant == "omission" {
				file = "D10-omission-report-8192.json"
			}
			raw, err := os.ReadFile("corpus/fixtures/passage-review/" + file)
			require.NoError(t, err)
			adds, err := previewPassages(context.Background(), c.sample, c.candidate, c.regions, string(raw))
			require.Empty(t, adds)
			if c.variant == "control" {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, errFactCheckReview)
			require.ErrorContains(t, err, "L15 C9")
			require.ErrorContains(t, err, "lacks a compatible fact")
			honest, _ := json.Marshal(c.replay(t))
			_, err = previewPassages(context.Background(), c.sample, c.candidate, c.regions, string(honest))
			require.ErrorContains(t, err, "reported table omission p4 L15 C9")
		})
	}
}

func TestPassageTableRejectsFalseLinks(t *testing.T) {
	for _, c := range makePassageCases(t) {
		if c.variant != "control" {
			continue
		}
		switch c.sample.ID[:3] {
		case "D09", "D10":
			for _, change := range []string{"colonne", "période", "signe", "ligne", "catégorie", "rôle", "preuve", "texte publié", "rattachement"} {
				t.Run(c.sample.ID+"/"+change, func(t *testing.T) {
					candidate := *c.candidate
					candidate.CriticalFacts = slices.Clone(candidate.CriticalFacts)
					id := "D10-cp-total"
					if strings.HasPrefix(c.sample.ID, "D09") {
						id = "D09-investissement"
					}
					idx := slices.IndexFunc(candidate.CriticalFacts, func(f shared.SourceFact) bool { return f.ID == id })
					f := &candidate.CriticalFacts[idx]
					m := *f.Money
					f.Money = &m
					switch change {
					case "colonne":
						f.Evidence.Cell = strings.Split(f.Evidence.Cell, " / ")[0] + " / CP ouvert 2026"
					case "période":
						m.Period = "2027"
					case "signe":
						m.Cents = new(-*m.Cents)
					case "ligne":
						f.Evidence.Cell = "Autre opération / Réajustement Répartition des CP 2026_DM1"
					case "catégorie":
						m.Category = "RECETTE"
					case "rôle":
						m.Role = "COMPOSANTE"
					case "preuve":
						f.Evidence.Excerpt = "TOTAL | 12 000 €"
					case "texte publié":
						if id == "D10-cp-total" {
							f.Label = "Tarif du repas"
							m.Role = "TARIF"
						} else {
							f.Label = "Variation des seules recettes d'investissement"
						}
					case "rattachement":
						if id == "D10-cp-total" {
							m.TotalOf = []string{"D10-ap-prevert"}
						} else {
							f.Evidence.Cell = "Total Dépenses d'investissement / Total DM1"
						}
					}
					report, err := json.Marshal(c.replay(t))
					require.NoError(t, err)
					_, err = previewPassages(context.Background(), c.sample, &candidate, c.regions, string(report))
					require.Error(t, err)
				})
			}
		case "D07":
			report, _ := json.Marshal(c.replay(t))
			adds, err := previewPassages(context.Background(), c.sample, c.candidate, c.regions, string(report))
			require.NoError(t, err)
			require.Empty(t, adds)
			amounts := map[string]int64{}
			for _, f := range c.candidate.CriticalFacts {
				if m := f.Money; m != nil {
					require.Equal(t, "TARIF", m.Role)
					require.Equal(t, "TARIF", m.Category)
					amounts[m.Basis] = *m.Cents
				}
			}
			require.Len(t, amounts, 5)
			require.ElementsMatch(t, []int64{200, 207, 311, 3500, 7500}, []int64{amounts["par enquête famille"], amounts["par formulaire logement"], amounts["par formulaire individuel"], amounts["pour les transports sur la période"], amounts["pour la formation et le repérage"]})
		}
	}
}

func TestPassageTableUnseenLayouts(t *testing.T) {
	sample := pdfTextSample{text: "=== Page physique 1 ===\nExercice 2028\nTableau 1 — test\n"}
	sample.Pages = 1
	layout := func(src string) sourceRegion {
		s := sample
		s.text += src
		regions, err := sourceRegions(s)
		require.NoError(t, err)
		return regions[len(regions)-1]
	}
	r := layout("L01 | Objet | Décision\nL02 | Jardin partagé | Ouverture approuvée")
	require.Len(t, r.table, 1)
	a := r.table[0]
	f := shared.SourceFact{Kind: "DECISION", Label: "Jardin partagé : ouverture approuvée", Evidence: shared.PDFPassage{Page: 1, Cell: "Jardin partagé / Décision", Excerpt: "Ouverture approuvée"}}
	require.True(t, a.matches(f))
	f.Label = "Ouverture refusée du jardin partagé"
	require.False(t, a.matches(f))

	r = layout("L01 | Service | Tarif 2028 (€ par heure)\nL02 | Atelier | 2,50 €")
	require.Len(t, r.table, 1)
	a = r.table[0]
	f = shared.SourceFact{Kind: "FINANCE", Label: "Atelier", Money: &shared.SourceMoney{Role: "TARIF", Category: "TARIF", Cents: new(int64(250)), Period: "2028", Basis: "par heure"}, Evidence: shared.PDFPassage{Page: 1, Cell: "Atelier / Tarif 2028 (€ par heure)", Excerpt: "Atelier | 2,50 €"}}
	require.True(t, a.matches(f))
	f.Money.Basis = "par mois"
	require.False(t, a.matches(f))
	f.Money.Role = "TOTAL"
	require.False(t, a.matches(f))
	r = layout("L01 | Secteur | Enveloppe (€)\nL02 | Sous-total Nord | −24,50 €\nL03 | Sous-total Sud | 30,00 €")
	require.Len(t, r.table, 2)
	require.Equal(t, int64(-2450), r.table[0].cents)
	require.Equal(t, "TOTAL", r.table[1].role)
	r = layout("L01 | Session | Tarif (€ par heure)\nL02 | Stage 2030 | 2,50 €")
	require.Len(t, r.table, 1)
	require.Equal(t, "2030", r.table[0].period)
	r = layout("L01 | Projet | Orientation retenue\nL02 | Jardin | Autorise les travaux")
	require.Len(t, r.table, 1)
	require.True(t, r.table[0].decision)
	r = layout("L01 | Section | Rubrique | Montant (€)\nL02 | [fusion] | Sous-total Nord | 19 €")
	require.Len(t, r.table, 1)
	require.Equal(t, "Sous-total Nord", r.table[0].subject)
	r = layout("L01 | Association | Aide exceptionnelle\nL02 | Chorale | 390 €")
	require.Len(t, r.table, 1)
	require.Equal(t, "Chorale", r.table[0].subject)
	for _, bad := range []string{
		"L01 | Service | Tarif 2028 (€)\nL02 | Stage 2030 | 5 €",
		"L01 | Service | Tarif 2028 | Tarif 2028\nL02 | Atelier | 10 € | 15 €",
		"L01 | Projet | Variation T1 2028 (€)\nL02 | Travaux | 10",
		"L01 | Projet | Montant (k€)\nL02 | Travaux | 10",
		"L01 | Projet | Montant (€)\nL02 | Travaux | 10 € 20 €",
		"L01 | Projet | Montant (€)\nL02 | Travaux | 10 €\n[Cellule à vérifier : L2 C2.]",
		"L01 | Projet | Montant (€)\nL02 | [fusion] | 10 €",
		"L01 | Projet | [fusion] | [fusion]\nL02 | Bilan | 100 € | 20 €",
	} {
		r := layout(bad)
		require.NotEmpty(t, r.tableIssue, bad)
		err := checkTableCoverage([]sourceRegion{r}, passageReport{Passages: []passageLine{{Region: new(0), Secondary: "sans effet"}}}, nil)
		require.ErrorContains(t, err, "ambiguous table")
	}
}

func TestPassageIndexSize(t *testing.T) {
	for _, c := range makePassageCases(t) {
		if c.variant != "control" {
			continue
		}
		old := slices.Clone(c.regions)
		for i := range old {
			old[i].table = nil
			old[i].tableIssue = ""
		}
		indexText := func(regions []sourceRegion) string {
			contents, err := passageContents(c.sample, c.candidate, regions)
			require.NoError(t, err)
			_, index, ok := strings.Cut(contents[0].Parts[1].Text, "\nRepères :")
			require.True(t, ok)
			return index
		}
		newIndex, oldIndex := indexText(c.regions), indexText(old)
		if strings.HasPrefix(c.sample.ID, "D10") {
			t.Logf("frozen baseline index:%s", oldIndex)
		}
		report := c.replay(t)
		before, _ := json.Marshal(report)
		c.regions = old
		after, _ := json.Marshal(c.replay(t))
		// Only client-generated financial checks may be reordered by map iteration.
		require.Equal(t, len(before), len(after))
		t.Logf("%s: %d regions, %d -> %d index characters, +%d UTF-8 bytes, scripted report %d bytes (+0)", c.sample.ID, len(old), len([]rune(oldIndex)), len([]rune(newIndex)), len(newIndex)-len(oldIndex), len(before))
		require.Equal(t, int32(8192), passageConfig().MaxOutputTokens)
	}
}
