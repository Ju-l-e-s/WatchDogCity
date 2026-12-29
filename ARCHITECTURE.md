# 🔭 Architecture Globale - WatchdogCity

Ce document décrit l'architecture de la plateforme de veille citoyenne et de transparence municipale **WatchdogCity** (opérant actuellement sous le nom *L'Observatoire de Bègles*).

---

## 1. Topologie Globale & Flux de Données (Event-Driven)

La plateforme repose sur un pipeline 100% serverless, asynchrone et guidé par les événements, géré par AWS CDK.

```text
EventBridge (tous les jours à 16 h UTC)
    └─► Orchestrator Lambda (Go, ARM64)
            ├─ Réconcilie les validations, publications et brouillons interrompus, même si la liste municipale est indisponible.
            ├─ Scrape le site de la mairie (délibérations + PDFs)
            ├─ Écrit/Met à jour le conseil dans DynamoDB (watchdog-councils)
            └─ Envoie les PDF manquants éligibles dans SQS (watchdog-pdf-queue)
                    └─► Worker Lambda (Go, ARM64)
                            ├─ Réserve le PDF dans DynamoDB avant tout appel Gemini.
                            ├─ Télécharge le PDF depuis le site municipal
                            ├─ Extrait les faits sourcés avec Gemini, contrôle et projette les données avec PDFium et Go.
                            ├─ Vérifie le candidat et le PDF complet avec Sol (contrat v3).
                            ├─ Écrit la fiche vérifiée et comptée, incrémente le compteur et libère sa réservation dans une transaction.
                            └─ Un rejet critique ou une réservation non résolue bloque l’approbation globale. Les autres fiches restent publiables après validation documentaire.

DynamoDB Streams (sur la table watchdog-deliberations)
    └─► Aggregator Lambda (Go, ARM64)
            ├─ Calcule et agrège les statistiques globales du conseil (climat, votes, thèmes)
            ├─ Écrit la synthèse globale du conseil dans DynamoDB
            └─ Passe le conseil complet à PENDING et invoque le Validator.

Validator Lambda (Go, ARM64) — Validation documentaire et éditoriale
    ├─ 1. Charge le conseil et toutes ses délibérations (Query paginée via GSI).
    ├─ 2. En validation globale, calcule les références statistiques sur les séances complètes approuvées.
    ├─ 3. Exécute les validations déterministes (D1-D11) et statistiques (S1-S9).
    ├─ Enregistre site_approval avec le manifeste et les empreintes des fiches approuvées, puis appelle le Publisher.
    │  Le mode quotidien site_only s’arrête ici, sans modifier qc_status ni appeler Gemini.
    ├─ 4a. Verdict = QUARANTINED (si anomalie HIGH) :
    │       ├─ Enregistre les anomalies dans qc_violations et passe qc_status à QUARANTINED.
    │       ├─ Émet Watchdog/QcQuarantined sans dimension. Le journal conserve CouncilID.
    │       └─ Conserve les fiches et suspend la newsletter.
    └─ 4b. Contrôles de séance favorables :
            ├─ Sélectionne les champs ColdDeliberation, dont le résumé et les impacts rédigés par le Worker.
            ├─ Invoque Gemini (gemini-3.8-flash, configurable) sur les faits structurés pour générer le contenu de la newsletter.
            ├─ Relit la newsletter avec Gemini 3.8 Flash, puis enregistre les paramètres validés et le statut APPROVED.
            └─ Invoque le Notifier de manière asynchrone.

Pour rééditer une newsletter d'un conseil déjà approuvé et encore non envoyé, l'événement manuel `{"council_id":"…","refresh_newsletter":true}` relance les contrôles QC et la génération Gemini depuis les délibérations stockées. Il remplace les paramètres et leur preuve seulement si le conseil reste `APPROVED`, sans verrou, réservation ni envoi. Il ne déclenche ni publication ni envoi. Le Notifier exige `fact_check_version` dans les paramètres validés, puis actualise le sujet, les paramètres et la liste du brouillon Brevo existant avant le nouvel essai. Un échec de cette actualisation bloque l'envoi.

Le Worker exige une revue favorable de la révision exacte avant d’enregistrer la fiche définitive. Il peut persister un seul lot de corrections sourcées et soumet alors le contenu entier à une nouvelle revue. Les candidats et rapports temporaires restent privés. Le Validator vérifie les identifiants source de chaque rubrique de newsletter, les montants, les votes et l'introduction, puis fait relire le texte final par Gemini à partir des champs contrôlés. Une erreur de contenu peut déclencher au plus deux réécritures guidées par les constats ; chaque nouvelle version repasse tous les contrôles. Une réponse absente, invalide ou défavorable suspend la newsletter sans retirer les fiches validées. Les anciens conseils n'ont pas automatiquement cette preuve de relecture PDF ; leur remise à niveau reste un chantier de backfill.

À chaque passage, l'Orchestrator compare les PDF des conseils déjà traités avec leur liste source enregistrée. Un changement confirmé de la liste retire l’approbation documentaire et nécessite une revalidation contrôlée. Un fichier révisé sous le même identifiant reste un cas à traiter. Les anciens conseils sans liste source restent à inventorier séparément.

Publisher Lambda (Go, ARM64)
    ├─ Exige site_approval.status = APPROVED, contrôle le manifeste et les empreintes de chaque fiche.
    ├─ Conserve le contrôle qc_status = APPROVED pour les archives sans approbation documentaire.
    ├─ Indique la couverture et omet les synthèses des séances partielles.
    ├─ Écrit data.json sur S3 puis confirme uniquement la version effectivement publiée ou retirée.
    └─ Règle le Cache-Control de data.json pour demander une revalidation après 60 secondes.

Notifier Lambda (Go, ARM64)
    ├─ Relit les paramètres validés du conseil APPROVED, puis crée le brouillon Brevo pour la liste de production.
    ├─ En mode manuel, crée une campagne distincte pour la liste test #3 et vérifie ses destinataires avant sendNow.
    │  Si BREVO_TEST_EMAIL est configuré, sendTest ajoute un aperçu individuel.
    ├─ Le mode draft_only prépare uniquement le brouillon de production.
    └─ Enregistre l’identifiant du brouillon et réconcilie newsletter_sent_at sur une sentDate confirmée par Brevo.

Commande d’administration release (locale, identité AWS dédiée)
    ├─ Examine le brouillon de production, ses destinataires et la version exacte du contenu.
    ├─ Après confirmation explicite, utilise les mêmes réservations DynamoDB et S3 que le Dispatcher.
    └─ Envoie ou programme le brouillon existant. Une réponse incertaine exige une réconciliation par ID.

EventBridge Scheduler toutes les six heures → NewsletterDispatcher (Go, ARM64)
    ├─ Lit les seules séances en attente et réconcilie les réservations indépendamment du mode.
    ├─ Compare deux observations du manifeste et des octets des PDF à 24 h d’intervalle minimum.
    ├─ Vérifie la révision publique des fiches et le HTML du brouillon avant toute réservation.
    ├─ Réserve la séance et la campagne dans DynamoDB puis dans le registre S3 privé.
    └─ Après réservation, seule l’exécution gagnante peut demander un envoi. AUTO est désactivé dans CDK.

BrevoCampaignWebhook Lambda (Go, ARM64) — créée si WEBHOOK_SECRET est configuré, avec Function URL publique protégée par ce jeton
    ├─ Reçoit les événements marketing email `delivered` de Brevo (camp_id).
    ├─ Retrouve le conseil APPROVED par newsletter_campaign_id et contrôle la campagne Brevo et sa liste de production.
    └─ Inscrit newsletter_sent_at conditionnellement, sans écraser un envoi déjà enregistré.

API Gateway (Endpoints publics d'interaction)
    ├─ POST /subscribe  ──► Subscribe Lambda (Go) ──► Enregistrement DynamoDB + Email confirmation Brevo
    ├─ GET  /confirm    ──► Confirmer Lambda (Go)  ──► Activation du contact dans la liste Brevo + redirection S3
    └─ POST /contact    ──► Contact Lambda (Go)    ──► Courriel Brevo à ADMIN_EMAIL
```

---

## 2. Exploitation

Voir les [conditions de diffusion et de reprise](docs/NEWSLETTER_DISPATCH.md).

Les fonctions Go utilisent ARM64 et les tables DynamoDB sont à la demande. Cloudflare et CloudFront servent le site statique. Les formulaires appellent directement API Gateway. La configuration AWS ne garantit aucun filtrage Turnstile ou WAF sur ces requêtes.

Voir le [guide de récupération](docs/technical_handover.md) pour les alarmes, les sauvegardes et la reprise quotidienne.

## 3. Règles de Validation Déterministes de la QC Gateway (Validator)

Une anomalie grave liée à une fiche empêche son approbation documentaire. Les contrôles de séance conditionnent les synthèses globales et la newsletter. Le refus factuel de la newsletter conserve les fiches déjà approuvées pour le site.

### 3.1 Règles Déterministes (ValidateDeterministic - HIGH = Quarantaine)

| Réf | Règle | Condition d'Échec / Comportement |
|---|---|---|
| **D1** | Validité des Enums | `topic_tag`, `budget_type` ou `climate_impact` non canoniques (inconnus de la configuration). |
| **D2** | Cohérence Budget/AUCUN | Si `budget_type` est "AUCUN" mais `budget_impact` > 0 (ou vice-versa). |
| **D3** | Signe du Budget | Un montant d'impact budgétaire global ou de sous-catégorie est négatif. |
| **D4** | Ventilation Budgétaire | Si la somme des montants ventilés diverge du total déclaré `budget_impact` au-delà de 1 EUR. |
| **D5** | Enums de Ventilation | Une catégorie dans la liste de ventilation du budget n'est pas canonique. |
| **D6** | Cohérence des Votes | `has_vote = false` mais des votes (pour/contre/abstention) sont déclarés > 0, OU `has_vote = true` mais les 3 compteurs sont vides (nil). |
| **D7** | Signe des Votes | N'importe quel compteur de vote est inférieur à 0. |
| **D8** | Texte Obligatoire | Le `title`, `summary` ou `decision` est vide ou ne contient que des espaces. |
| **D9** | Impacts Présents | Le champ `impacts` est vide, absent, ou contient la chaîne littérale `"null"` (doit être soit `"Néant"`, soit un texte valide). |
| **D10** | Balisage Fuité (WARN) | Le résumé ou le texte décisionnel contient du code HTML, des liens markdown, ou des appels à l'action promotionnels (`En savoir plus`, `Voir sur le site`, `→`). |
| **D11** | Réattribution de surface | Un impact présente la surface totale de terrains cédés comme une surface d'espaces paysagers alors que le résumé ne justifie pas cette attribution. |

« Néant » signale qu’aucun impact n’est renseigné et reste masqué. Une absence d’effet établie est une affirmation sourcée, rendue avec ses limites. Un champ invalide reste bloquant.

### 3.2 Règles Statistiques (ValidateStatistical - HIGH = Quarantaine)

S2 à S4 sont informatives, y compris pour la rédaction et la réactualisation de la newsletter. Le balisage détecté par D10 reste bloquant pour sa diffusion.

| Réf | Règle | Sévérité | Condition d'Échec |
|---|---|---|---|
| **S1** | Conseil Vide | **HIGH** | `processed_pdfs` > 0 mais aucune délibération n'a été insérée en base pour ce conseil. |
| **S2** | Impacts non renseignés | **WARN** | Plus de 65% des délibérations du conseil retournent un impact qualifié de `"Néant"`. |
| **S3** | Dérive du Néant | **WARN** | Le taux de `"Néant"` s'écarte de la moyenne historique avec un z-score > 3.0 (nécessite une base historique de ≥ 5 conseils approuvés). |
| **S4** | Effondrement des Catégories | **WARN** | Toutes les délibérations partagent exactement le même thème (`topic_tag`) pour un conseil de ≥ 4 délibérations. |
| **S5** | Aberration Budgétaire | **HIGH** | Une délibération unique affiche un impact > 500 000 000 EUR. |
| **S6** | Plausibilité des Votants | **HIGH** | La somme (Pour + Contre + Abstention) dépasse 60 votants (la mairie de Bègles comptant ~35-39 élus). |
| **S7** | Complétude des PDF traités | **HIGH** | `total_pdfs` est nul, `processed_pdfs` diffère de `total_pdfs`, ou le nombre de délibérations stockées diffère de `total_pdfs`. Ce contrôle ne vérifie pas que la liste des PDF source ne contient que des délibérations. |
| **S8** | Concordance avec la liste source | **HIGH** | Les identifiants PDF attendus, les URL et les lignes effectivement comptées doivent correspondre exactement. Les ordres du jour et les annexes budgétaires sont exclus de cette liste. |
| **S9** | Provenance du contrôle PDF | **HIGH** | Chaque délibération d'un nouveau conseil doit porter le modèle et la date du contrôle factuel du PDF. |

---

## 4. Sécurité et neutralité éditoriale

### 4.1 Sécurité AWS & IAM
Chaque fonction dispose d’un rôle IAM. GitHub Actions transmet les clés Gemini et Brevo au déploiement. Les fonctions concernées les lisent dans leurs variables d’environnement. Les exécutions automatiques utilisent leurs rôles AWS et restent indépendantes de la session SSO locale.

### 4.2 Champs transmis au modèle de rédaction
Le Validator construit une liste `ColdDeliberation` avant de générer la newsletter :
1. **PDF source exclu** : Le modèle de rédaction ne reçoit pas le PDF complet ni le détail textuel des désaccords.
2. **Champs sélectionnés** : Il reçoit le titre, la catégorie, le budget, les votes et les indicateurs calculés, mais aussi `Summary` et `Impacts`, deux champs textuels produits par le Worker. Le prompt utilise ces textes pour rédiger le contexte et l'impact citoyen.
3. **Limite de la garantie** : La sélection des champs et les règles déterministes de la QC Gateway réduisent certains risques, mais elles ne rendent pas les textes générés exempts d'inventions ou de biais. Les statistiques et calculs financiers restent calculés en Go.
