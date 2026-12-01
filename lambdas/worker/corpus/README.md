# Corpus de régression du Worker

`make test` exécute les tests du Worker avec des réponses simulées et des traces déjà enregistrées. Les fixtures PDF publiques sont synthétiques et portent ce marquage dans chaque page. Elles peuvent être regénérées à partir des extraits revus avec `python3 lambdas/worker/corpus/make_public_fixtures.py` depuis la racine.

| Données | Exercices hors ligne |
|---|---|
| [Manifeste des fixtures synthétiques](fixtures/public-manifest.json) | Les cinq cas D02, D07, D09, D10 et D23 conservent les extraits, pages et valeurs utiles. Le manifeste sépare les URL et SHA-256 des PDF sources des SHA-256 des fixtures. |
| `pilot_2026-11.json`, `pilot_2026-11_baseline.json`, `pilot_2026-11_second.json` | Annotations du corpus historique et réponses archivées. Les tests rejouent la projection, les votes, les omissions et une sortie tronquée. |
| `fixtures/funding-review/` | Revue d’une convention complète, récupération de clause littérale, refus des rattachements erronés et échéance non établie. |

Les tests de projection lisent les journaux natif et texte dans l’[archive Gemini](../../../docs/archive/gemini-2026-11/README.md). Ils n’évaluent pas le rendu d’un scan réel. Le rejeu historique exact requiert les originaux vérifiés hors dépôt et suit les instructions de l’archive.
