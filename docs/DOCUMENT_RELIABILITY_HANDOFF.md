# Reprise WatchDogCity

## Décision du 29 décembre 2026

Phase expérimentale close. La PR nº 24 reste en brouillon. Le contrat évalué est figé au commit `ad13bf9`. L’option C est écartée pour la production selon le critère d’abandon convenu. Le pilote isolé a admis D08 après correction et seconde revue. Il a retenu D10 pour des liens financiers invalides et s’est arrêté sur D01, où le schéma accepte une qualification d’autorisation que Go refuse. Neuf actes restent non traités. Le site isolé a rendu D08 et la newsletter est restée en dehors du pilote. Dépense API estimée de 0,07366 USD, réservations de 0,34238 USD, ressources supprimées. Les sections 59 et 60 contiennent les mesures et les verdicts. [Rapport](DOCUMENT_RELIABILITY_RESEARCH.md#60-verdict-du-pilote-décisionnel)

## Production avant le départ

- Site accessible. Le 16 novembre affiche 12/12 actes et le 14 décembre 22/27. La date affichée pour le prochain conseil est le 8 février à 18 h 30.
- Déclencheur quotidien actif à 16 h UTC, trois exécutions récentes visibles et alarme de disponibilité au vert. Alarmes newsletter et quarantaine au vert. Un abonnement confirmé par canal SNS. La réception des courriels d’alerte n’a pas été testée.
- **File d’échec PDF en alarme depuis le 15 décembre**, environ huit messages. La file principale est vide. En cas de nouvel échec pendant l’absence, examiner les journaux et la couverture publiée. Le comptage SQS ne permet pas d’attribuer les messages aux actes manquants.
- AUTO est désactivé sur le Dispatcher. Les marqueurs des campagnes 46 et 59 sont présents. Les lignes à 0/1 du CCAS et de l’Estey sont distinctes du conseil municipal.

## Éléments à reprendre à part

| Élément | Périmètre de reprise |
|---|---|
| Rejeu local et preuves | Réutiliser la vérification des empreintes, les jeux de régression et la mesure des consommations hors production. Garder les PDF et les réponses réelles hors Git. |
| Rendu public | Porter séparément les tests de distinction entre montants, plafonds et variations, entre compteurs absents et zéros, et entre motions et délibérations. Vérifier ces cas sur le format de production avant tout changement. |
| PDFium | Réutiliser les méthodes de localisation des citations, des votes et des tableaux dans les outils locaux. Évaluer séparément toute activation dans le Worker. |
| Protection de la newsletter | Récupérer les contre-épreuves de redélivrance et de preuve périmée sur le pipeline en service. Les nouvelles règles de validation et de réservation du contrat expérimental restent dans la PR. |

Repartir de `main` pour chaque reprise indépendante et vérifier le comportement existant avant de porter du code. Garder le contrat Gemini/Sol et ses corrections liées dans le brouillon. Aucun lot expérimental à relancer automatiquement.

## Archives privées

`~/Library/Application Support/WatchDogCity/document-reliability/` contient les originaux de novembre, les réponses, reçus, verdicts et rendus. Les 431 fichiers listés dans les 12 manifestes SHA-256 ont été vérifiés. Le dossier `2026-11-16-s59-20261228235930` contient les 67 preuves du dernier pilote, dont le nettoyage. La vérification porte sur la copie locale. La présence d’une sauvegarde hors de ce Mac reste à confirmer.
