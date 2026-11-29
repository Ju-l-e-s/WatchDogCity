# Benchmark Gemini sur PDF natif et texte local

Les deux bras utilisent `gemini-3.8-flash` avec raisonnement `LOW`, un seul appel par document et le même prompt. A reçoit le PDF original. B reçoit uniquement son rendu textuel UTF-8 de référence. La réponse se limite à `critical_facts`, avec les champs factuels et les preuves de `source_facts` v2. Le niveau de diffusion et les métadonnées de publication sont absents du benchmark. La rédaction d'une fiche ou d'un résumé est une étape distincte. [Modèle et configurations Google](https://aistudio.google.com/docs/models/gemini-3.8-flash)

Le benchmark est isolé dans un test Go. Les essais de l'architecture expérimentale à cinq appels sont suspendus. Son code, ses traces et les anciens résultats sont conservés. Les versions antérieures servent de contexte, car le prompt ou les paramètres diffèrent.

Le lot réel a obtenu 15 groupes complets sur 20 dans chaque bras. Le PDF natif reste le choix provisoire. Les [réponses brutes du lot](../lambdas/worker/corpus/pilot_pdf_text_2026-11.jsonl) sont conservées pour le rejeu. Voir le [diagnostic et le protocole PDF natif avant/après](GEMINI_FIDELITE_NATIVE.md).

## Prétraitement vérifié hors ligne

Le [rendu PyMuPDF](../scripts/localtest/pdf_text/render.py) utilise la version 1.28.2. Il ordonne le texte par position, garde les titres et numéros d'articles et insère des repères par page physique. Les tableaux détectés sont transcrits à leur place avec leurs colonnes, leurs lignes et leurs cellules fusionnées. Une comparaison des caractères dans chaque cellule permet de corriger les espaces créés par le découpage d'un nombre sans en modifier les chiffres, la ponctuation ou le signe. Les cellules où les deux lectures divergent, les associations incertaines et les zones image sont signalées. Le [manifeste](../lambdas/worker/corpus/fixtures/pilot-2026-11-text/manifest.json) associe l'empreinte de chaque rendu à celle du PDF et des annotations. [Documentation PyMuPDF](https://pymupdf.readthedocs.io/en/latest/page.html#Page.find_tables)

| PDF | Pages | Texte UTF-8 | Rendu local mesuré, ordre de grandeur | Contrôle documentaire |
|---|---:|---:|---:|---|
| D07 | 3 | 6 309 octets | 0,20 s | Sept vacataires, du 21 janvier au 27 février 2027, créneau du 21 au 22 janvier pour les habitations mobiles et personnes sans abri, cinq tarifs et vote unanime. Le barème reste distinct d'un total budgétaire. |
| D09 | 5 | 9 819 octets | 0,61 s | Les totaux dépenses et recettes sont associés aux sections investissement (**−1 102 550,42 €**, p. 3) et fonctionnement (**+233 364,06 €**, p. 4). Quatre cellules de libellés sur ces pages sont signalées pour découpage imparfait. Les quatre cellules de total sont intactes. |
| D10 | 4 | 10 153 octets | 0,53 s | La grille sépare la révision AP de **−500 000 €**, les variations CP de **−200 000 €** et **−1 000 000 €** et le total CP de **−1 200 000 €**. Les colonnes Prévert conservent **7 179 457,12 €**, **−200 000 €** imprimés, puis **6 479 457,12 €**. Leur différence avant/après est **−700 000 €**. Deux cellules des colonnes de financement prévisionnel associent plusieurs libellés ou montants et sont signalées. |
| D23 | 17 | 20 259 octets | 0,57 s | L'approbation et l'autorisation de signature, le plafond de **23 792 €**, l'assiette de **47 582,18 € HT**, le prorata, le versement unique sur justificatifs et le délai de six mois sont retrouvables. La formule p. 5 est mal décodée, tandis que sa règle écrite reste lisible. Les p. 10–13 et 15–17 contiennent des annexes image, dont le plan de financement p. 15 et le détail des dépenses payées par la commune p. 16. |

Ces mesures locales sont celles d'une exécution sur le poste de travail. Elles ne représentent ni un percentile ni le temps API. Les tests retrouvent les passages utiles aux **20 groupes critiques et deux annotations complémentaires** dans le texte. Ce résultat mesure le matériau documentaire disponible. Il ne mesure pas les faits que Gemini saura en tirer. Les annexes image de D23 introduisent une différence réelle de contenu entre A et B, à noter séparément lors de la comparaison.

## Mesures et décision

1. Noter chaque groupe figé par PDF et par bras. Utiliser les états complet, partiel, absent et erroné. Une fiche de score tient une ligne par identifiant des [annotations](../../../../lambdas/worker/corpus/pilot_2026-11.json), plus une ligne pour toute affirmation nouvelle. Traiter la divergence Prévert et les 495 arbres de D23 comme deux observations complémentaires.
2. Examiner à part les erreurs critiques, omissions, affirmations non étayées et qualifications financières erronées. Vérifier le signe, la période, l'unité, le référent et le stade des montants ainsi que les dates, les conditions de versement et les votes. Un versement annoncé pour plus tard ne prouve aucun encaissement. La dépense communale payée en D23 p. 16 et l'encaissement de la subvention sont deux opérations distinctes.
3. Pour chaque preuve, contrôler d'abord le numéro physique et la présence du passage dans le PDF original. En cas de texte non retrouvé ou de colonne mal transcrite, relire l'original visuellement. Vérifier ensuite si ce passage établit effectivement le fait. Un bon extrait associé à la mauvaise colonne ou au mauvais stade demeure insuffisant. La commande `render.py --evidence <journal.jsonl>` aide à localiser les extraits et n'évalue pas ce qu'ils prouvent.
4. Comparer les sorties brutes issues du même lot, en masquant les étiquettes des bras pendant la notation si possible. Déclarer séparément les réponses tronquées, invalides ou non produites. Mesurer par appel et par bras les tokens d'entrée, de réponse et de raisonnement, le coût estimé et la durée réelle. Le banc alterne l'ordre des bras entre documents. Ajouter le temps local du rendu au bilan de B pour estimer son délai de bout en bout. Les timeouts restent des observations censurées.
5. Garder le PDF natif comme référence pour les dossiers comportant des preuves utiles dans des images ou des cellules ambiguës. Favoriser le texte si la fidélité mesurée préserve les conditions, montants, dates et votes sans nouvelle erreur critique et avec un gain observable de coût ou de durée. Quatre documents et une génération par bras donnent un premier signal, avec très peu d'information sur la variabilité.

## Budget et délais

Google facture le tarif Standard de **0,75 USD/M tokens en entrée** et **3,75 USD/M en sortie**, raisonnement inclus, jusqu'au 31 décembre 2026. Les tarifs passent respectivement à **1,50** et **7,50 USD/M** au 1er janvier 2027. La réserve suppose le tarif plein sur l'entrée, y compris en cas de cache. Les compteurs renvoyés permettent de recalculer le coût estimé. [Tarifs officiels](https://aistudio.google.com/docs/pricing#gemini-3.8-flash)

| Bras | Appels SDK | Réserve de tokens par appel, entrée / sortie | Réserve aux tarifs de novembre |
|---|---:|---:|---:|
| A, PDF | 4 | 40 000 / 4 096 | 0,18144 USD |
| B, texte | 4 | 32 000 / 4 096 | 0,15744 USD |
| Total | **8** | 288 000 / 32 768 | **0,33888 USD** |

Le plafond global estimé est de **0,35 USD**. L'enveloppe d'entrée utilise une estimation conservatrice avant l'appel et les compteurs API après celui-ci. Avec les tarifs de janvier, la réserve totale atteint **0,67776 USD** et le banc bloque le lot avant son premier appel. Le compteur et la réserve sont communs aux deux bras. Le transport permet une seule requête HTTPS de génération, vers le modèle attendu, par appel SDK. Une erreur technique, une consommation inconnue ou hors réserve ou une version de modèle inattendue arrête le lot sans retry.

Le délai est de **150 s par appel** avec **22 min pour le lot**. Les appels précédents de 87 et 75 s servent au dimensionnement. Le journal distingue écriture de la requête, attente du premier octet, lecture, traitement local et durée totale. Il conserve le délai configuré et la durée observée séparément.

## Commandes

Préparer et vérifier la dépendance locale, depuis la racine du dépôt.

```sh
python3.14 -m venv /private/tmp/watchdog-pdf-text-venv
/private/tmp/watchdog-pdf-text-venv/bin/python -m pip install --only-binary=:all: -r scripts/localtest/pdf_text/requirements.txt
/private/tmp/watchdog-pdf-text-venv/bin/python scripts/localtest/pdf_text/render.py
/private/tmp/watchdog-pdf-text-venv/bin/python -m unittest discover -s scripts/localtest/pdf_text -v
(cd lambdas/worker && go test -race -count=1 -run '^TestPDFTextComparisonOffline$')
```

Après autorisation séparée, déposer la clé Gemini dans un fichier régulier mode `0600` distinct du journal. Utiliser un chemin neuf pour le journal, également créé en `0600`.

```sh
cd lambdas/worker
WATCHDOG_AUTHORIZED_PDF_TEXT_AB=1 \
WATCHDOG_PDF_TEXT_AB_KEY_FILE=/private/tmp/watchdog-pdf-text-key \
WATCHDOG_PDF_TEXT_AB_OUTPUT=/private/tmp/watchdog-pdf-text-ab.jsonl \
go test -count=1 -run '^TestAuthorizedPDFTextComparison$' -timeout 23m
```

Le journal contient les empreintes des entrées, le modèle servi, les réponses brutes, les compteurs et les erreurs classifiées. Le traitement du journal de preuves se fait hors ligne depuis la racine du dépôt.

```sh
/private/tmp/watchdog-pdf-text-venv/bin/python scripts/localtest/pdf_text/render.py --evidence /private/tmp/watchdog-pdf-text-ab.jsonl
```
