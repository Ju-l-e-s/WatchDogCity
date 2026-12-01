# Fidélité des générations Gemini

## Contrat des nouvelles analyses

Le Worker conserve les champs historiques et ajoute `source_facts` version 2. Les faits critiques portent un identifiant, une catégorie, un stade et une référence au PDF par page physique et passage. Le repère de ligne et de colonne permet de retrouver une cellule de tableau. Le Worker calcule le SHA-256 du fichier original et lie la revue au SHA-256 des champs transmis au vérificateur.

Les montants structurés sont exprimés en centimes signés. La catégorie, le rôle du montant, le dénominateur et la période restent distincts. Une somme n'est contrôlée que si le candidat désigne une partition complète et homogène. Un total imprimé et ses composantes peuvent coexister. Le champ historique `budget_impact` conserve son usage en euros entiers et sa valeur 0 garde le sens de « pas de montant principal adapté à cet affichage ».

Pour les nouvelles extractions, le Worker reconstruit `budget_note` à partir du fait financier principal unique compatible avec le montant historique. Il conserve l'exactitude en centimes, le plafond, le stade, la période et la base lorsqu'ils sont renseignés. Les conditions, totaux et composantes gardent leurs faits et preuves propres. Un montant principal non rattachable à un fait unique demande une revue. Le Worker normalise le niveau de diffusion d'un vote cohérent avec abstentions ou voix contre et celui d'une décision principale unique. Les désaccords de compteurs restent des erreurs.

| Niveau du fait | Destination minimale |
|---|---|
| `EXTRACTION` | Faits structurés conservés pour le contrôle |
| `SITE` | Fiche de la délibération et lien vers la page source |
| `ARTICLE` | Fiche et article principal de la newsletter |
| `BRIEF` | Fiche, article principal et brève |

Le statut `STRUCTURAL` atteste la présence d'une preuve bien formée. `MODEL_REVIEWED` signifie que le vérificateur a déclaré avoir contrôlé le fait et sa preuve dans le PDF. La confirmation ne constitue pas une validation humaine. Go vérifie notamment les identifiants, les pages positives, la correspondance des preuves rapportées, les votes et les sommes comparables. Le nombre réel de pages et le contenu de la citation ne sont pas validés par un parseur PDF dans le Worker. Les quatre fichiers du pilote et leurs annotations contrôlées humainement sont identifiés séparément.

Le vérificateur renvoie les champs examinés, une entrée de couverture par fait extrait et des constats distincts de contradiction, d'affirmation non étayée, d'omission essentielle et d'ambiguïté documentaire. Il doit rendre un résultat et des passages source pour les affirmations financières ciblées. Les indices lexicaux sélectionnent un champ à revoir. Ils ne décident pas de son exactitude. Un encaissement exige une preuve du transfert pour le financement concerné. Une preuve insuffisante laisse la réalisation du transfert indéterminée.

Un passage ciblé supplémentaire au plus peut être exécuté après un rapport global exploitable. Pour une omission signalée, ce passage reçoit le PDF et les numéros de page, sans le candidat ni l'affirmation manquante. Go demande qu'un extrait indépendant concorde avant de retenir l'omission. Des extraits divergents demandent une revue. Pour les autres incertitudes, le passage porte sur les champs financiers restés sans réponse probante et les faits explicitement marqués comme payés ou reçus. Ce mécanisme peut confirmer une omission signalée et demeure dépendant de la capacité du premier passage à la repérer.

Une divergence confirmée et exposée est recevable. Lorsqu'un fait critique reste indéterminé, le Worker signale `source_review`. L'analyse suit le circuit existant de reprises SQS et de DLQ. Une réponse `MAX_TOKENS` est une erreur technique et rend le rapport entier inutilisable. Pour une reprise manuelle, relire la page indiquée et vérifier si un erratum ou un document plus lisible permet de lever l'incertitude.

Le Publisher ajoute facultativement `essential_facts` et `source_pdf_sha256` aux données publiques. Les fiches historiques gardent leurs champs existants. Les nouvelles fiches exposent les faits publiables et leurs liens vers la page du PDF. Si le PDF à la même URL est remplacé, l'empreinte permet d'identifier la différence mais le lien public pointe toujours vers le fichier servi par la mairie.

La newsletter exige le passage du Validator et l'approbation existante. La rédaction traite la portée citoyenne séparément du montant. Les voix contre, les abstentions et les désaccords expressément documentés restent distincts. Les faits indispensables sont conservés dans les champs éditoriaux déjà lus par le modèle Brevo, y compris dans les brèves. Le contrôle examine les paramètres finaux et associe chaque article à son identifiant source. Les nouvelles lettres portent `fact_check_version=2`. Les lettres historiques restent lisibles et les protections de création, programmation et envoi Brevo restent celles du Notifier.

Une brève avec une décision et des faits obligatoires revus est composée à partir de ces faits. Go peut grouper un total imprimé avec ses composantes explicitement liées lorsque la partition est exacte. Les conditions, votes et dates de niveau `BRIEF` sont rendus dans la même brève. Une brève historique garde le mode de composition existant. Le contrôle éditorial du texte final reste en place.

## Corpus et essais hors ligne

- Les [22 annotations figées](../../../../lambdas/worker/corpus/pilot_2026-11.json) décrivent les faits, leurs pages et la règle de notation Prévert.
- Les [URL et empreintes des quatre PDF sources](../../../../lambdas/worker/corpus/pilot_2026-11.json) identifient les entrées historiques. Le rejeu exact vérifie les originaux fournis hors dépôt. Les tests ordinaires utilisent les fixtures synthétiques du Worker.
- Le [rapport de référence](../../../../lambdas/worker/corpus/pilot_2026-11_baseline.json) conserve les sorties, les entrées isolées de la newsletter, les versions renvoyées et les mesures du premier pilote. Ses réponses servent à mesurer les écarts et ne sont jamais utilisées comme vérité factuelle.
- Le [rejeu du deuxième pilote](../../../../lambdas/worker/corpus/pilot_2026-11_second.json) conserve les textes des douze réponses, dont la réponse tronquée de D23, les métadonnées de consommation et la brève D10 assemblée. Les textes et sorties sont des observations, distinctes du corpus annoté.
- Les tests Go rejouent les défauts observés et des candidats de contrôle au moyen de réponses simulées. Ils vérifient le contrat, les décisions déterministes et la transmission aux formats publics. Ils ne mesurent pas la capacité du modèle réel à relever une erreur ou une omission.

`make test` exécute les suites des Lambdas hors ligne sans activer les essais Gemini optionnels. Les tests de fidélité rejouent D23, les totaux D09 et D10, le créneau D07 et la brève D10. Les tests `TestExtractionComparisonOffline` et `TestExtractionArmsSerializedBySDK` vérifient le corpus, les garde-fous de consommation et les trois requêtes sans trafic réseau.

## Comparaison contrôlée à autoriser séparément

| Bras | Modèle | Raisonnement | PDF |
|---|---|---|---:|
| A | `gemini-3.5-flash-lite` | `MINIMAL` | 4 |
| B | `gemini-3.8-flash` | `LOW` | 4 |
| C | `gemini-3.5-flash-lite` | `LOW` | 4 |

1. Utiliser les quatre PDF dont les empreintes sont vérifiées et les 22 annotations figées. Figer le prompt, le schéma JSON et les autres paramètres. Le banc appelle `generateContent` avec le PDF natif, le SDK Go du Worker, le plafond de 8 192 tokens et un ordre de bras tournant. Les résultats sont enregistrés à l'état brut, avant toute projection Go, validation ou vérification. A/C isole le niveau de raisonnement, B/C compare les modèles à `LOW`.
2. Fixer un maximum de 12 appels SDK et un seul envoi HTTP possible par appel. Aucun retry automatique. Le banc réserve avant chaque appel 40 000 tokens d'entrée estimés et 8 192 générés, raisonnement compris. Pour les trois bras, cela représente 480 000 tokens d'entrée réservés et 98 304 tokens générés au maximum. Aux tarifs Standard de novembre 2026, la réserve totale est de **0,50272 USD** sous le plafond de **1 USD estimé**. Revalider les tarifs avant exécution dans la [documentation Google](https://aistudio.google.com/docs/pricing). Le banc s'arrête si les compteurs manquent, dépassent les hypothèses ou si le modèle servi ne peut pas être attribué.
3. Noter à l'aveugle une ligne par PDF, bras et groupe critique. Classer chaque groupe complet, partiel, absent ou erroné. Compter séparément les erreurs critiques, les affirmations non étayées et les omissions de montants, conditions, dates ou votes. Pour chaque preuve, contrôler séparément la page, le passage et son lien avec l'affirmation. La divergence Prévert et les 495 arbres restent suivis en dehors des 20 groupes critiques. Noter à part les sorties vides, non JSON ou tronquées.
4. Rapporter par PDF et par bras le modèle demandé, la version servie, le motif de fin, les tokens d'entrée, de réponse et de raisonnement, le coût estimé et la latence. Pour retenir un candidat à une validation élargie, demander quatre réponses utilisables, zéro erreur critique, au moins 16 groupes sur 20 et aucun groupe complet chez A perdu. Comparer ensuite la provenance, le coût et la latence. Quatre documents et une réponse par combinaison ne permettent pas d'estimer la variabilité.
5. Réserver la mesure réelle du vérificateur, de la newsletter et du chemin PDF → newsletter à un autre lot. Aucun de ces essais ne donne lieu à une publication ni à une opération AWS ou Brevo.

L'entrée `TestAuthorizedExtractionComparison` est inactive par défaut. Après accord séparé, elle requiert `WATCHDOG_AUTHORIZED_EXTRACTION_ABC=1`, une clé de test disponible dans `GEMINI_API_KEY` et un nouveau chemin absolu dans `WATCHDOG_EXTRACTION_COMPARISON_OUTPUT`. Depuis `lambdas/worker`, l'entrée s'exécute avec `go test -count=1 -run '^TestAuthorizedExtractionComparison$' -timeout 26m`. Le fichier JSONL est créé avec les permissions `0600`. Le banc autorise uniquement les requêtes de génération HTTPS vers les modèles du protocole.

### Diagnostic avant reprise

Le premier lot A/B/C s'est arrêté sur D10 bras A après un appel SDK. Le journal conserve le passage de la requête au transport, sans réponse ni consommation. Le SDK, le modèle et le corps JSON de D10 bras A correspondent au deuxième pilote réussi. La sonde texte a échoué au même stade de lecture de la réponse. Le serveur local à deux protocoles reproduit un défaut du transport initial. Le clone conservait l'annonce TLS HTTP/2 alors que le client traitait la connexion en HTTP/1.1. Le transport corrigé du banc crée directement une connexion neuve et fixe HTTP/1.1 pour le client et l'annonce TLS. Le test local obtient une réponse HTTP 200. La nouvelle sonde distante reste à autoriser.

Le journal relève désormais le code HTTP au niveau du transport, même si le SDK ne peut pas lire le corps, ainsi que les statuts et motifs API reconnus, les échecs de réseau ou de configuration et les réponses vides ou invalides. La chaîne d'erreurs reste accessible au code Go. Le journal n'inclut aucun message d'erreur libre, en-tête, corps d'erreur ou secret. Le budget est réservé avant l'appel et aucun appel suivant ne part si la consommation précédente ne peut pas être établie.

Avec une autorisation distincte, lancer un seul appel texte sur le bras A avec le même SDK, la même URL, le même transport et une limite de sortie réduite. Une réponse valide avec métadonnées de consommation établit que cet appel `GenerateContent` fonctionne. Si le texte passe, demander l'autorisation d'envoyer une fois la requête D10 exacte du bras A, avec le PDF, le prompt, le schéma et le plafond du protocole. Si le texte échoue, analyser le diagnostic avant tout appel PDF. Comptabiliser les deux sondes séparément, sans reprise automatique. Conserver la trace historique et son appel de coût indéterminé dans le bilan avant d'autoriser un nouveau lot.

Le corpus couvre les régressions observées à Bègles. Les scans, les documents plus longs, les mises en page différentes et la qualité éditoriale nécessitent un corpus plus large. Les contrôles financiers peuvent aussi augmenter les mises en attente lorsque les faits ou leurs preuves sont incomplets.

## Inventaire factuel expérimental

Les essais en cinq appels sont suspendus. Leur code et leurs résultats restent disponibles pour référence. Le [benchmark PDF natif et texte local](GEMINI_PDF_TEXTE.md) utilise une génération par document et par bras.

Le banc hors ligne injecte les réponses au SDK dans le package Worker. Les points d'entrée Lambda et les consommateurs de production continuent d'emprunter leur chemin habituel. Le banc produit en mémoire un résultat au contrat actuel, avec son paquet `source_facts` v2, et ne prend aucune décision `APPROVED`.

| Étape | Entrée | Sortie contrôlée |
|---|---|---|
| Premier inventaire | PDF original et consignes par profil | Faits structurés v2 et profils du document |
| Seconde lecture | Même PDF, sans historique de requête | Nouvel inventaire, avec recherche des faits essentiels et des annexes applicables |
| Revue documentaire | PDF original et union des affirmations candidates, sans leurs citations | Verdict et nouveaux passages par fait, couverture par catégorie et montant principal éventuel |
| Rédaction | Faits acceptés, catégories couvertes et empreinte conservée côté Go | Lignes de titre, synthèse et analyse, liées à leurs faits |
| Contrôle final | Faits acceptés et texte produit | Verdict par ligne et liste explicite des omissions essentielles |

La revue distingue `ETABLI`, `AMBIGU`, `ILLISIBLE`, `ABSENT_DE_LA_SOURCE` et `NON_RETROUVE`. Une absence déclarée exige une justification et un passage pertinent. Cette qualification porte sur le contenu du document. Pour D23, elle signifie que l'encaissement demeure non attesté. Un désaccord entre les colonnes peut lui-même être établi, comme pour Prévert. Une catégorie essentielle non résolue s'arrête avant rédaction et demande une revue. Une omission secondaire dans la prose est recevable.

Une troisième lecture reçoit le PDF et doit justifier la **portée** de chaque affirmation, y compris le stade d'un paiement et la colonne d'un tableau. Les deux inventaires ne sont pas indépendants au sens statistique. Go contrôle le nombre et les bornes des pages à partir du nombre de pages du corpus, les champs structurés, les identifiants, les doublons, le vote, les repères des cellules financières et les partitions revendiquées. L'existence du passage et sa valeur probante restent des conclusions du modèle à vérifier sur les PDF originaux lors du pilote. Les preuves supplémentaires et la couverture résident dans l'instantané local vérifié. La sortie au contrat historique conserve un passage par fait, le SHA-256 du PDF et celui du résultat revu.

Go compose les votes, les variations AP/CP et `budget_note` à partir des faits acceptés. Les totaux imprimés restent distincts des composantes dans les faits publics. Le rédacteur et le dernier contrôle voient les mêmes faits. Le contrôle du texte recherche aussi les omissions masquées par un identifiant valide mais mal utilisé. La newsletter continue à consommer le contrat existant. Sa fidélité à partir de cette nouvelle voie reste à évaluer.

### Enveloppes et reprise

- Cinq appels par instanciation, sans reprise automatique. Le coût estimé est réservé avant chaque appel. Le banc confronte ensuite les compteurs réels à la réserve et s'arrête en cas de consommation indisponible ou incohérente. Le calcul inclut les tokens de raisonnement.
- Plafonds locaux de 16 Mio pour le PDF, 256 Kio par texte de réponse et 300 Kio pour les données structurées. L'enveloppe de la fiche additionne les sérialisations utiles et une marge de 32 Kio pour l'item DynamoDB. La limite DynamoDB est de 400 Kio pour l'item complet. Une mesure sur un item complet sera nécessaire avant tout branchement au stockage. [Contraintes DynamoDB](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/Constraints.html#limits-items)
- Le banc local alloue 150 s par appel et 13 min 15 s par document pour le bras C, avec 20 s réservées à la fin du traitement. Le lot complet est borné à 42 min. Le contexte de l'appel fixe le délai HTTP de bout en bout. Les limites de connexion TCP et TLS restent 30 s et 10 s. Le journal mesure la préparation de la requête, la connexion, l'écriture, l'attente du premier octet, la lecture du corps et le traitement après lecture. L'attente du premier octet comprend le trajet réseau et le traitement distant. Le délai de calcul côté Gemini ne peut pas être isolé à partir de ces seuls événements.
- L'inventaire figé peut servir à deux rédactions simulées simultanées ou à la reprise d'une rédaction. L'empreinte doit correspondre au PDF et à l'instantané. Chaque exécution a son compteur. Il n'existe encore aucun checkpoint distribué ni verrou SQS pour ce prototype.

### Petit pilote D23/D09 à autoriser séparément

Le banc `TestAuthorizedInventoryComparison` vérifie les SHA-256 des deux PDF et des annotations. Son manifeste consigne les versions locales et les empreintes des sources, des configurations et des entrées. Il réutilise le SDK et le transport HTTPS isolé du banc A/B/C. Le bras B emploie les prompts et les contrôles actuels, dont la vérification globale à `MEDIUM` et, si déclenchée par le code, une revue ciblée à `LOW`. Le bras C utilise `LOW` pour ses cinq étapes. Le journal privé contient les réponses brutes, l'inventaire réconcilié et les décisions finales. Un compteur global couvre toutes les étapes de B et C, en commençant par D23.

L'entrée réelle est inactive par défaut. Une exécution autorisée requiert `WATCHDOG_AUTHORIZED_INVENTORY_BC=1`, le mode explicite `WATCHDOG_INVENTORY_BC_MODE`, un chemin de sortie absolu et neuf dans `WATCHDOG_INVENTORY_BC_OUTPUT` et une clé dans `/private/tmp/watchdog-gemini-bc-key`, fichier régulier en mode `0600`. Depuis `lambdas/worker`, la commande est `go test -count=1 -run '^TestAuthorizedInventoryComparison$' -timeout 43m`. Le journal JSONL est créé avec les permissions `0600`. Le banc ouvre uniquement des appels HTTPS de génération vers `gemini-3.8-flash`.

| Bras, sur les deux PDF | Appels SDK | Réserve estimée aux tarifs de novembre 2026 |
|---|---:|---:|
| B, extraction et revue actuelles | 4, jusqu'à 6 si revue ciblée utile | 0,21216 à 0,30288 USD |
| C, deux inventaires, revue PDF, rédaction, contrôle du texte | 10 | 0,47376 USD |
| Total | **14 nominaux, 16 maximum** | **0,68592 USD nominaux, 0,77664 USD maximum estimé** |

La réserve utilise 40 000 tokens d'entrée par étape sur PDF, 16 000 par étape textuelle, et 8 192 tokens générés pour les extractions et la revue de l'inventaire, ou 4 096 pour les autres étapes. Les tarifs Standard sont de 0,75 USD par million en entrée et 3,75 USD par million en sortie, raisonnement compris, jusqu'au 31 décembre 2026. Ils doublent à partir du 1er janvier 2027. Proposer un plafond de 1 USD aux tarifs actuels, revérifier le tarif avant exécution et revoir le budget si nécessaire. Le compteur global doit inclure les deux bras et les contrôles ciblés. Arrêter le lot dès qu'une consommation manque ou que la réserve du prochain appel ne tient plus dans le budget. [Tarifs Gemini](https://aistudio.google.com/docs/pricing#gemini-3.8-flash)

Noter à l'aveugle les neuf groupes critiques de D23 et D09 des annotations figées. Distinguer les gains issus de la seconde lecture des corrections apportées ensuite, la fiche écartée de la fiche fidèle, et la validité d'une référence de son pouvoir de preuve. D23 doit conserver le plafond de 23 792 €, l'assiette éligible de 47 582,18 € HT, les conditions, les justificatifs et le délai de six mois, sans annoncer d'encaissement. D09 doit exposer −1 102 550,42 € en investissement et +233 364,06 € en fonctionnement, avec le bon vote et le sens de la décision modificative.

Élargir l'évaluation si C couvre les faits ciblés qui manquaient chez B, sans nouvelle erreur critique ni perte sur les autres faits établis, avec des preuves vérifiables et une fiche claire. Mesurer la latence, les tokens, le coût, la taille et les rejets à tort, y compris les bons candidats bloqués. Le premier lot sert à décider de l'intérêt d'ajouter des répétitions et un corpus réservé. Si une étape n'ajoute aucun fait exact, ne corrige aucune preuve et n'évite aucune erreur observable, la retirer ou tester son déclenchement ciblé avant un essai plus large.

### Reprise après le pilote D23 interrompu

Le premier lot B/C s'est arrêté après trois appels. B a pris 87,262 s en extraction et 74,863 s en vérification. Le premier inventaire C a été annulé par son contexte local de 50 s après la négociation TLS, avant de recevoir un statut HTTP. Les 0,03144825 USD estimés pour B correspondent aux compteurs reçus. Les 0,06072 USD réservés pour l'appel C restent une réserve non soldée. Le coût réel de cet appel demeure inconnu.

Le [rejeu de D23/B](../lambdas/worker/corpus/pilot_bc_d23_b.json) contient le candidat après projection et la réponse du vérificateur. Les cinq faits ont été confirmés, `findings` est vide et les preuves financières citées établissent les montants sans justifier « forfaitaire ». Une confirmation ciblée d'omission n'est déclenchée que si le rapport global en signale une. Le prototype hors ligne contrôle les obligations identifiées dans un inventaire source indépendant, puis demande une décision pour chaque clause applicable et une preuve de tout versement présenté comme réalisé. Les jugements sémantiques sont simulés, avec des scénarios positifs pour une subvention conditionnelle correctement décrite et un forfait réellement versé. B reste la référence historique du banc.

| Étape, chacune soumise à accord | Appels | Réserve Standard de novembre 2026 |
|---|---:|---:|
| `d23_c_read` — premier inventaire uniquement, 150 s par appel et 3 min pour le lot | 1 | 0,06072 USD |
| `d23_c_full` — parcours C complet après une sonde concluante | 5 au maximum | 0,23688 USD |
| `d09_bc` — D09 B/C ultérieur si D23 est viable, à partir de son corpus figé | 7 à 8 | 0,34296 à 0,38832 USD |

La sonde doit retourner `STOP`, du JSON exploitable, un inventaire non vide et une consommation dans la réserve, avec la version attendue du modèle. Le parcours complet recalcule son premier inventaire dans un nouvel essai autorisé. Le banc ne recharge pas l'inventaire brut d'un autre processus. D09 attend un D23 techniquement achevé et une évaluation factuelle de ses sorties intermédiaires et finales. Une erreur technique, une consommation inconnue ou hors réserve, ou un garde-fou dépassé arrête le lot. Le garde-fou tarifaire utilise les prix Standard et inclut le raisonnement. [Tarifs Gemini](https://aistudio.google.com/docs/pricing#gemini-3.8-flash)

### Options AWS à évaluer après la mesure locale

Le Worker actuel est une Lambda événementielle ARM64, `provided.al2023`, à la demande, de 5 min et 512 Mio. AWS a annoncé le plafond de 30 min le 19 novembre 2026, y compris pour les invocations SQS dans les régions commerciales. Le dimensionnement provisoire le plus simple est une Lambda de 15 min pour une future expérience isolée, avec une visibilité SQS de 90 min. Le plafond de 30 min porterait la visibilité recommandée à 3 h. La file actuelle est à 6 min. Une synthèse minimale locale avec CDK 2.272.0 a produit les valeurs 900 et 1 800 s. Le validateur CloudFormation embarqué émet encore `E3717` au-delà de 900 s sans `CapacityProviderConfig`. Il faut vérifier la chaîne CDK/CloudFormation du projet avant d'envisager 30 min. [Annonce AWS](https://aws.amazon.com/about-aws/whats-new/2026/11/aws-lambda-30-minute-ondemand-event-functions/) · [Configuration SQS pour Lambda](https://docs.aws.amazon.com/lambda/latest/dg/services-sqs-configure.html)

SQS peut livrer un document plusieurs fois. L'écriture conditionnelle actuelle protège le stockage et le comptage après les appels Gemini. Un futur chemin long doit acquérir un verrou par empreinte de PDF et version de pipeline avant le premier appel. Des checkpoints par étape sont justifiés si les interruptions entraînent des reprises coûteuses. Stocker les états et les références en DynamoDB, garder les réponses volumineuses séparément, et suspendre les reprises automatiques d'un appel dont la consommation reste inconnue. Un item DynamoDB est limité à 400 Kio, noms d'attribut inclus. En attendant une mesure de Lambda avec le vrai SDK, la limite de 16 Mio par PDF et le pic du test local restent des indications de dimensionnement. [Livraison SQS](https://docs.aws.amazon.com/lambda/latest/dg/with-sqs.html) · [Limite DynamoDB](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/Constraints.html#limits-items)

Le coût de calcul Lambda est proportionnel aux Gio-secondes consommées. À 512 Mio, 13 min 15 s représentent 397,5 Gio-s. Le coût Gemini dépend de chaque appel, même si des documents identiques sont ensuite dédupliqués à l'écriture. Un découpage ajoute des invocations et des écritures mais peut épargner des appels répétés après une défaillance tardive. Avant d'introduire ce découpage, mesurer les faits propres à chaque lecture, la contribution de la revue des preuves et les corrections en fin de rédaction. Limiter les appels supplémentaires aux documents où une lacune reste établie permettrait de réduire le coût et la latence si les mesures le justifient. [Tarification Lambda](https://aws.amazon.com/lambda/pricing/)
