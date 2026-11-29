# Modèles Brevo

`brevo_template_active_7.html` est la copie versionnée du modèle de newsletter Brevo **#7**. `brevo_template_v2.html` et `brevo_template_v3.html` sont des versions historiques. Le CDK ne charge pas ces fichiers : il référence les modèles Brevo par identifiant. La configuration de Bègles pointe vers le modèle #7 (`cdk/cities/begles.json`), mais la variable d'environnement `BREVO_NEWSLETTER_TEMPLATE_ID` peut remplacer cet identifiant au déploiement.

Après toute correction d'un fichier HTML, vérifier le modèle réellement référencé par la Lambda Notifier, puis reporter la correction dans ce modèle sur Brevo. Brevo copie le HTML du modèle dans chaque campagne au moment de sa création : modifier le modèle ne met pas à jour les brouillons existants. Vérifier et corriger le HTML du brouillon avant son envoi. Prévisualiser le modèle avec des entrées dont `item.impact` est vide et avec des votes comportant seulement des abstentions avant de préparer une nouvelle campagne.

Le badge financier affiche `item.budget_label`, unité comprise. Le Notifier complète ce champ à la préparation à partir d'un montant numérique simple dans les paramètres archivés, sans les réécrire. Les anciens champs qui contiennent plusieurs montants ou une phrase n'alimentent pas le badge. Le modèle précédent continue de lire `item.budget` et d'ajouter le symbole €. Les nouveaux badges de variation apparaissent avec le modèle mis à jour. Le texte garde le détail de la décision, notamment le plafond, la période et la portée du montant.

Le commit `3cd305a` a été déployé le 29 novembre 2026. Le Notifier et le Validator ont été vérifiés avant la synchronisation de #7. Le modèle affiche un badge court sur une ligne et utilise le libellé « La décision ». La sélection des articles privilégie l'intérêt concret et les effets documentés pour les habitants. Les ajustements comptables peuvent rester en brève, sans seuil financier ni nombre fixe d'articles principaux. Le HTML actif #7 a été vérifié après sa mise à jour à 11 h 36 min 46 s UTC. Son SHA-256 est `547f1dbd1fd18c2c34a5eec09532d311a34ede2cda8b212d4f185dbfb26ca3fe`. [Déploiement GitHub Actions](https://github.com/Ju-l-e-s/WatchDogCity/actions/runs/46252105710)

## Suivi de novembre 2026

La campagne de production Brevo **#46** a utilisé le JSON mis à jour manuellement via Brevo pour le conseil du 16 novembre. Cette version comporte douze décisions et ne porte aucune validation v2. Dans D10, elle conserve la révision de 500 000 € pour l'école Prévert. Elle écarte le total des crédits de paiement, dont les chiffres avant et après diffèrent de l'ajustement imprimé dans le PDF.

Brevo déclare l'envoi du 24 novembre 2026 à 15 h 38 min 03 s, heure de Paris. Le rapport détaillé de la liste #2 confirme 23 emails expédiés et 23 livrés. La requête sans filtre renvoyait zéro dans les compteurs globaux. `reconcile_only` a inscrit `2026-11-24T14:38:03Z` dans `newsletter_sent_at`. Les paramètres archivés par le Validator sont restés intacts. La date enregistrée est celle déclarée par Brevo. Les statistiques détaillées établissent séparément la livraison. [Rapport de campagne Brevo](https://developers.brevo.com/reference/get-email-campaign)

| Archive | SHA-256 |
| --- | --- |
| [JSON envoyé manuellement, campagne #46](../archive/newsletter_2026-11-16_brevo46_manuel.json) | `ad781fc5c4dca0ff9cb418f333bc85adc203ac584a3bf61f0336641bc4fecc3d` |
| [Provenance manuelle et suivi Brevo](../archive/newsletter_2026-11-16_brevo46_provenance.json) | `be8fe24305865b5e5f6c746e4feb4a72ef5ac886276f819d7f46f7f3d6b0e6eb` |
| [Ancienne version validée, `fact_check_version: 1`](../archive/newsletter_2026-11-16_validator_archive_v1.json) | `3355292290f571256ce7f0ac5d49aac7a8b0e0d13bb35ae7bd515cdb4dcd109d` |
