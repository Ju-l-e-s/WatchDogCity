# Corpus de régression du Worker

`make test` exécute les tests du Worker sans accès à Gemini. Aucun tag Go spécial n’est requis pour ce corpus.

| Données | Exercices hors ligne |
|---|---|
| `pilot_2026-11.json` et `fixtures/pilot-2026-11/` | Quatre PDF D07, D09, D10 et D23, vingt groupes critiques et deux observations complémentaires. Les tests chargent les quatre actes et vérifient leurs empreintes. |
| `pilot_2026-11_baseline.json` et `pilot_2026-11_second.json` | Réponses historiques et mesures des deux lots. Les tests rejouent la projection, les votes, les omissions et une sortie tronquée. Les annotations servent de référence documentaire. |
| `fixtures/funding-review/` | Revue d’une convention complète, récupération de clause et refus de corrections non étayées à partir de cas figés D02 et D23. |

Les tests de projection et de fidélité relisent aussi les journaux natif et texte dans l’[archive Gemini](../../../docs/archive/gemini-2026-11/README.md). Les bancs de comparaison, le prototype d’inventaire, l’index par passage et l’ancien manifeste à gabarit sont conservés avec leurs propres données dans cette archive. Le [rapport d’inventaire](../../../docs/AUDIT_INVENTAIRE_CODE_2026-11-29.md) décrit l’état initial.

Le test de compatibilité financière conserve le cas qui garantit l’absence d’appel ciblé inutile. Le scénario de confirmation d’une omission bloquante est exercé par `TestPilotSourceOnlyOmissions` et le délai D02 est exercé par `TestFundingFrozenCandidates`. Le banc opt-in historique ignorait son unique gabarit. Il reste disponible dans l’archive.
