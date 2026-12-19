# Diffusion contrôlée

Le dépôt conserve le consentement explicite et distinct par campagne de production, y compris pour une programmation. La pile fixe `NEWSLETTER_AUTO_ENABLED=false`. Tout changement de cette règle, déploiement, essai réel ou modification AWS/Brevo nécessite une autorisation distincte.

## Architecture

Le Notifier et le Dispatcher ont deux rôles IAM et deux points d’entrée Lambda distincts dans le même binaire. Le rôle du processus vient de la configuration de la Lambda. L’événement du Scheduler ne contient aucun paramètre de diffusion. La commande locale `release` partage le parcours de réservation et garde la confirmation liée à la campagne, à son contenu et à l’action demandée.

L’Orchestrator inscrit uniquement les nouvelles séances municipales de date fiable, lors d’une création conditionnelle. Sa reprise quotidienne alimente `metadata#newsletter-queue.pending_ids` dans le scan existant. Une réservation y inscrit aussi la séance dans la même transaction, y compris pour une diffusion manuelle. Le Dispatcher lit cet ensemble toutes les six heures. Un incident sur une lettre n’empêche pas de traiter les autres. Le Publisher conserve ses reprises propres. Une panne Brevo ou un blocage de diffusion ne retire aucune fiche.

## Politique et modes

Le bucket privé identifié par la sortie CDK `NewsletterLedgerBucket` héberge `control/policy.json`. Les fonctions ne peuvent pas le modifier. Exemple documentaire avec identifiants fictifs, inutilisable en production.

```json
{
  "mode": "MANUAL",
  "production_list_id": 2,
  "table_ids": ["id-conseils", "id-deliberations", "id-autorisations"]
}
```

Les valeurs sont les trois `TableId` physiques retournés par DescribeTable dans cet ordre. Chaque lecture doit retrouver les trois identités. L’absence de l’objet conserve la préparation manuelle. Toute réservation exige une politique explicite versionnée. En cas d’erreur d’accès ou de configuration, la diffusion est suspendue. La réconciliation des campagnes réservées continue sans lire la politique.

- **MANUAL** conserve les tests et les aperçus habituels. La [commande locale](GEMINI_MIGRATION_BREVO_RELEASE.md#commande-de-diffusion-brevo) exige une identité dédiée, une clé d’administration locale et la confirmation de la campagne.
- **SHADOW** simule uniquement la décision locale, sans mutation Brevo ni consommation des registres de diffusion. Les observations et le résultat sont enregistrés en DynamoDB. Ce mode ne certifie pas le comportement de Brevo.
- **AUTO** prépare le brouillon sans aperçu systématique. Le Dispatcher exige aussi l’interrupteur de déploiement, désactivé dans cette version. Il ne programme aucune campagne future.

SHADOW et AUTO exigent `authorization_id`, `valid_from` et `valid_until` (horodatages RFC 3339, fin exclusive). L’instant d’activation effectif est au plus tôt la date de modification S3. La séance doit commencer, à minuit en Europe/Paris, dans la période autorisée. Chaque nouvelle version S3 invalide les anciennes candidatures, même si le contenu est identique. Le premier terme entre dix jours calendaires après la séance, sept jours après la découverte et la fin d’autorisation clôt la fenêtre automatique. Un changement de mode ne rappelle pas un ordre déjà transmis.

## Contrôles et limite des garanties

Le Validator conserve son analyse. Il lie l’identité, la date, la révision documentaire et les paramètres exacts par une empreinte. Les deux parcours de diffusion exigent la date de première découverte, APPROVED, complétude v3, validation factuelle v2, calcul de référence disponible, absence de constat QC et de blocage. Les archives, pilotes et anciens brouillons sans preuves restent inéligibles. Une correction de date ou un manifeste ambigu requiert une investigation.

Les contrôles automatiques comparent à au moins 24 h d’intervalle la même révision, la liste municipale et les SHA-256 des fichiers téléchargés aux preuves existantes. La dernière vérification est commune avec la commande manuelle. Chaque PDF doit correspondre au manifeste approuvé, y compris les motions sans numéro D. Les numéros reconnus doivent être uniques et compris entre 1 et le nombre de PDF. Les URL hors du domaine municipal, redirections, liens dupliqués ou réparés restent bloqués. Comme le Worker, le contrôle accepte au plus 50 Mio par PDF et cherche la signature dans les 128 premiers octets. L’empreinte couvre tous les octets. Une modification bloque la lettre sans déclencher de nouvelle analyse. Le système ne peut pas identifier une décision encore absente de toutes les sources consultées.

Avant réservation, vérifier la disponibilité publique de l’accueil, du script et de `data.json`, la révision du Publisher, le statut complet et la correspondance des identifiants. Le Dispatcher ne contrôle pas le rendu JavaScript dans un navigateur. Une indisponibilité ultérieure reste possible.

Le Notifier rend le modèle Go dérivé du modèle #7 avec échappement HTML. Seul le jeton de désabonnement Brevo reste dynamique. Un brouillon v2 ne dépend plus des paramètres distants du modèle #7. Le parcours de diffusion relit le HTML, le sujet, l’expéditeur, la liste #2 seule et le statut du brouillon avant puis après réservation. Il rejette une modification, une programmation existante ou une variante A/B. Le HTML doit correspondre octet pour octet au rendu validé ou à sa version Brevo reconstruite localement. Cette seconde version retire le saut de ligne final, remplace `sms:?&body=` par `sms:?body=` et ajoute les paramètres UTM attendus aux seuls liens SMS et site, selon le nom prévu et le numéro de campagne. La confirmation reste liée au HTML brut reçu. Toute autre transformation bloque la diffusion. Seuls un essai isolé et l’examen du message reçu permettront de vérifier les transformations ultérieures du fournisseur.

## Incidents et restauration

1. Avant réservation, les erreurs temporaires du site ou des sources permettent une reprise. Un brouillon de création incertaine se recherche par son nom unique. Ne jamais en créer un second pour contourner cette vérification.
2. La transaction réserve définitivement `metadata#newsletter#begles#AAAA-MM-JJ` et le numéro de campagne, contrôle l’approbation et inscrit `RESERVED`. Le gagnant doit ensuite obtenir deux succès de création conditionnelle S3 sous `sessions/begles/` et `campaigns/`. Toute réponse incertaine arrête cette tentative. Les marqueurs ne contiennent ni destinataire ni texte de la lettre.
3. Une interruption après réservation peut faire manquer la lettre. Les reprises consultent seulement la campagne enregistrée. `ACCEPTED` signale une demande acceptée. Seuls `sent` et une date valide confirment l’envoi. Le webhook et la reprise périodique convergent vers `SENT`. Les livraisons individuelles restent distinctes.
4. Si `UNCERTAIN`, `BLOCKED` ou `EXPIRED`, consulter les journaux et la campagne par ID. Les alertes réutilisent le sujet opérationnel et la DLQ du Notifier. Un échec de confirmation de notification SNS peut répéter l’alerte. L’Orchestrator surveille aussi le dernier passage du Dispatcher.
5. Conserver le bucket privé versionné sans règle d’expiration, y compris en cas de reconstruction de la pile. Ne jamais effacer les marqueurs ni réutiliser un registre vide. Après restauration DynamoDB, les identités physiques doivent être vérifiées et toutes les campagnes rapprochées avant toute nouvelle période. Même un retour en arrière simultané des deux registres DynamoDB ne supprime pas les réservations S3.

Une intervention privilégiée hors application, une modification de dernière seconde dans Brevo ou une défaillance interne du fournisseur restent hors de la garantie d’une tentative unique.

## Avant toute mise en service

Exécuter `make test` et `make build`. Les scénarios historiques emploient des dates et compteurs publics, des données synthétiques et l’instantané existant de juin. Les tests simulent les services, les pannes et l’horloge. Vérifier ensuite, uniquement après autorisation, les conditions IAM et transactions sur des ressources isolées, la restauration, les notifications, le HTML retourné et reçu sur une liste de test strictement isolée et les coûts. En l’absence de séance, compléter SHADOW par le scénario local `TestFebruary2027`. N’autoriser aucune diffusion automatique tant que les contrôles d’intégration et la règle de consentement restent en suspens.

### Protocole minimal d’intégration, sur autorisation distincte

1. Utiliser un compte AWS de test sans accès croisé et un compte Brevo indépendant, avec clés et expéditeur dédiés. Vérifier les identités des comptes, les ressources et tous les contacts avant toute mutation. Le seul contact autorisé est une boîte jetable contrôlée. Aucune synchronisation, automatisation ou connexion à la production. En cas de doute, arrêter. Garder AUTO désactivé.
2. **AWS seul.** Utiliser les trois tables et le registre S3 de test avec les droits prévus, une séance synthétique et un transport HTTP simulé pour Brevo, le site et les PDF. En MANUAL, vérifier que l’absence de politique ou un site incomplet empêche la réservation. Lancer deux confirmations concurrentes puis simuler une réponse perdue. Exiger une transaction gagnante, deux marqueurs, une seule requête de diffusion simulée et uniquement des lectures Brevo à la reprise. Vérifier le refus d’écrasement et de suppression des marqueurs. Restaurer les tables avant réservation, vérifier le blocage par TableId puis, après réassociation dans le bac à sable, par les marqueurs S3.
3. **Brevo isolé.** Créer un brouillon avec le HTML v2 figé de la séance synthétique. Vérifier par relecture la correspondance du HTML, le sujet, l’expéditeur, la liste unique et son seul contact. Modifier un caractère et vérifier le refus avant réservation, puis rétablir le HTML. Si la liste isolée ne porte pas le numéro 2, conserver la diffusion applicative simulée et tester le HTML directement dans le compte isolé. Ne jamais lever le contrôle de liste ni utiliser le compte de production.
4. **Après autorisation explicite de l’essai réel**, diffuser une seule campagne dans ce compte vers la boîte contrôlée. Un aperçu seul ne valide pas le désabonnement. Comparer le message reçu au HTML validé (texte, montants, accents, liens et affichage mobile), ouvrir le lien de désabonnement et vérifier l’exclusion marketing du contact dans Brevo sans second envoi. Consigner uniquement les résultats et empreintes, sans adresse, clé ni lien personnel. Tout écart inexpliqué bloque l’activation.
