# Expérimentations Gemini de novembre 2026

| Ensemble | Pièces et conclusion |
|---|---|
| Extraction A/B/C et inventaire à cinq appels | [Protocole et résultats](docs/GEMINI_PILOT_FIDELITE.md), bancs `extraction_*` et `inventory_*`, candidat D23/B. Les deux comparaisons sont restées incomplètes. |
| PDF natif, texte local et projection | [Comparatif PDF/texte](docs/GEMINI_PDF_TEXTE.md) et [comparatif natif](docs/GEMINI_FIDELITE_NATIVE.md). Journaux JSONL, configurations exactes, rendus figés et scripts PyMuPDF. Le PDF natif reste utilisé. |
| Revue par passage et par cellule | Bancs `passage_*`, [témoins, réponses et empreintes](lambdas/worker/corpus/fixtures/passage-review/) et [lot réservé](lambdas/worker/corpus/holdout-01/README.md). Le veto sur les tableaux n’a pas été intégré. |
| Contexte historique | [Audit Gemini avant migration](docs/AUDIT_PIPELINES_GEMINI.md), [note Brevo de septembre](NEXT_SESSION.md), ancien banc `corpus_test.go` et son manifeste limité au gabarit. |

Les [quatre PDF de conception, leurs annotations et les deux premiers lots](../../../lambdas/worker/corpus/README.md) servent encore aux tests Worker. Ils restent à cet endroit avec leurs empreintes. Les journaux natif et texte ci-dessus sont également lus par les tests de régression. Les bancs et prototypes sont tous hors du package Worker normal.

## Rejeu des bancs avec les données figées

Depuis la racine, assembler un répertoire temporaire à partir de la base `3cd305a` déjà présente dans `main`, des sources archivées et des fixtures partagées. Les sources Worker et Shared de cette base sont identiques à celles de `c9b8415`. Le script affiche le chemin préparé. Utiliser un cache Go dont les dépendances du Worker sont déjà disponibles.

```sh
replay_dir=$(docs/archive/gemini-2026-11/prepare-replay.sh)
(cd "$replay_dir/lambdas/worker" && GOPROXY=off GOSUMDB=off AWS_EC2_METADATA_DISABLED=true go test -race -count=1 -run '^(TestExtraction|TestInventory|TestPDFTextComparisonOffline|TestPassage)' ./...)
```

Cette sélection inclut les simulations de transport, l’inventaire, les rendus textuels archivés et la vérification des requêtes figées. Les entrées `TestAuthorized*` et les anciens essais réels sont documentés à titre historique. Le rejeu ci-dessus utilise des réponses archivées ou simulées. Il ne demande ni clé ni nouvelle génération, et il ne regénère pas le texte des PDF.

Le lot réservé inclut son [journal de résultats](lambdas/worker/corpus/holdout-01/resultats.txt), la source de rejeu et les instructions de rendu historique. Dans le répertoire préparé, les empreintes des PDF et du rejeu peuvent être vérifiées séparément. L’empreinte d’origine de `financial_review.go` dans `contract.sha256` diffère déjà sur la base disponible. Les six autres entrées correspondent. L’empreinte originale est préservée et le journal reste la référence de la mesure historique.

## Vérification transversale par passage

Le banc teste uniquement la deuxième requête du Worker. Il reprend son candidat, son PDF natif, le contrôle des champs, les preuves de chaque fait et les vérifications financières. Un index indépendant numérote les pages physiques, les articles, tableaux et annexes détectables dans le rendu local figé. Le modèle doit également lire les subdivisions à l'intérieur d'un repère et examiner les images dans le PDF original. Les annotations de référence restent réservées à la notation.

Depuis `lambdas/worker`, `go test -race -count=1 -run '^TestPassage'` exerce les douze cas et les rejets du contrat avec des réponses simulées. Le contrôle de chaque document est construit sur le barème de novembre. Les deux variantes retirent un fait ou altèrent le résumé. D07 perd le calendrier HMSA, D09 la date de décision, D10 le total imprimé des CP et D23 le délai applicable aux justificatifs. Les erreurs injectées concernent respectivement l'unité du tarif, la section d'un montant, une comparaison de colonnes et le stade du paiement.

Une citation textuelle autonome retrouvée dans le repère et la page d'origine peut produire un fait v2 proposé. Go vérifie les références, le lien financier et le candidat résultant en mémoire. Le banc distingue une fiche admissible telle quelle, une proposition en attente de fusion et une suspension. La décision porte exclusivement sur la simulation. La mutation du candidat et l'attribution d'une approbation restent hors de ce banc.

### Lot réel après autorisation distincte

Pour le prochain essai, le banc peut sélectionner la seule variante avec omission d’un PDF figé. La vérification utilise Gemini 3.8 Flash MEDIUM, un plafond de 8 192 tokens de sortie (raisonnement compris) et 90 secondes par requête. La réserve du banc au tarif paramétré pour novembre est de 0,06072 USD pour l’unique appel. Douze réserves représenteraient 0,72864 USD et le précontrôle bloquerait le lot entier au plafond historique de 0,55 USD. Vérifier le tarif et obtenir l’autorisation avant l’essai. Le transport limite chaque tentative à une génération.

Pour l’omission D10, depuis `lambdas/worker`, choisir un journal neuf et le fichier de clé privé après autorisation, puis utiliser la commande suivante.

```sh
WATCHDOG_AUTHORIZED_PASSAGE_REVIEW=1 \
WATCHDOG_PASSAGE_OMISSION_PDF=D10-2026_128.pdf \
WATCHDOG_PASSAGE_KEY_FILE=/private/tmp/watchdog-passage-key \
WATCHDOG_PASSAGE_OUTPUT=/private/tmp/watchdog-d10-table-results.jsonl \
go test -count=1 -run '^TestAuthorizedPassageReview$' -timeout 4m
```

Le journal enregistre les empreintes du PDF, du schéma et des parties de requête, la réponse, les tokens d'entrée, de sortie et de raisonnement, la latence, le coût estimé et la décision Go. Les compteurs automatiques utilisent des correspondances littérales avec les mutations. Adjuger à l'aveugle les paraphrases et chaque constat supplémentaire sur le PDF avant de publier les scores. Un témoin peut contenir une véritable omission hors barème.

Pour chaque document, compter séparément les omissions détectées et manquées, les affirmations erronées détectées et manquées, les propositions correctes, les faux ajouts proposés et ceux admis par Go, ainsi que les témoins bloqués à tort. Compter les fiches admissibles telles quelles, les fiches en attente de fusion et les fiches suspendues. Compter une suspension correcte séparément d'une récupération. Inclure les tentatives interrompues dans le bilan de coût et de temps. Rapporter le coût par fiche effectivement admissible et le numérateur/dénominateur de chaque taux.

### Lot réservé de généralisation

Avant tout ajustement, figer la version du code, les prompts, le schéma, le modèle et les règles de notation. Réserver au moins six PDF d'autres séances dont plusieurs sujets nouveaux, un tableau dense et une annexe image. Annoter dispositions critiques, preuves et incertitudes sans consulter les candidats. Constituer les témoins et les mutations séparément. Appliquer le même repérage documentaire et le même vérificateur, sans ajouter de catégorie. Toute modification après consultation de ce lot impose un autre lot réservé pour évaluer la nouvelle version.

Pour passer à la fusion finale, exiger sur les deux lots zéro affirmation critique erronée acceptée, zéro omission critique silencieuse et zéro faux ajout admissible après adjudication. Une fiche suspendue compte dans le taux de blocage. Fixer avant l'essai le taux de témoins résolubles devant passer ainsi que le coût acceptable par fiche. Les petits effectifs permettent de décider de la suite du développement ; le contrôle de la fiche publiée et des entrées de newsletter reste une vérification de bout en bout ultérieure.

### Lot réel du 23 novembre 2026

Les témoins D07, D09 et D10 sont désormais lus depuis les candidats figés dans `fixtures/passage-review/`. Les métadonnées de localisation du corrigé ont été retirées. La preuve du public HMSA vient de l’exposé de la page 2, où son créneau particulier ne figure pas. D23 conserve son candidat antérieur. Avant l’ouverture du client réel, le contrôle hors ligne intercepte les douze corps HTTP produits par le SDK, vérifie le PDF et les champs texte, recherche les indications du corrigé et contrôle les empreintes de la version figée.

Le lot s’est arrêté à la première troncature après deux requêtes, sans reprise. Le témoin D10 a produit un rapport complet sur dix repères et huit faits, admis par Go. Pour la variante D10 privée du total des CP, la réponse s’est interrompue dans `coverage`, avant les constats. La détection sémantique est indéterminée. La fiche est restée bloquée au contrôle technique.

| Cas | Entrée | Sortie visible | Raisonnement | Secondes | Coût estimé USD | Fin |
|---|---:|---:|---:|---:|---:|---|
| D10 témoin | 4 978 | 1 166 | 1 781 | 23,965 | 0,01478475 | STOP |
| D10 omission | 4 844 | 257 | 3 821 | 32,286 | 0,01892550 | MAX_TOKENS |

Coût total estimé de 0,03371025 USD. Les dix autres cas sont non exécutés. La limite de 4 096 tokens de sortie, raisonnement compris, a interrompu le deuxième appel avant le délai de 90 secondes. Empreinte SHA-256 du journal privé : `a2fde1d31f413a1904936f085f303d76935b4ac26fc53c52b87155755c9bac20`.

### Rejeu hors ligne du tableau D10

L’essai réel à 8 192 tokens avait produit un JSON complet en 36,205 s. Le repère 9 de la page physique 4 désignait tout le tableau. Le modèle y rattachait deux variations par opération et un écart de colonnes déjà signalé pour Prévert. Go admettait les dix repères et les sept faits candidats alors que le total imprimé de la variation des CP manquait.

Le banc conserve une seule ligne de rapport par repère et enrichit l’index avec les coordonnées et libellés de certaines lignes et colonnes du rendu PDF. Go compare localement le montant signé, le rôle, la période identifiée, la preuve et le rattachement déclarés. Les montants restent dans le PDF. Un fait peut couvrir deux lignes d’équilibre dont les libellés, la valeur et la section concordent. Une variation portée par une seule opération et répétée à l’identique au total peut être couverte par le fait sur cette opération. Une citation narrative alternative doit localiser l’opération et sa variation. Les totaux à plusieurs composantes demandent un fait distinct. Le banc suspend aussi une cellule sélectionnée dont l’association ou l’unité reste incertaine.

Le rejeu des deux réponses réelles archivées admet le témoin et suspend la variante à la ligne 15, colonne 9. Cette suspension est attribuée à Go. Pour attribuer une détection à Gemini lors du prochain essai, exiger un constat identifiant le total de −1 200 000 €, avec la ligne, la colonne et la page correctes. Exiger aussi une suspension sans proposition financière automatique. Le témoin archivé reste vérifié hors ligne. Les anciens corps HTTP sont contrôlés avec l’index historique et les anciens paramètres. Le nouveau jeu a ses propres empreintes.

Sur les témoins, l’index grossit de 285 octets UTF-8 pour D10 et de 208 pour D09. La taille de l’index reste identique pour D07 et D23. Les rapports simulés gardent le même nombre de lignes et la même taille sérialisée. La longueur du rapport réel, les tokens de raisonnement et la latence restent à mesurer.
