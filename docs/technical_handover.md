# Récupération de WatchDogCity

Commencer en lecture seule dans la région Paris (`eu-west-3`). Si la session a expiré, utiliser `aws sso login --profile watchdog-admin`. Consulter le tableau de bord `Watchdog-Begles-Health`, les alarmes CloudWatch et les journaux des fonctions concernées. Obtenir une autorisation avant toute action en production.

## Vérifier les notifications après déploiement

1. Confirmer les deux invitations SNS reçues à l’adresse `OPS_EMAIL`. Vérifier un abonnement confirmé par sujet dans SNS.
2. Après autorisation, publier un message de contrôle distinct sur chaque sujet. Vérifier les deux codes dans la boîte de réception et la métrique `NumberOfNotificationsDelivered`. Une alarme déjà active ne renvoie pas automatiquement son ancienne notification.
3. Vérifier les trois notifications du budget dans AWS Budgets. Elles vont directement à la même adresse. Un test SNS ne prouve pas leur réception. Le formulaire de contact utilise séparément `ADMIN_EMAIL` via Brevo.

## Réagir à un incident

| Signal | Vérification puis reprise |
| --- | --- |
| Orchestrator sans succès | Contrôler la règle EventBridge quotidienne à 16 h UTC, les erreurs, les limitations et les derniers journaux. L’alarme examine 48 heures entières. La métrique Lambda `Errors` vaut zéro en cas de succès. Le minimum horaire retient ce zéro même en présence d’échecs. Les heures sans point comptent comme des échecs. Une réussite manuelle interrompt également la série. Elle ne garantit pas la disponibilité de la mairie. Après résolution, attendre le prochain passage ou autoriser une invocation normale qui peut consommer des tokens. |
| File de rejet PDF ou Notifier | Comparer le nombre de messages, leur âge et les erreurs du Worker ou du Notifier. Une alarme active ne signale pas chaque nouvel ajout. Ne pas purger ni rejouer en masse. Pour Brevo, rechercher d’abord la campagne existante pour éviter un doublon. |
| Quarantaine | Retrouver le conseil dans les journaux du Validator avec `CouncilID`, puis lire `qc_violations`. Vérifier séparément `site_approval`. La quarantaine de la newsletter laisse les fiches approuvées disponibles. Ne pas forcer `APPROVED` et conserver les compteurs. |
| Site incomplet ou ancien | Comparer le manifeste, les empreintes des fiches, `site_publish_pending`, l’écriture S3 et le fichier public. La réconciliation quotidienne reprend une publication interrompue. Pour une reprise documentaire autorisée, invoquer uniquement le Validator avec `{"council_id":"<URL exacte>","site_only":true}`. Aucun appel Gemini dans ce mode. Un manifeste modifié impose une revalidation contrôlée. |
| Dépenses inhabituelles | Dans Cost Explorer, isoler le service en hausse. Vérifier séparément les dépenses et limites du projet Gemini dans AI Studio. Contrôler les tentatives avant toute relance. |

## Récupérer les données

- **DynamoDB**. Les tables des conseils, délibérations et abonnés disposent de 35 jours de restauration à un instant donné. Restaurer dans des tables distinctes, à un instant cohérent pour les conseils et fiches. Comparer les identifiants, preuves, compteurs et états de diffusion avant toute reprise ciblée. La table des autorisations de diffusion est hors de cette protection. Ne jamais réactiver une autorisation consommée.
- **Registre privé de diffusion**. Conserver le bucket et les marqueurs indépendamment des sauvegardes DynamoDB. Après restauration, les identifiants physiques changent. Revenir à MANUAL et réconcilier les campagnes par ID avant toute nouvelle autorisation. Voir le [guide du Dispatcher](NEWSLETTER_DISPATCH.md).
- **S3 du site**. Les versions précédentes sont soumises à une expiration après 30 jours. Comparer une version saine de `data.json` aux approbations actuelles avant toute restauration. Privilégier une reconstruction par le Publisher depuis DynamoDB. Le JSON public ne permet pas de restaurer les preuves privées.
- **Newsletter**. Réconcilier la campagne avec Brevo avant de relancer un brouillon. Tout envoi de production exige un consentement explicite distinct. Voir les [modes de newsletter](../README.md#tester-la-newsletter-reçue).
