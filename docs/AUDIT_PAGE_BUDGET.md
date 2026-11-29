# Rapport d'Audit : Page Budget de l'Observatoire Citoyen de Bègles

**Date de l'audit** : 3 octobre 2026\
**Cible analysée** : Page Budget du site ([`frontend/app.js`](../frontend/app.js), [`frontend/index.html`](../frontend/index.html), [`frontend/generate_static.py`](../frontend/generate_static.py)) et données de production ([`data.json`](https://www.lobservatoiredebegles.fr/data.json))\
**Objectif** : Évaluer la fidélité, l'exactitude comptable (*accuracy*) et la clarté pédagogique des données budgétaires présentées aux citoyens.

---

## 1. Synthèse Exécutive

La page Budget présente des fondations saines, notamment le refus d'additionner aveuglément les délibérations votées en cours d'année au budget primitif (évitant un double-comptage direct). Cependant, **l'audit met en évidence 4 incohérences d'exactitude majeures** et **3 faiblesses techniques/UX** susceptibles de désorienter les citoyens, les élus ou la presse locale.

### Matrice d'Évaluation

| Composant / Métrique | Statut | Constat synthétique |
| :--- | :---: | :--- |
| **Montant du Budget Primitif** | ⚠️ Incohérence apparente | Le site annonce **55 394 353 €**, tandis que la délibération officielle votée s'équilibre à **68 479 533 €** (~13,1 M€ d'écart non explicité). |
| **Ventilation Thématique** | ⚠️ Anomalie de libellé | Une catégorie **« Budget »** (1,86 M€, 3,4%) apparaît dans le ruban : il s'agit du remboursement du capital de la dette. |
| **Page Statique SEO (`/budget/`)** | ❌ Absence critique | Le Budget Primitif (55 M€) est **totalement absent** de la page statique générée par `generate_static.py`. |
| **Typologie des flux (Dépense/Recette)** | ⚠️ Incomplet | 13 délibérations financières sur 46 n'ont pas de `budget_type` (affichées en "Montant mentionné" neutre). |
| **Ajustements comptables (colonne droite)** | ⚠️ Manque de contexte | Présente 7,0 M€ (CFU) et 13,7 M€ (résultats) sans préciser qu'il s'agit d'excédents ou d'écritures de bilan, sans vue détaillée. |
| **Gestion multi-exercices** | ⚠️ Fragile | Aucun sélecteur d'année : le vote du budget 2027 écrasera automatiquement celui de 2026. |
| **Routage et Partage d'URL** | ⚠️ Manquant | Pas d'ancre `#budget` : actualiser la page (F5) ou partager le lien renvoie sur la Timeline. |

---

## 2. Analyse Détaillée des Écarts et Anomalies

### 2.1. L'Écart sur le Budget Primitif : 55,4 M€ affichés vs 68,5 M€ votés

#### Constat
* En haut du dashboard, le site affiche en grand format :
  > **Dépenses prévues au budget primitif 2026 : 55 394 353 €**
* Dans le texte de la délibération officielle ([`D04-2025_103-Maquette-Budget-2026.pdf`](https://www.mairie-begles.fr/app/uploads/2025/12/D04-2025_103-Maquette-Budget-2026.pdf)) et dans la synthèse générée par l'IA :
  > *« Le conseil municipal a adopté le budget primitif pour l'année 2026, qui s'équilibre à 68,48 millions d'euros. [...] Le budget primitif pour l'exercice 2026, s'équilibrant à 68 479 532,99 €, a été voté et approuvé par le conseil municipal. »*

#### Explication financière et comptable (Norme M57)
L'écart est de **13 085 180 €**.
* La somme de **55 394 353 €** calculée par le site correspond à la somme des 19 lignes de ventilation extraites :
  * Dépenses réelles de fonctionnement : **34 123 454 €**
  * Dépenses réelles d'investissement : **19 409 999 €**
  * Remboursement du capital de la dette : **1 860 900 €**
* La différence de **13 085 180 €** correspond aux **opérations d'ordre budgétaires** (mouvements comptables internes sans décaissement bancaire, tels que les amortissements et le virement de la section de fonctionnement vers la section d'investissement qui constitue l'autofinancement des projets).

#### Risque d'accuracy
Un citoyen comparant le site avec la presse ou les procès-verbaux municipaux remarquera immédiatement un « trou » de 13 millions d'euros. Le site ne précisant nulle part cette distinction entre *dépenses réelles d'intervention/services* et *budget comptable équilibré total*, cela nuit à la crédibilité du chiffre.

---

### 2.2. La Catégorie Fantôme « Budget » dans le Ruban Thématique

Dans [`frontend/app.js`](../frontend/app.js) (`getBudgetData`), les éléments du budget primitif sont agrégés par `item.topic_tag` :
```javascript
const theme = item.topic_tag || 'Administration';
categories[theme] = (categories[theme] || 0) + item.amount;
```

La 19ᵉ ligne de ventilation extraite par le Worker est :
```json
{
  "amount": 1860900,
  "label": "Remboursement du capital de la dette",
  "topic_tag": "Budget"
}
```

#### Conséquence visuelle
La répartition thématique affiche :
1. Éducation : 18 671 119 € (33.7%)
2. Culture : 14 403 212 € (26.0%)
3. Administration : 12 122 737 € (21.9%)
4. Social : 5 261 785 € (9.5%)
5. **Budget : 1 860 900 € (3.4%)**
6. Urbanisme : 1 652 040 € (3.0%)
7. Environnement : 709 310 € (1.3%)
8. Sécurité : 671 650 € (1.2%)
9. Mobilité : 41 600 € (0.1%)

Afficher une catégorie nommée « Budget » à l'intérieur d'un diagramme de budget municipal n'a aucun sens pour le lecteur. Il s'agit en réalité de la charge de **remboursement de la dette**.

---

### 2.3. Absence Totale du Budget Primitif sur la Page Statique SEO (`/budget/`)

Dans [`frontend/generate_static.py`](../frontend/generate_static.py#L347-L348) :
```python
budget_dels = sorted([d for d in all_deliberations if (d.get('budget_impact') or 0) > 0],
                     key=lambda x: x.get('budget_impact', 0), reverse=True)
```

Dans le schéma de données de `data.json`, la délibération du Budget Primitif (`D04-2025_103-Maquette-Budget-2026.pdf`) a :
* `budget_impact: 0`
* `budget_breakdown: [19 items]` (somme = 55 394 353 €)

#### Conséquence
Le filtre `(d.get('budget_impact') or 0) > 0` est faux pour le budget primitif.\
**Sur la page HTML statique `/budget/index.html` (accessible sans JS et indexée par Google), le vote du Budget Primitif 2026 n'apparaît tout simplement pas.**

---

### 2.4. Délibérations Historiques sans `budget_type` (13 délibérations)

Sur les 46 délibérations financières présentes dans le `data.json` de production :
* 22 ont `budget_type: "DÉPENSE"`
* 11 ont `budget_type: "RECETTE"`
* **13 ont `budget_type: null` (ou vide)**

Ces 13 délibérations correspondent aux conseils du 18 décembre 2025 et du 26 février 2026, analysés avant l'implémentation du typage strict par le Worker.

Parmi ces délibérations :
* `D08-2025_107.pdf` : Convention de valorisation des CEE (réseau de chaleur urbain) — **2 057 000 €**
* `D05-2025_104.pdf` : Subventions aux associations — **2 028 913 €** (Dépense)
* `D06-2025_105.pdf` : Subvention au CCAS — **1 490 000 €** (Dépense)
* `D16-2026_016.pdf` : Cession du local Victor Hugo — **63 000 €** (Recette)

Sur le frontend, ces délibérations reçoivent un badge par défaut grisâtre :\
`💰 Montant mentionné : 2 057 000 €`\
Le citoyen ne peut pas savoir au premier coup d'œil si la ville encaisse ou dépense ces sommes.

---

### 2.5. Ajustements Comptables en Colonne Droite : Manque de Contexte

Le script [`frontend/app.js`](../frontend/app.js#L141-L170) isole à droite les délibérations contenant des mots-clés (`CFU`, `AFFECTATION DES RÉSULTATS`, `AP/CP`, `SUPPLÉMENTAIRE`, etc.).

#### Éléments affichés en production :
1. *Mise à jour des budgets pluriannuels (AP/CP)* : **14 266 499 €**
2. *Affectation des résultats financiers de l'année 2025* : **13 660 775 €**
3. *Adoption du budget supplémentaire 2026* : **10 547 053 €**
4. *Adoption du bilan financier unique (CFU) pour l'exercice 2025* : **7 034 925 €**
5. *Mutualisation - Révision niveaux de service 2025* : **196 716 €**

#### Limites constatées :
* **Confusion sur le CFU** : Le montant affiché de 7 034 925 € est en réalité le **résultat excédentaire global de clôture 2025**, et non une dépense engagée.
* **Absence de détail accordéon** : Contrairement à la colonne principale, ces cartes affichent uniquement le titre et le montant brut avec un lien PDF. Il est impossible de déplier le résumé ou l'analyse IA sans quitter la page vers le document PDF officiel.

---

### 2.6. Risque de Perception de Double-Comptage sur les Subventions

Dans la liste « Autres décisions financières » :
* Le 18/12/2025 : vote des subventions aux associations (**2,03 M€**) et au CCAS (**1,49 M€**).
* Le 22/06/2026 : ajustement de la subvention au CCAS (**1,44 M€**).

Ces montants sont votés par délibération individuelle mais **font déjà partie intégrante de l'enveloppe globale de 55,4 M€ du Budget Primitif**.\
Bien qu'un avertissement textuel précise :
> *« Ces délibérations mentionnent des dépenses, des recettes ou d'autres montants. Ils ne sont pas additionnés au budget primitif : une même somme peut figurer dans plusieurs décisions. »*

Cette disposition reste cognitivement ambiguë : un lecteur rapide peut additionner mentalement 55,4 M€ + 2,0 M€ + 1,5 M€ + 1,4 M€ et surévaluer les dépenses de la ville de plusieurs millions d'euros.

---

### 2.7. Architecture Multi-Années et Routage SPA

1. **Écrasement futur du Budget Primitif** :
   ```javascript
   if (breakdown?.length && titleUpper.includes("VOTE") && titleUpper.includes("BUDGET PRIMITIF") && c.date > primitifDate)
   ```
   Dès que le conseil municipal votera le budget 2027 en décembre 2026, la variable prendra la date de 2027 et **le budget 2026 sera complètement effacé du tableau de bord**. Il n'y a pas d'historique ni de sélecteur d'exercice.
2. **Absence d'URL dédiée (`#budget`)** :
   Le passage à la vue budget via `toggleView('budget')` ne modifie ni `window.location.hash`, ni l'historique de navigation (`pushState`). Un rechargement de page ou un partage de lien ramène systématiquement l'internaute sur la Timeline d'actualités.
3. **Désynchronisation des données locales vs production** :
   Le fichier local `frontend/data.json` du dépôt est figé au 14 avril 2026 (83 délibérations, 13 financières), tandis que la production CloudFront compte 171 délibérations (46 financières). Tout développement local se fait sur un jeu de données incomplet.

---

## 3. Plan d'Action Recommandé

### Priorité 1 : Exactitude et Clarté (Code Frontend)
1. **Clarifier l'en-tête du Budget Primitif** ([`frontend/app.js`](../frontend/app.js)) :
   * Indiquer clairement : **55 394 353 € de dépenses réelles directes**.
   * Ajouter une sous-mention pédagogique : *« Budget voté à l'équilibre à 68,5 M€ (dont 13,1 M€ d'opérations d'ordre comptables internes et d'épargne finançant les investissements). »*
2. **Renommer la catégorie "Budget"** ([`frontend/app.js`](../frontend/app.js)) :
   * Remplacer l'intitulé `"Budget"` par `"Dette / Finances"` ou `"Remboursement de la dette"` dans l'affichage du ruban et de la grille.
3. **Corriger la génération de la page statique** ([`frontend/generate_static.py`](../frontend/generate_static.py)) :
   * Modifier la condition de sélection pour inclure les délibérations dont la ventilation est non vide :\
     `if (d.get('budget_impact') or 0) > 0 or len(d.get('budget_breakdown') or []) > 0`\
   * Pour le budget primitif, utiliser la somme de `budget_breakdown` comme montant financier d'affichage.

### Priorité 2 : Navigation et Données Historiques
4. **Supporter l'ancre `#budget`** ([`frontend/app.js`](../frontend/app.js)) :
   * Dans `init()`, vérifier si `window.location.hash === '#budget'` et activer la vue Budget automatiquement.
   * Dans `toggleView(viewName)`, mettre à jour l'URL avec `history.replaceState(null, '', viewName === 'budget' ? '#budget' : '#')`.
5. **Backfill des 13 délibérations sans `budget_type`** :
   * Attribuer via un script de correction (sur le modèle de [`scripts/corrections/apply_2026_09_28.py`](../scripts/corrections/apply_2026_09_28.py)) le bon type (`DÉPENSE` ou `RECETTE`) aux délibérations des séances du 18/12/2025 et du 26/02/2026.
6. **Amélioration de la colonne d'ajustements** :
   * Préciser la nature du montant pour le CFU (Excédent de l'exercice précédent).
   * Permettre l'ouverture de l'accordéon descriptif comme sur les autres cartes.
