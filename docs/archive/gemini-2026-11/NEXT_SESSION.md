# Prochaine session — newsletter Brevo

Au 29 septembre 2026, le [déploiement GitHub Actions](https://github.com/Ju-l-e-s/WatchDogCity/actions/runs/36581224436) du commit `5543743` avait réussi. La note signalait alors que `AUTO_SEND_ENABLED` et `BREVO_TEST_EMAIL` étaient absents de la configuration GitHub. Vérifier le déploiement et le mode en vigueur avant une invocation réelle.

Contrôles consignés à cette date, dont l'état reste à confirmer :

1. Sur un conseil `APPROVED`, vérifier le brouillon de production #2 et la campagne de test distincte vers la liste #3 selon la [procédure manuelle](../../../README.md#validation-manuelle-de-la-newsletter). Relire le sujet, les chiffres, les votes et les liens.
2. Garder la campagne de production en brouillon jusqu'à la réponse affirmative à une demande de confirmation explicite dans un message distinct. Après un envoi autorisé, vérifier `newsletter_campaign_id` et `newsletter_sent_at`. Le README décrit la réconciliation et le [webhook facultatif](../../../README.md#webhook-brevo-pour-lenvoi-manuel).
