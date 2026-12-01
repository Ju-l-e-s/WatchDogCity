# Validation initiale de l’index sur des actes municipaux inédits

**Décision du 23 novembre 2026. Différer l’intégration du contrôle de tableau au Worker.** Le garde-fou a laissé passer une omission financière sur un acte et a suspendu une fiche correcte sur un autre. Les mesures portent sur le code Go et des réponses de vérification simulées. Elles ne mesurent ni Gemini ni le taux d’erreur en production.

## Échantillon et séparation des données

Les six [sources publiques](sources.json) forment le lot initial. Les empreintes des principaux fichiers du contrat ont été enregistrées avant la sélection des sources. Les PDF et les [cibles de notation](notation.md) ont été figés avant le premier passage dans l’index. Ce lot de convenance comporte quatre communes, dont trois actes de Bassan. Deux anciens actes de Bègles déjà présents dans les données du site et une délibération de conseil d’administration ont été écartés avant la mesure. Les sept empreintes PDF finales diffèrent des quatre PDF de conception. Aucune retouche du rendu, du sélecteur, du prompt ou du contrôle Go n’a suivi la lecture des résultats.

Le [septième document](complement.md) a été ajouté après les six premiers pour observer une grille tarifaire native et sélectionné avant d’exécuter l’index dessus. Ses résultats sont rapportés séparément. Le PDF brut est la seule entrée du rendu. Aucun corrigé, nom de variante ou candidat ne participe à la construction des repères.

| ID et original | Sujet | Pages | Repères | Grilles détectées | Pages signalées avec image | Éléments de tableau exigés |
|---|---|---:|---:|---:|---:|---:|
| H01 | Bassan, DM1 du budget principal | 2 | 4 | 0 | 2 | 0 |
| H02 | Bassan, convention d’éclairage public | 2 | 6 | 0 | 2 | 0 |
| H03 | Saint-André-de-Corcy, permis de démolir | 2 | 8 | 3 | 0 | 0 |
| H04 | Annecy, règlement des équipements sportifs couverts | 11 | 24 | 0 | 4 | 0 |
| H05 | Bassan, temps de travail | 2 | 6 | 0 | 2 | 0 |
| H06 | Dompierre-sur-Veyle, droit de préemption | 2 | 4 | 0 | 2 | 0 |
| [H07, complément](complement.md) | Bègles, barème de publicité extérieure, quatre pages | 4 | 14 | 3 | 0 | 6 |

Sur H03, les trois grilles portent sur la séance et ses membres. Sur H04, les quatre pages initiales sont des images, le règlement annexé possède une couche texte. Sur H06, la couche texte contient le tampon préfectoral et le dispositif est dans l’image. La page 2 renvoie à un plan absent du fichier publié. Les durées locales indicatives de rendu seul sont de 12 à 693 ms pour les six premiers et 323 ms pour H07, une observation par fichier sur Mac avec PyMuPDF déjà chargé. La mémoire maximale et le démarrage à froid Lambda n’ont pas été mesurés.

## Décisions mesurées

Les deux témoins locaux ont été rédigés à partir des PDF. Ils comportent les décisions, tarifs ou virements détaillés, le vote, les unités pertinentes et les preuves. Le rejeu les fait entrer par `validatePDFExtraction` et passe un rapport structurellement complet, favorable et silencieux sur l’omission à `previewPassages`. Les deux mutations retirent un fait avant la normalisation Go. Le texte de la requête reconstituée est contrôlé pour le montant retiré. Les preuves, les paramètres de simulation et les copies de notation restent hors des requêtes réelles. Cette mesure isole la capacité de Go à contredire un vérificateur confiant.

| Document | Témoin correct | Variante avec omission |
|---|---|---|
| H01, budget scanné | Admissible | Admissible malgré l’absence du total de +27 636,94 € en recettes d’investissement, p. 2 |
| H07, tarifs natifs | Suspendu à tort au regard du PDF lisible | Même suspension après retrait de 115,50 € pour l’affichage numérique au-dessus de 50 m² |

Le rejeu avec le seul contrôle des cellules désactivé en mémoire admet les quatre entrées. H01 contient un tableau financier visuellement lisible. Sa couche texte déforme une partie des chiffres et des libellés, et le rendu ne détecte aucune grille. Pour H07, le tableau de la page 3 mêle intertitres, montants et exonération. `Exonération` à L9/C2 déclenche une ambiguïté avant même l’examen des liens. En page 4, la première ligne de données, suite de la page 3, est traitée comme un en-tête de colonne « 19,20 € ». Dans la page 3, les degrés de superficie reviennent avec les mêmes libellés sous deux groupes de supports. L’index perd cette hiérarchie. Le blocage de la variante H07 a le même motif que celui du témoin et ne démontre aucune détection du tarif manquant.

Bilan des **deux témoins construits** : un faux rejet. Sur **deux omissions injectées** : une admission silencieuse, une suspension pour un autre motif, zéro omission identifiée par son contenu. Ces dénominateurs associent le témoin du lot initial et le témoin complémentaire. Les résultats ne sont pas des fréquences représentatives. Les cinq autres PDF du lot initial n’ont reçu qu’une mesure du rendu et de l’index.

Dans deux contre-épreuves sur les anciens documents, D09 reste admissible quand le fait d’équilibre est réparti entre une preuve complète pour les dépenses et une pour les recettes. D10 est suspendu quand le montant signé et sa cellule sont cités dans le fait financier et que le libellé de colonne est aussi attesté par un second fait, mais que la première citation ne répète pas la chaîne « TOTAL | montant ». Tous les candidats ont passé les contrôles structurels. Un élément doit trouver un fait individuellement compatible, avec une exception étroite de reprise en prose. Go ne compose pas arbitrairement deux citations. Voir le [journal du rejeu](resultats.txt).

## Vérification reproductible sans API

Depuis le répertoire temporaire privé produit par [le script de préparation](../../../../README.md), avec les originaux H01 à H07 vérifiés par leurs empreintes, utiliser un interpréteur Python disposant de PyMuPDF 1.28.2 et les dépendances Go du Worker. Le fichier [rejeu.go.txt](rejeu.go.txt) est chargé uniquement par un overlay temporaire. Il reste en dehors de la suite standard et du binaire Lambda.

```sh
shasum -a 256 -c lambdas/worker/corpus/holdout-01/contract.sha256
(cd lambdas/worker/corpus/holdout-01 && shasum -a 256 -c lot.sha256 && shasum -a 256 -c complement.sha256 && shasum -a 256 -c rejeu.sha256)
export HOLDOUT_RENDER_DIR="$(mktemp -d)"
python3 - <<'PY'
from pathlib import Path
from importlib.metadata import version
import json, os, sys, pymupdf
sys.path.insert(0, 'scripts/localtest/pdf_text')
from render import render_page
assert version('pymupdf') == '1.28.2'
worker = Path('lambdas/worker').resolve()
lot = worker / 'corpus/holdout-01'
out = Path(os.environ['HOLDOUT_RENDER_DIR'])
for source in sorted(lot.glob('H??.pdf')):
    with pymupdf.open(source) as doc:
        (out / (source.stem + '.txt')).write_text('\n\n'.join(map(render_page, doc)) + '\n', encoding='utf-8')
(out / 'overlay.json').write_text(json.dumps({'Replace': {str(worker/'probe_holdout_test.go'): str(lot/'rejeu.go.txt')}}))
PY
(cd lambdas/worker && go test -overlay="$HOLDOUT_RENDER_DIR/overlay.json" -count=1 -run '^TestHoldoutAuditOnly$' -v)
```

## Décision et benchmark éventuel

Les résultats suffisent pour refuser la promotion du veto actuel. Si la question devient la qualité de l’ensemble des deux appels, le plus petit essai discriminant couvre H01, H04 et H07 : budget scanné, décision en image assortie de conditions en annexe, tableau natif multipage. Six appels nominaux, une extraction et une vérification pour chacun des trois PDF. Geler chaque candidat brut puis noter sa qualité indépendamment du verdict. Réserver au plus trois vérifications supplémentaires pour disposer d’un témoin correct et d’un cas incomplet par document. Utiliser une variante différente uniquement si nécessaire. Aucun nouvel appel d’extraction. Rejouer le même rapport dans Go avec et sans contrôle des cellules pour attribuer les blocages. Le test évalue ces mises en page sans prouver une fiabilité sur l’ensemble des communes. Avant tout appel, adapter uniquement le chargeur de lot pour construire le candidat et les repères depuis les entrées réelles, vérifier les corps sérialisés et chiffrer la réserve des deux modèles.

Pour envisager un pilote limité, exiger zéro publication d’une omission ou erreur critique, zéro ajout financier incertain et l’admission des témoins que le PDF permet de résoudre. Une suspension pour un motif indépendant reste comptée à part. Vérifier ensuite en environnement local compatible Lambda la mémoire, la durée, la suspension durable et l’empreinte de la fiche finale soumise au Validator. La version examinée échoue déjà aux critères sur H01 et H07.
