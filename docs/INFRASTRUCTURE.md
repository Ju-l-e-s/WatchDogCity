# Infrastructure de Bègles

La pile `WatchdogStack` est définie dans [CDK](../cdk/watchdog_stack.py) en région `eu-west-3`. Le [bucket existant](../cdk/cities/begles.json) contient le site. Le déploiement GitHub Actions préserve `data.json`, écrit par le Publisher. Toute fusion dans `main` déclenche le déploiement et nécessite une autorisation préalable.

Cloudflare assure le DNS et présente le certificat public. CloudFront utilise un certificat ACM en `us-east-1` pour le domaine et son sous-domaine www. Conserver les CNAME de validation ACM et contrôler séparément le renouvellement du domaine auprès du registraire.

Les formulaires utilisent API Gateway et Brevo. Les clés et les adresses de réception restent dans les secrets GitHub Actions. Ne pas inscrire les adresses dans le contexte CDK versionné. Le webhook Brevo est facultatif et dépend de `WEBHOOK_SECRET`.

[Architecture](../ARCHITECTURE.md) · [Récupération](technical_handover.md)
