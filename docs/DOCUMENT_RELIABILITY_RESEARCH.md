# Fiabilité documentaire de WatchDogCity

**Étude du 19 décembre 2026 · Bègles · révision examinée `83667954a8d6bd0eead1500ce3b755eb7f874207` · aide à la décision**

**[Contrôles du 20 décembre et procédure D23](#17-dates-portée-et-stade-des-décisions).** Maintien de Flash-Lite et Flash. Cinq candidats à risque supplémentaires arrêtés hors ligne sur 30 rejoués. Aucun déblocage en production. Voir les [résultats sur les barèmes](#16-récupération-documentaire-et-correction-d23), le [pilote sur 22 actes](#15-validation-documentaire-helium) et la [comparaison initiale](#14-comparaison-des-vérificateurs).

**Mise à jour après validation des priorités.** La [section 13](#13-travaux-hors-ligne-du-19-décembre-2026) présente les modifications locales, les mesures et la proposition de dépense révisée. Les sections 1 à 12 conservent le diagnostic et les recommandations de départ.

## 1. Conclusion opérationnelle

**La première priorité est de contrôler le sens des informations effectivement affichées.** Sur la séance du 14 décembre, une fiche approuvée présente deux plafonds d’autorisation comme des hausses. Les deux nombres sont exacts. L’interprétation change entre le dispositif, le texte de la décision et l’encadré budgétaire. Une amélioration qui ferait passer le site de 22 à 27 fiches sans détecter ce cas échouerait au critère principal du projet.

**Le deuxième enjeu est de vérifier ce que l’extraction a oublié.** Le contrôle actuel examine les faits reçus, recherche aussi des omissions et demande des preuves. Il peut néanmoins confirmer une liste incomplète. Les essais de novembre l’ont montré sur un total financier. En décembre, un barème de huit tranches n’en laisse voir qu’une dans les faits essentiels. Il faut construire quelques attentes directement depuis le document, indépendamment du candidat.

**Les cinq absences ont plusieurs causes qui se superposent.** Deux motifs finaux mentionnent une troncature, trois concernent les conditions de financement. Des vérifications tronquées apparaissent dans l’historique des cinq. Sur D20, une reprise a effectivement obtenu une réponse complète puis buté sur le sens de la preuve. Augmenter la sortie peut réduire les interruptions. Cela ne démontre aucun gain de publication sûre à ce stade.

Je recommande de conserver la publication progressive et le PDF natif, de commencer par des contrôles hors ligne et de mesurer ensuite une seule modification du vérificateur à la fois. **Aucun gain de couverture future n’est acquis.** Le premier lot payant proposé, facultatif et soumis à autorisation, est plafonné à **4 USD** avec une première étape à **0,50 USD incluse**. Les lots suivants nécessitent de nouvelles décisions.

### Périmètre et niveau de preuve

- **Mesuré** signifie lu dans les sources, compté dans un instantané ou calculé sur une trace identifiée. Une relecture de code établit le comportement prévu par cette révision. Elle ne prouve pas quelle révision a produit une ancienne fiche.
- **Historique** désigne un essai antérieur avec son propre modèle, son prompt, son corpus et ses limites. Un résultat sur réponse simulée établit une propriété du logiciel. Un appel réel isolé ne mesure pas la stabilité.
- **Hypothèse** désigne un effet à vérifier. Les seuils de décision, charges bénévoles et plafonds proposés sont des choix de conception à discuter.
- L’étude combine les archives du dépôt, l’historique Git et les PR, la lecture publique de la mairie et du site, des lectures ciblées d’états DynamoDB et de journaux CloudWatch en région Paris, et la documentation externe. Calculs et lecture PDF en mémoire. Aucun modèle interrogé, aucune invocation Lambda, aucun appel Brevo, aucune écriture de production, aucun changement de code ni rejeu des bancs qui créent des fichiers. Les pièces privées, données individuelles et réponses brutes restent hors de ce rapport.
- Références de reprise dans [l’architecture](../ARCHITECTURE.md), [le README](../README.md), [les règles du dépôt](../AGENTS.md), [l’inventaire du 29 novembre](AUDIT_INVENTAIRE_CODE_2026-11-29.md) et [l’archive expérimentale](archive/gemini-2026-11/README.md). Les liens relatifs visent l’arborescence présente à la date de l’étude. Le [code figé](https://github.com/Ju-l-e-s/WatchDogCity/tree/83667954a8d6bd0eead1500ce3b755eb7f874207) permet de retrouver la version exacte.

### Repères de lecture

[2. Mesurer autre chose que le nombre de fiches](#2-mesurer-autre-chose-que-le-nombre-de-fiches) · [3. Ce que les travaux antérieurs ont réellement établi](#3-ce-que-les-travaux-antérieurs-ont-réellement-établi) · [4. Enquête sur les cinq absences du 14 décembre](#4-enquête-sur-les-cinq-absences-du-14-décembre) · [5. Contrôle indépendant des publications acceptées](#5-contrôle-indépendant-des-publications-acceptées)

[6. Où se situe la limite de chaque contrôle actuel](#6-où-se-situe-la-limite-de-chaque-contrôle-actuel) · [7. Architecture à expérimenter](#7-architecture-à-expérimenter) · [8. Pistes comparées et critères d’abandon](#8-pistes-comparées-et-critères-dabandon)

[9. Protocole d’évaluation reproductible](#9-protocole-dévaluation-reproductible) · [10. Budget et expériences soumises à autorisation](#10-budget-et-expériences-soumises-à-autorisation) · [11. Exploitation autonome et reprise des travaux](#11-exploitation-autonome-et-reprise-des-travaux) · [12. Synthèse des pistes prioritaires et décisions à prendre](#12-synthèse-des-pistes-prioritaires-et-décisions-à-prendre)

## 2. Mesurer autre chose que le nombre de fiches

### 2.1 Le dénominateur de décembre

La [page municipale du 14 décembre](https://www.mairie-begles.fr/d%C3%A9lib%C3%A9rations/deliberations-du-conseil-municipal-du-14-decembre-2026/) présente 25 PDF numérotés D01 à D25 et deux motions, 156 et 157. Le manifeste attendu compte 27 entrées. Le [JSON public](https://www.lobservatoiredebegles.fr/data.json) généré le **18 décembre à 23 h 37 min 48 s UTC** contient 22 identifiants distincts de cette séance, dont les deux motions. La différence ensembliste donne D01, D19, D20, D21 et D22. Le [test historique](../lambdas/notifier/history_test.go) reproduit ce compte.

L’état consulté pour cette URL donne 27 attendus, 22 traités, une retenue documentaire, une approbation de site incomplète et aucune approbation globale constatée. Le rapprochement des ensembles est plus informatif que l’égalité des compteurs. Une annexe qui remplacerait un acte manquant conserverait le même total.

| Indicateur | Valeur ou définition | Usage |
|---|---|---|
| Couverture du manifeste | 22/27 = 81,48 %, soit 81,5 % | Ce que le site permet de consulter à cet instant |
| Couverture des actes numérotés | 20/25 = 80 % | Les deux motions sont comptées séparément ici seulement |
| Couverture de découverte | Actes valides découverts / actes réellement mis à disposition, contrôlés par une autre voie | Détecter un acte ou une séance entièrement invisible au pipeline |
| Couverture sûre | Fiches publiées jugées exactes et suffisamment complètes / actes attendus | Inconnue sans référence indépendante. Toute fiche non évaluée reste distincte |
| Risque parmi les publications | Fiches publiées avec au moins une erreur ou omission critique / fiches publiées évaluées | Premier critère de sélection, à ventiler par famille |
| Récupération utile | Rejets de référence devenus publiables et corrects / rejets résolubles de référence | Séparer une réponse terminée, une suspension justifiée et une vraie récupération |

Un document dont la source reste illisible ou contradictoire reste au dénominateur. Publier les autres documents après validation individuelle est déjà possible. Ni un lien seul, ni un brouillon, ni une analyse partielle incertaine ne comptent comme fiche publiée. Chaque fiche supplémentaire vaudrait 3,70 points ici. Les scénarios 23/27, 24/27, 25/27 et 26/27 donnent respectivement 85,2 %, 88,9 %, 92,6 % et 96,3 %. Ce sont des repères arithmétiques.

### 2.2 Les anciennes séances ne forment pas un groupe témoin homogène

L’instantané public contient **11 séances et 205 fiches**. Seules les 22 de décembre exposent à la fois l’empreinte source et des faits essentiels. L’absence de ces champs sur les 183 autres ne renseigne pas à elle seule sur les vérifications faites à l’époque. Les séances du 16 décembre 2025 et du 24 février 2026 sont marquées partielles avec 20/20 et 18/18 affichées. Le [Publisher](../lambdas/publisher/handler.go) tient aussi compte du comptage interne et du caractère complet de l’approbation. Déduire l’historique de fiabilité d’un simple cumul de fiches publiques surestimerait la couverture.

Un autre exemple est le [5 juin 2026](https://www.mairie-begles.fr/d%C3%A9lib%C3%A9rations/deliberation-du-conseil-municipal-du-5-juin-2026/). Deux liens municipaux, une délibération et un procès-verbal de désignation. L’état de séance consulté donne 2/2 traités, `QUARANTINED` et la violation `S2_NEANT_CEILING`. Cette séance ne figure pas dans l’instantané public. [S2](../lambdas/shared/qc.go) déclenche au-delà de 65 % d’impacts « Néant ». Sur deux pièces, deux réponses prudentes suffisent. Cela justifie de distinguer anomalie de distribution, type de pièce et erreur de contenu. Il reste à déterminer sur les sources si les deux impacts étaient correctement classés. Aucune levée de quarantaine n’en découle.

Un tableau de bord fiable doit partir des séances municipales découvertes, y compris les séances sans aucune fiche. Pour chaque date, conserver le nombre attendu, les pièces hors périmètre et inconnues, les révisions, les fiches traitées, approuvées, visibles, retirées et les causes de suspension. Mesurer à échéances fixes après première disponibilité, par exemple 24 h, 72 h et 7 jours. Distinguer une source publiée tardivement d’un retard du système.

## 3. Ce que les travaux antérieurs ont réellement établi

Ces résultats guident les propositions ci-dessous. Les identifiants courts D07, D09, D10 et D23 de cette section désignent le **pilote de novembre**. Le document D23-2026_113 du pilote diffère de D23-2026_153 de décembre. Toujours conserver identifiant complet, séance et empreinte.

### 3.1 Avant les bancs de novembre

- L’[audit d’alignement des prompts](prompt-alignment-qc-gateway.md) relevait notamment le calcul imposé au modèle, la tentation d’extrapoler les impacts et le conflit entre neutralité et seuil de « Néant ». La [revue de défaillances](chaos-fixes-prompts.md) est une liste de travaux envisagés. Elle ne constate pas l’état actuel de chaque correctif. L’[Aggregator actuel](../lambdas/aggregator/main.go) effectue une synthèse déterministe, et le Publisher écarte les anciens agrégats trompeurs.
- L’[audit budgétaire](AUDIT_PAGE_BUDGET.md) signalait notamment deux périmètres apparents de 55,4 et 68,5 millions d’euros et 13 montants sans type sur 46. Enseignement durable, une somme correcte peut devenir fausse par son titre, son périmètre ou sa période. Ce sont des observations historiques.
- Le [jeu de corrections du 28 septembre](../scripts/corrections/2026-09-28.json) contient 23 entrées et 47 modifications proposées, dont 16 notes budgétaires, 14 impacts, 13 résumés et 4 contextes. Exemples utiles, une désignation déjà décidée racontée au futur et une aide accordée assimilée à une recette encaissée. Il faut aussi tester le référent d’une surface et la différence entre abstention et opposition. Ce fichier n’atteste ni l’application de chaque changement ni une fréquence d’erreur actuelle.
- L’[audit des pipelines](archive/gemini-2026-11/docs/AUDIT_PIPELINES_GEMINI.md) documentait les limites d’une collecte fondée sur le nombre, de l’agrégation déclenchée trop tôt, des états bloqués et des changements de modèle. La [migration](GEMINI_MIGRATION_BREVO_RELEASE.md) et les PR ultérieures ont modifié cette base. La [provenance de la campagne de novembre](archive/newsletter_2026-11-16_brevo46_provenance.json) distingue notamment une version manuelle et l’archive Validator v1. Un envoi réussi ne valide pas l’autonomie documentaire.

### 3.2 Essais Gemini et rejeux locaux

Le [corpus](../lambdas/worker/corpus/README.md) distingue originaux, empreintes et fixtures synthétiques. Le [barème](../lambdas/worker/corpus/pilot_2026-11.json) comporte 20 groupes critiques et deux observations complémentaires. Un groupe peut comporter plusieurs conditions. Une réponse de modèle est une observation à noter, jamais le corrigé.

| Essai et source | Résultat et limites | Conclusion pour la suite |
|---|---|---|
| [Premier pilote](../lambdas/worker/corpus/pilot_2026-11_baseline.json), [inventaire](AUDIT_INVENTAIRE_CODE_2026-11-29.md) | 12 appels, environ 0,08947 USD. Quatre extractions lisibles. D07 et D10 acceptées, D09 et D23 refusées. Transfert fictif refusé, omission injectée acceptée | Le vérificateur sait contredire certains ajouts. La détection des absences est une capacité distincte |
| [Deuxième pilote](../lambdas/worker/corpus/pilot_2026-11_second.json) | 12 réponses, somme des estimations 0,11633 USD. Variations AP/CP et vote de D10 conservés dans la brève. Contrôle d’omission de D23 tronqué après 35,422 s | Mesurer le produit final et compter les réponses incomplètes dans les échecs techniques |
| [A/B/C extraction](archive/gemini-2026-11/docs/GEMINI_PILOT_FIDELITE.md) | Comparaison 3.5 Flash-Lite MINIMAL, 3.8 Flash LOW, 3.5 Flash-Lite LOW interrompue dès D10/A. Problème de négociation HTTP reproduit et corrigé sur le banc. Consommation initiale inconnue | Aucun classement fiable des modèles. Ne pas relancer ce plan sans isoler le paramètre et vérifier la requête réellement sérialisée |
| [Inventaire en cinq appels](archive/gemini-2026-11/docs/GEMINI_PILOT_FIDELITE.md) et [D23/B](archive/gemini-2026-11/lambdas/worker/corpus/pilot_bc_d23_b.json) | B a pris 87,262 puis 74,863 s, 0,03145 USD. C arrêté au premier inventaire à 50 s, coût inconnu. B confirme cinq faits tout en laissant passer « forfaitaire » sans preuve suffisante | Le temps et le gain de C restent inconnus. Tester une recherche indépendante ciblée avant une deuxième lecture exhaustive |
| [PDF natif contre texte PyMuPDF](archive/gemini-2026-11/docs/GEMINI_PDF_TEXTE.md) | 3.8 LOW, quatre PDF, une génération par bras et par document, 15/20 groupes complets de chaque côté. Le texte perd notamment les annexes image de D23. Le PDF natif manque aussi des conditions | Conserver le PDF. Employer le texte pour localiser, rapprocher, diagnostiquer et orienter |
| [Deux prompts sur PDF natif](archive/gemini-2026-11/docs/GEMINI_FIDELITE_NATIVE.md) | Extraction brute 13/20 et 14/20, puis 13/20 et 13/20 après projection. Prorata présent dans la note brute de D23/B puis perdu. Stade erroné des plantations déjà dans le JSON. Oubli du créneau particulier D07 et de la date D09 | Comparer chaque transformation. Le lien `financial_fact_id` et l’indice de note brute ont depuis été ajoutés. Leur bénéfice en généralisation reste à mesurer |
| [Revue des passages et cellules](archive/gemini-2026-11/README.md) | 2/12 appels du lot initial, 0,03371 USD. Témoin D10 admis. Variante sans total des CP tronquée à 4 096. À 8 192, rapport complet en 36,205 s et omission de −1 200 000 € acceptée. L’index enrichi bloque ensuite la variante en rejeu Go | Un JSON complet peut confirmer une erreur. La détection du rejeu revient à Go. Conserver cette mutation |
| [Lot réservé H01–H07](archive/gemini-2026-11/lambdas/worker/corpus/holdout-01/README.md) | Six actes et un complément. Seulement deux témoins et deux omissions évalués avec rapports simulés. H01 scanné passe malgré l’absence de +27 636,94 €. H07 tarifaire bloque même le témoin correct, sur une exonération. Aucun des deux retraits identifié par son contenu | Refuser le veto universel par cellule. H04, H06 et H07 restent de bons tests d’images, d’annexe absente et d’en-têtes multipages. Ce lot est désormais connu |

**Recalcul sur les journaux archivés.** En additionnant les lignes `kind=response` par bras du [lot PDF/texte](archive/gemini-2026-11/lambdas/worker/corpus/pilot_pdf_text_2026-11.jsonl), le PDF coûte 0,040464 USD pour 104,814 s cumulées et le texte 0,044087 USD pour 75,914 s, hors rendu local. Le texte est plus rapide sur cette petite série et légèrement plus cher. Le [lot natif](archive/gemini-2026-11/lambdas/worker/corpus/pilot_pdf_native_2026-11.jsonl) donne 0,045937 et 0,047165 USD pour 81,668 et 82,215 s. Les temps cumulés des appels et le temps mural du banc diffèrent légèrement. Les protocoles PDF/texte et natif n’imposent pas les mêmes sorties, leurs scores ne forment pas une série chronologique comparable.

### 3.3 Ce qui a déjà changé en décembre

Les [PR 14](https://github.com/Ju-l-e-s/WatchDogCity/pull/14), [15](https://github.com/Ju-l-e-s/WatchDogCity/pull/15), [16](https://github.com/Ju-l-e-s/WatchDogCity/pull/16) et [17](https://github.com/Ju-l-e-s/WatchDogCity/pull/17) couvrent la récupération du traitement, les montants distincts, la ventilation et les variations explicites de sections. Les [PR 18](https://github.com/Ju-l-e-s/WatchDogCity/pull/18) et [19](https://github.com/Ju-l-e-s/WatchDogCity/pull/19) apportent les réponses privées réutilisables, une correction limitée et une continuation en fin de budget. La [PR 20](https://github.com/Ju-l-e-s/WatchDogCity/pull/20) permet la publication progressive. Les [PR 21](https://github.com/Ju-l-e-s/WatchDogCity/pull/21) et [22](https://github.com/Ju-l-e-s/WatchDogCity/pull/22) concernent la surveillance et la diffusion.

Le chemin actuel permet d’afficher les 22 fiches sans lever les cinq retenues. C’est un progrès de disponibilité observable. Il ne faut ni recompter cet apport comme gain futur, ni attribuer l’ensemble des tentatives de décembre au code final, ni extrapoler une efficacité de ces correctifs à partir des seuls tests de régression.

## 4. Enquête sur les cinq absences du 14 décembre

### 4.1 Traçabilité de l’enquête

Sources à accès restreint consultées le 19 décembre en lecture seule. La clé de séance est l’URL municipale exacte, encodage inclus. L’item de séance de `watchdog-councils` contient le manifeste, les compteurs, les marqueurs de retenue par empreinte de l’identifiant et le motif final. Les clés des sessions privées sont décrites dans [loadSession](../lambdas/worker/review_session.go). Pour reproduire le diagnostic, lire uniquement les métadonnées d’étape, limites, usages et catégories nécessaires, rapprocher l’empreinte des octets puis les horodatages. Ne pas exporter les réponses ni les motifs libres. Les motifs peuvent contenir des extraits de PDF et sont tronqués à l’écriture.

Les marqueurs des cinq retenues ont été lus. Les sessions privées récupérées ne couvrent que D19, D20 et D21 et ne reconstituent pas toutes les tentatives. Leur durée logique est de 30 jours. Les logs du Worker ont une rétention configurée de deux semaines. Les agrégats ci-dessous constituent une trace de recherche, sans garantie de pouvoir relire ultérieurement ces états. Les préfixes SHA-256 servent au repérage, la validation logicielle doit toujours comparer les empreintes intégrales.

| PDF municipal, pages physiques, préfixe | Tentatives comptées dans l’état | Dernier obstacle enregistré | Interprétation sûre |
|---|---:|---|---|
| [D01-2026_131](https://www.mairie-begles.fr/app/uploads/2026/12/D01-2026_131.pdf), 18 p., `378ecd3ebf66` | 5 | Verdict ou passage invalide pour `PAYMENT_MODE` | Les modalités existent. Impossible d’attribuer le refus à une sous-règle précise sans le rapport de cette tentative |
| [D19-2026_149](https://www.mairie-begles.fr/app/uploads/2026/12/D19-2026_149.pdf), 5 p., `4cdf905048a9` | 3, correction réservée | `MAX_TOKENS` à la vérification | Difficultés de tableau, d’arrondi et de volume du rapport à isoler |
| [D20-2026_150](https://www.mairie-begles.fr/app/uploads/2026/12/D20-2026_150.pdf), 3 p., `4ff58bfcbcad` | 5, continuation consommée | Exclusion ou renvoi insuffisamment ancré | Rapport terminé après reprise. Une condition de signature n’établit pas toutes les modalités |
| [D21-2026_151](https://www.mairie-begles.fr/app/uploads/2026/12/D21-2026_151.pdf), 3 p., `3963b4a9e08a` | 3 | Ambiguïtés sur justificatifs et calendrier | Le dispositif établit un premier versement, sans établir son exécution |
| [D22-2026_152](https://www.mairie-begles.fr/app/uploads/2026/12/D22-2026_152.pdf), 3 p., `f969f6ac5990` | 5 | `MAX_TOKENS` à la vérification | La brièveté du PDF ne protège pas de la troncature. Le jugement documentaire final reste inconnu |

Les tentatives sont des prises en charge comptabilisées. Elles diffèrent du nombre de livraisons SQS, de requêtes Gemini et de réponses conservées. Même à trois tentatives, une retenue durable interdit une remise en file ordinaire. Les cinq sources comportent une aide ou un versement, mais cela ne suffit pas à estimer le taux de rejet de tous les financements. Il faudrait classer aussi les documents acceptés indépendamment de leur verdict.

### 4.2 Ce que les actes permettent réellement de tester

**D01, prestation et subvention sollicitée.** Aux pages 3 et 4, la mission représente 100 333,88 € prévisionnels. La prestation municipale est de 54 825,18 €, la subvention recherchée de 15 000 € et le coût net envisagé de 39 825,18 €. Les articles autorisent des démarches. Pages 14 et 15, la convention plafonne la participation, prévoit un ajustement à la baisse selon les financements obtenus, une première moitié en juin 2027 sur facture et un solde après l’exercice, soumis au bilan et aux pièces. Il faut relier les deux échéances à la prestation, garder le caractère conditionnel du net et interdire tout encaissement inféré. L’échec de ventilation vu dans les logs et le dernier refus de preuve répondent à deux problèmes différents.

Le [contrôle de financement](../lambdas/worker/funding_coverage.go) exige notamment, pour un accord sur le mode de paiement, des faits de nature `CONDITION`, le libellé complet recopié et un recouvrement de passage sur la même page. Un échéancier porté par une autre catégorie, une citation équivalente réécrite, une confusion entre les deux flux et une véritable omission sont tous plausibles. La solution à évaluer consiste à donner des identifiants distincts aux opérations et aux passages, avec plusieurs obligations par opération. Un simple assouplissement de la comparaison des chaînes rendrait le mauvais rattachement plus facile.

**D19, deux tableaux image.** La page 2 précise le critère de sélection, la référence 2026 et la signature préalable des conventions. La page 3 accorde un premier versement 2027. La couche texte livre le dispositif sans le détail chiffré. La lecture visuelle des deux images intégrées distingue 1 741 514,14 € en 2026 et 435 378,54 € pour le premier versement 2027. Les 16 lignes de ce dernier donnent le même total lorsqu’on exclut les sous-totaux. Le quart du total 2026 donne 435 378,535 € avant arrondi. Cette concordance aide au contrôle, sans autoriser à reconstruire ou remplacer les lignes. Les pages 4 et 5 mentionnent des non-participations selon le bénéficiaire. Un vote global ne suffit pas à décrire chaque ligne.

Une extraction conservée comporte 43 537 854 centimes, un indicateur entier à 435 378 et 16 postes entiers dont la somme vaut 435 379. L’arrondi à l’euro le plus proche donne 435 379. La [correction d’arrondi](../lambdas/worker/review_repair.go) est étroitement circonscrite. L’existence d’une réservation ne prouve pas sa réussite. Le point de reprise consulté ne contient que l’extraction. Ne pas attribuer au dernier échec un plafond précis de vérification ou un succès de correction impossible à établir. Tester une projection unique depuis les centimes, la confusion entre les deux grilles, le double comptage et la permutation de deux bénéficiaires à somme constante.

**D20, preuve positive et silence.** Page 2, l’attribution de 1 000 € est votée pour l’exercice 2026. Le versement dépend de la signature d’une convention consultable auprès de la Ville. Cette phrase étaye une condition préalable. Elle n’établit ni un paiement unique, ni un calendrier, ni que les modalités seront définies dans un acte futur. La session montre une vérification à 4 096 terminée par `MAX_TOKENS` puis une à 8 192 terminée par `STOP` sur la même extraction. Le second rapport indique notamment `NOT_ESTABLISHED` pour le mode et le délai. Le [contrôle Go](../lambdas/worker/funding_recovery.go) demande une citation retrouvée **et** une formulation explicite de renvoi. La formulation de la condition ne satisfait pas ce second test. Élargir l’expression régulière à tout emploi de « convention » accepterait des conclusions injustifiées.

**D21 et D22, deux cas proches à garder ensemble dans un test.** Page 2, les références 2026 sont 1 440 000 € et 870 000 €. Les premiers versements votés pour 2027 sont respectivement 360 000 € et 217 500 €. Ces montants correspondent au quart des références. Ce ne sont ni les subventions annuelles définitives de 2027 ni des preuves de paiement. La continuité d’activité avant le budget motive la décision. Elle ne donne pas une date contractuelle. Une convention antérieure citée ne permet pas de reconstituer des clauses non reproduites.

Sur D21, la réponse privée disponible contient une catégorie incertaine sans constat indexé correspondant, alors que le motif de séance conserve deux ambiguïtés. On ne peut pas identifier ces deux artefacts comme la même décision de vérification. Cela motive un identifiant de tentative commun au verdict et à la réponse. Sur D22, plusieurs vérifications ont manqué de sortie. Il serait imprudent de promettre que l’obtention d’un rapport complet résoudra les mêmes questions que sur D21. Les deux actes sont trop proches pour placer l’un en apprentissage et l’autre dans un lot prétendument indépendant.

### 4.3 Ce que coûtent les interruptions

Fenêtre de lecture CloudWatch du Worker du **17 décembre à 15 h 58 au 19 à 18 h UTC**. Dernier événement retourné le 18 à 10 h 28 min 15 s UTC. Sur 553 événements lus, regroupement des lignes JSON `gemini_attempt` par étape et motif de fin. Les lignes incluent plusieurs versions, des reprises et d’autres documents. Elles ne couvrent notamment pas toute la continuation attestée par l’état de D20. Le périmètre est celui des événements retournés, pas une facture de la séance.

| Étape observée | Appels | Entrée | Raisonnement | Réponse visible | Estimation Standard décembre |
|---|---:|---:|---:|---:|---:|
| Extraction 3.5 Flash-Lite MINIMAL, STOP | 73 | 722 918 | 0 | 106 973 | 0,4843 USD |
| Vérification 3.8 Flash MEDIUM, STOP | 28 | 364 040 | 33 052 | 16 492 | 0,4588 USD |
| Vérification 3.8 Flash MEDIUM, MAX_TOKENS | 18 | 119 456 | 66 662 | 6 796 | 0,3651 USD |
| Ensemble | 119 | 1 206 414 | 99 714 | 130 261 | 1,3082 USD |

**18/46 vérifications observées sont tronquées** (39,1 % des appels). Dans 15 de ces 18, plus de 3 500 tokens sont déjà consacrés au raisonnement, contre 0/28 sur les réponses terminées. Les vérifications tronquées représentent environ 44 % du coût de vérification observé. Les durées médianes de l’ensemble des appels par étape sont 3,943 s et 21,398 s, maxima 10,234 et 30,945 s. Cela justifie de tester le partage du budget de sortie entre réflexion et rapport. Ce constat est conditionné par les reprises multiples sur les mêmes documents difficiles. Il ne prouve ni qu’un raisonnement réduit est sûr, ni qu’un délai Lambda supérieur résoudra le problème.

Les logs contiennent également 17 erreurs de validation de faits structurés, dont 10 associées à [Liste-des-Deliberations.pdf](https://www.mairie-begles.fr/app/uploads/2026/12/Liste-des-Deliberations.pdf). Ce document de deux pages porte sur un conseil d’administration et ne figure pas parmi les 27. Sur les actes numérotés, on retrouve notamment les contraintes de nature du fait et d’unité tarifaire. Trois échecs de transaction conditionnelle de stockage concernent des fiches finalement visibles. Une condition concurrente refusée n’est pas à elle seule une perte de document. Attribuer tous les appels à décembre puis diviser leur coût par 22 donnerait une mesure trompeuse.

## 5. Contrôle indépendant des publications acceptées

### 5.1 Empreintes et recherche des preuves

Expérience gratuite effectuée pendant cette étude. Lecture des 22 PDF publics correspondant aux identifiants de décembre, calcul de l’empreinte SHA-256 des octets et comparaison complète avec `source_pdf_sha256`. Lecture des pages citées avec **pypdf 4.3.1**, sans OCR. Pour chaque objet `essential_facts`, recherche de `passage` dans le texte de la page physique déclarée, après normalisation Unicode NFC, harmonisation de l’apostrophe typographique, suppression des espaces Unicode et repli de casse. Ponctuation, chiffres et signes conservés. Une chaîne vide ne compte jamais. Le contrôle a été répété sur la même version publique avec vérification d’empreinte.

| Résultat au moment de la mesure | Portée exacte |
|---|---|
| 22/22 empreintes concordantes, 284 pages au total, 22 915 653 octets | Les fichiers servis correspondent aux références publiques à cet instant. Seules les pages citées ont fait l’objet de cette recherche |
| 78/110 passages retrouvés (70,9 %) | Correspondance textuelle normalisée. Elle peut aussi supprimer une séparation signifiante entre nombres |
| 32/110 à examiner, 6/22 fiches avec toutes leurs citations retrouvées | Un veto fondé sur cette seule recherche écarterait 16/22 fiches. Ce chiffre n’est pas un taux de faux rejets sans adjudication indépendante |
| 13 des 32 repérés par des marqueurs de vote, 7 lignes D14, 3 lignes D13, 9 autres | Classement de diagnostic, non exhaustif pour les votes. Recherche de `votants`, `pour` suivi d’un chiffre ou d’une formule d’adoption unanime avant classement par document |

**Contrôles croisés.** Sur [D14, page 3](https://www.mairie-begles.fr/app/uploads/2026/12/D14-2026_144.pdf#page=3), l’image de la grille confirme les sept prix publiés et les unités correspondantes, malgré l’absence de correspondance textuelle. Sur [D13, page 2](https://www.mairie-begles.fr/app/uploads/2026/12/D13-2026_143.pdf#page=2), les colonnes « midi ou soir » et « midi et soir » se suivent dans le texte extrait. Les prix de la deuxième colonne sont séparés du libellé de durée par la première valeur. Les trois montants de 480, 960 et 1 824 € se retrouvent dans le bon contexte. Une suppression généralisée des chiffres intermédiaires rendrait aussi possible une confusion entre colonnes.

[D16](https://www.mairie-begles.fr/app/uploads/2026/12/D16-2026_146.pdf#page=4) compte **142 pages et 12 244 800 octets**, à lui seul la moitié des pages des fiches acceptées. Sa page 4 ne livre aucun texte à cette lecture. Le rendu visuel de la page entière en mémoire confirme **501 agents au 31 décembre 2025**. Les trois effectifs 349, 108 et 44 concordent. Les pourcentages affichés totalisent 101 % après arrondis, ce qui illustre le risque d’un veto arithmétique naïf. Dans le JSON, 501 figure dans la preuve et manque dans le libellé de ce fait. [Le rendu des faits](../frontend/app.js#L771) affiche le libellé et le lien de page, sans la valeur contenue uniquement dans le passage. C’est une perte d’information observable. Lire les seules images intégrées aurait aussi laissé de côté une partie de la composition de la page. L’étude n’a pas certifié l’intégralité du rapport social.

### 5.2 Une erreur de sens qui a passé les contrôles

**[D23-2026_153, pages 2 et 3](https://www.mairie-begles.fr/app/uploads/2026/12/D23-2026_153.pdf#page=3)**. Les articles 1 et 2 autorisent des dépenses d’investissement par anticipation avant le budget 2027, avec des limites de **2 401 164 €** hors autorisations de programme et **4 188 833 €** sur autorisations de programme. Les fractions, bases et exclusions diffèrent. Aucune variation de ces deux montants n’est établie par ces articles.

1. Le texte `analysis_data.decision` restitue l’idée de limites. La fiche stockée indique une relecture 3.8 Flash le 18 décembre à 01 h 05 min 23 s UTC. Son paquet de faits contient une décision et un vote, sans fait financier structuré.
2. Deux lignes `budget_changes` correspondent pourtant à ces valeurs avec direction `HAUSSE`, dans la ligne stockée comme dans le JSON public. Le champ `budget_impact=0` signifie ici absence de principal unique.
3. Le [code du site](../frontend/app.js#L627) et le [JavaScript public consulté](https://www.lobservatoiredebegles.fr/app.js) traduisent ces directions en hausses et construisent un encadré de variations. Le rendu peut donc indiquer une hausse budgétaire qu’aucune comparaison n’établit. Le constat repose sur les données et le code de rendu, sans capture du navigateur.
4. La validation de la forme d’un changement dans [gemini.go](../lambdas/worker/gemini.go#L332) et la relecture du champ global ne contraignent pas chaque ligne à pointer vers la preuve d’une variation. L’empreinte peut préserver parfaitement une classification inexacte.

**Décision à envisager séparément.** Revoir cette fiche avant toute réutilisation éditoriale. En cas de correction autorisée, repartir des deux plafonds sourcés, retirer la qualification de hausse injustifiée et soumettre le résultat complet au Worker et au Validator. Aucun correctif de production dans cette étude. Ce contre-exemple suffit à rejeter la règle « tout montant positif lié à une AP est une hausse ». Il ne donne pas la prévalence des erreurs sur les autres fiches.

### 5.3 Une omission et deux risques distincts

- [D07, page 2](https://www.mairie-begles.fr/app/uploads/2026/12/D07-2026_137.pdf#page=2) présente huit tranches et deux unités d’activité. Les faits essentiels indiquent les deux tarifs T1 et le repas, sans les quatorze autres tarifs d’activité. Le texte général évoque la modulation. C’est une couverture partielle mesurable du barème, sans preuve que les prix cités sont faux. Si l’on affiche des prix, définir le contrat minimal d’une grille, conserver le contexte de chaque tranche et ne pas combler les bornes ambiguës par habitude.
- [D24, page 5](https://www.mairie-begles.fr/app/uploads/2026/12/D24-2026_154.pdf#page=5) et [D25](https://www.mairie-begles.fr/app/uploads/2026/12/D25-2026_155.pdf) présentent des totaux annuels et des évolutions liées. Les deux fiches mentionnent 51 289 € et 5 868 €. Une agrégation naïve compterait deux fois les mêmes valeurs. La coïncidence seule ne suffit pas non plus à dédupliquer deux flux.
- Quatre fiches de décembre ont un compteur de vote absent avec des votes pour renseignés. Le [frontend](../frontend/app.js#L618) utilise parfois zéro pour le calcul des proportions et de l’unanimité. Une absence peut correspondre à un zéro attesté ailleurs ou à une valeur inconnue. Vérifier le texte du vote avant toute conclusion. Traiter séparément les non-participants, les votes par bénéficiaire, les prises d’acte et les motions rejetées. Une abstention n’établit pas un motif d’opposition.

Ces constats motivent un contrôle de toutes les sorties. La vérification des empreintes et le comptage des passages couvrent les 22 fiches. La confrontation sémantique approfondie est ciblée. Le reste de la population n’a pas reçu de certificat d’exactitude.

## 6. Où se situe la limite de chaque contrôle actuel

| Étape et code de référence | Garantie utile | Échec encore possible |
|---|---|---|
| [Découverte](../lambdas/orchestrator/scraper.go) et [réconciliation](../lambdas/orchestrator/main.go) | Lecture des liens, exclusions de l’ordre du jour et des maquettes, traitement de certains doublons, comparaison des identifiants, retrait contrôlé si manifeste modifié | Sélecteur HTML ou pagination modifiés, autre instance municipale, titre non standard, document attaché par erreur, remplacement sous le même nom. Un statut HTTP et un type PDF ne valident pas l’identité de l’acte |
| [Téléchargement et réservation](../lambdas/worker/handler.go) | Bail avant appel, contrôle HTTP, plafond de 50 Mio et signature PDF dans les 128 premiers octets. Délibération identifiée à partir de la fin de l’URL | Même nom sur deux séances, URL modifiée, PDF techniquement valide mais erroné, chiffré, mutilé ou lourd après décompression. Le fichier entier est chargé en mémoire |
| [Extraction](../lambdas/worker/gemini.go), [schéma des faits](../lambdas/worker/source_facts.go) | JSON structuré, faits avant prose, références, centimes signés, composants homogènes si déclarés, décision, vote cohérent avec le champ public. 1 à 100 faits | Un fait absent du candidat n’a pas d’identifiant à vérifier. `validPassage` contrôle une page positive et la forme de l’extrait, sans vérifier systématiquement son existence. Un seul vote structuré si vote déclaré. Une longue grille peut dépasser le contrat |
| [Note](../lambdas/worker/budget_note.go) et [variations](../lambdas/worker/section_changes.go) | Principal compatible, montants de sections distincts, récupération prudente de variations formulées explicitement | La récupération de sections cherche notamment une paire cohérente, sur la page citée et la précédente, en euros entiers. Une autre formulation, une note de bas de page ou des centimes peuvent échapper au mécanisme |
| [Relecture](../lambdas/worker/factcheck.go) et [contrôles financiers](../lambdas/worker/financial_review.go) | Contrôle des 16 champs, couverture des faits fournis, constat typé, preuve des transferts, relecture ciblée possible. Un fait critique incertain bloque, avec traitement spécifique des divergences rapportées | Confirmation de la bonne page avec une preuve sémantiquement faible. Une liste de champs cochés n’énumère pas les affirmations. Les signaux lexicaux et la revue ciblée dépendent de ce qui a été décelé. Plusieurs affirmations d’une même phrase peuvent recevoir une seule justification |
| [Financements](../lambdas/worker/funding_coverage.go), [ajouts](../lambdas/worker/funding_recovery.go), [correction](../lambdas/worker/review_repair.go) | Cinq catégories si applicables. Une subvention typée contredit une déclaration de non-applicabilité. Ancrage littéral des ajouts admissibles et relecture intégrale du candidat modifié | Une catégorie pour tout le dossier peut mélanger plusieurs flux. Un fait mal typé et un modèle qui rate l’applicabilité peuvent se conforter. Une exclusion explicite envisagée par le prompt peut échouer au contrôle plus étroit de renvoi. Les images et objets graphiques ne sont pas couverts par le lecteur local |
| [Validator](../lambdas/validator/site.go), [QC](../lambdas/shared/qc.go), [empreintes](../lambdas/shared/site.go) | Reconstruction du [contenu vérifié](../lambdas/shared/pdf_result.go), empreinte comparée, lignes comptées, contrôles déterministes et statistiques, manifeste et empreinte de ligne. Seules les fiches éligibles entrent dans le sous-ensemble approuvé | Les seuils de plausibilité ne démontrent ni le bon bénéficiaire ni le bon stade. Une erreur commune au candidat et au vérificateur peut être fidèlement conservée. Certaines anomalies sans identifiant de fiche ne bloquent que la séance |
| [Publisher](../lambdas/publisher/handler.go), [libellés](../lambdas/shared/source_facts.go), [interface](../frontend/app.js) | Vérification de l’autorisation et de la ligne exacte, exclusion des séances partielles des synthèses globales, projection de faits publiables et références de pages | La transformation finale en texte, badge, variations, graphique ou chiffre arrondi reste porteuse de sens. Les fiches historiques suivent un régime différent |
| [Couverture de la lettre](../lambdas/shared/newsletter_coverage.go), [relecture](../lambdas/shared/newsletter_factcheck.go), [vérification des sources](../lambdas/notifier/evidence.go) | Contrôle éditorial distinct, sélection des faits par format, vérification des sources et de la révision selon le parcours de diffusion | La rédaction et sa relecture travaillent depuis les données de séance. Elles ne récupèrent pas spontanément une condition absente de ces données. La stabilité des octets ne garantit pas la justesse de l’interprétation |

### 6.1 Reprises et limites de ressources

Le [CDK](../cdk/watchdog_stack.py#L118) configure un Worker ARM64 de 512 Mio et 5 minutes, un PDF par lot, une visibilité de 6 minutes et cinq réceptions avant la file de rejet. Les contextes du [Worker](../lambdas/worker/handler.go#L84) réservent jusqu’à 60 s au téléchargement avec un client à 30 s, 120 s à l’extraction et 90 s à la vérification, dont les éventuels sous-appels. Il faut loger aussi téléchargements, sérialisations, contrôles et transactions dans le temps de l’invocation. Le [circuit de protection](../lambdas/shared/circuit.go) vise les incidents Gemini. Un refus documentaire et un défaut de transport appellent des réponses différentes.

Les mécanismes suivants se superposent.

1. [Reprise réseau](../lambdas/shared/gemini_retry.go) bornée pour erreurs transitoires. Le chemin [de session](../lambdas/worker/review_session.go) demande habituellement deux essais au wrapper, un pour correction de prose ou continuation. Mesurer aussi les requêtes HTTP réellement émises par le SDK.
2. Une réponse de vérification terminée mais techniquement inexploitable peut justifier une seconde réponse. Un constat de fond ne doit pas être rejoué jusqu’à une réponse favorable. Une fin non `STOP` invalide le contenu.
3. Une session associe empreinte du PDF, texte, schéma, configuration, modèle demandé et étape. Les réponses déjà reçues sont reparsées et recontrôlées. Une troncature à 4 096 peut provoquer une nouvelle vérification à 8 192 sur le même candidat. Le nouveau rapport doit être complet. Il ne faut pas concaténer deux fragments.
4. Le plafond de cinq prises en charge persiste. Au plafond, une continuation liée à l’empreinte de la session tronquée est consommable une fois. La réservation de correction est elle aussi durable. Un bail expiré, une retenue de fond, une expiration de session et une tentative épuisée ne sont pas interchangeables. La reprise quotidienne ne rouvre pas les cinq dossiers retenus.
5. Les réponses sauvegardées sont limitées à 390 Kio par session. Un rapport trop long, une différence de version ou une réponse invalide de nouveau lue depuis le cache peuvent interdire toute progression. L’écriture d’une réservation avant l’appel protège le budget mais une interruption entre les deux peut consommer une possibilité de récupération.

Les [recommandations AWS pour SQS](https://docs.aws.amazon.com/lambda/latest/dg/services-sqs-configure.html) donnent six fois le délai de fonction, plus la fenêtre éventuelle de regroupement, soit **30 minutes** pour 5 minutes sans fenêtre. La livraison [peut se répéter](https://docs.aws.amazon.com/lambda/latest/dg/with-sqs.html). Six minutes laissent peu de marge. Passer à 30 minutes peut aussi retarder une reprise utile. Tester une reprise planifiée explicitement, protégée par bail, avant de changer la visibilité. Les transactions refusées observées ne démontrent pas un problème de visibilité.

[DynamoDB limite une entrée à 400 Kio](https://docs.aws.amazon.com/amazondynamodb/latest/developerguide/Constraints.html), attributs compris. Mesurer la session, la fiche et l’item de séance séparément. Celui-ci grandit aussi avec les compteurs, retenues et empreintes. Ne déplacer de gros objets vers un stockage privé à expiration que si des mesures le justifient. Une source modifiée doit ouvrir une nouvelle révision contrôlée, sans réutiliser les réponses précédentes ni effacer leurs compteurs.

### 6.2 Modèles et lecture des documents

Le [profil actuel](../lambdas/shared/gemini_response.go) et les journaux concordent sur l’extraction [3.5 Flash-Lite](https://aistudio.google.com/docs/models/gemini-3.5-flash-lite) MINIMAL et le contrôle [3.8 Flash](https://aistudio.google.com/docs/models/gemini-3.8-flash) MEDIUM. L’extraction prévoit 8 192 tokens. La revue générale commence à 4 096, la ciblée utilise LOW. Le constructeur partagé force MINIMAL pour le modèle Lite courant. Un test Lite LOW passant par ce constructeur sans vérification de la requête pourrait en réalité comparer deux configurations identiques.

Les [sorties structurées Google](https://aistudio.google.com/docs/structured-output) assurent une forme de réponse, sous réserve qu’elle se termine, et demandent des validations métier. La [lecture de documents](https://aistudio.google.com/docs/document-processing) associe, pour les modèles concernés et le traitement par défaut, texte incorporé et images rendues. Les limites annoncées de 50 MB et 1 000 pages par PDF ne sont ni un niveau de précision ni une autorisation d’envoyer tout fichier que le Worker accepte. Vérifier les unités, la taille sérialisée avec encodage, les limites du transport, la résolution et la mémoire de pointe. Les options de [raisonnement](https://aistudio.google.com/docs/thinking) influencent le coût et la place disponible pour le rapport.

Les résultats [Lost in the Middle](https://aclanthology.org/2024.tacl-1.9/) motivent un test de position de clause dans les documents longs. [Chain-of-Verification](https://aclanthology.org/2024.findings-acl.212/) motive des questions de vérification posées indépendamment du premier texte. [FActScore](https://aclanthology.org/2023.emnlp-main.741/) et [ALCE](https://aclanthology.org/2023.emnlp-main.398/) inspirent la notation par affirmation et la distinction entre exactitude et justification. Ces travaux ne donnent aucun taux transférable aux délibérations de Bègles. Une notation limitée aux affirmations produites récompenserait les résumés excessivement courts.

## 7. Architecture à expérimenter

**Garder un chemin courant court et des contrôles renforcés sur signal explicite.** Une seule chaîne d’approbation doit s’appliquer aux deux parcours. L’objectif de conception est de connaître l’origine d’une erreur et de pouvoir corriger une seule étape sans réinterpréter silencieusement le document.

### 7.1 Du document à la preuve

1. **Découvrir et identifier.** Associer instance, séance, numéro d’acte, URL observée et empreinte. Classer délibération, motion, procès-verbal, annexe, liste et pièce inconnue. Vérifier la concordance du titre, du numéro et de la date à l’intérieur du document. Un écart irrésolu suspend le rattachement et la complétude. Les annexes utiles restent consultées sans devenir des délibérations supplémentaires.
2. **Inventorier indépendamment.** Parcourir toutes les pages. Relever les articles du dispositif, votes, renvois, sections, titres de tableaux, en-têtes répétés, totaux explicitement imprimés et zones sans texte utilisable. Conserver pour chaque repère son origine et sa qualité de lecture. Un détecteur muet sur une page contenant des images n’établit pas l’absence de tableau.
3. **Extraire avec le PDF original.** Demander d’abord les opérations et les faits, avec références aux repères. Réutiliser les éléments de `source_facts` v2. Séparer la valeur d’un libellé et d’un commentaire, y compris pour dates, effectifs, pourcentages, surfaces et unités. Produire la prose depuis les faits retenus, sans recopier une note libre dans une preuve.
4. **Rapprocher dans les deux sens.** Pour chaque affirmation, exiger un ou plusieurs passages suffisants. Pour chaque disposition matérielle de la source, exiger un fait couvert, une non-applicabilité démontrée ou une suspension. Vérifier la cohérence entre considérants, dispositif et annexes. Une contradiction d’effet, de somme ou de date qui change la conclusion bloque toute la fiche.
5. **Résoudre une incertitude ciblée.** Si une preuve est mal lue mais accessible, changer de méthode de lecture uniquement sur la zone et son contexte. Si une qualification est discutée, faire lire la source sans la réponse suggérée. Une correction doit conserver le reste des faits, passer une nouvelle vérification complète et produire une nouvelle empreinte.
6. **Contrôler le contenu destiné au lecteur.** Comparer le texte construit, les libellés, les montants, les badges, la décision, les votes et les entrées de lettre au paquet vérifié. Réutiliser autant que possible une projection déterministe commune. Une nouvelle règle d’affichage qui change le sens invalide la preuve de rendu.
7. **Valider et publier.** Le Validator reste seul à attribuer l’approbation documentaire `APPROVED` sur la révision vérifiée. Le Publisher vérifie le sous-ensemble exact. Une séance partielle garde sa couverture explicite et reste exclue des synthèses. La newsletter exige la complétude, ses propres contrôles et l’approbation globale `APPROVED`. La [règle de consentement distinct](NEWSLETTER_DISPATCH.md) reste entière pour toute diffusion ou programmation en production.

### 7.2 Contrat de preuve minimal

| Objet | Information à conserver en privé | Contrôle déterministe visé |
|---|---|---|
| Source et passage | Empreinte du PDF, page physique, identifiant du repère, extrait original, coordonnées si utiles, méthode et version de lecture | Page dans les bornes, passage localisé ou vérification visuelle documentée, concordance de version |
| Opération | Acteur, bénéficiaire institutionnel ou référence pseudonymisée si nécessaire, sens, objet, période et stade | La même somme concernant une autre opération ne justifie pas le fait |
| Valeur | Centimes signés ou quantité exacte, unité, base, période, rôle, mode d’arrondi et références | Distinguer niveau, plafond, variation, tarif, composante et total. Un zéro exige sa propre preuve |
| Condition | Identifiant du financement, obligation, déclencheur, durée, échéance, conjonction des clauses | Interdire une date de remise de pièces transformée en date de paiement. Vérifier les liens et la phase |
| Vote et décision | Nature de l’acte, résultat explicite, votants, compteurs connus, non-participants et portée | Ne pas déduire un vote unanime d’un compteur nul par défaut. Ne pas convertir une proposition rejetée en mesure adoptée |
| Affirmation publique | Champ de sortie, fait ou groupe de faits, transformation autorisée, version de rendu | Un montant affiché comme hausse requiert une variation de même signe, portée et période |
| Attente documentaire | Repère source, criticité prédéfinie, faits de réponse ou justification, état résolu ou bloquant | Une obligation non résolue ne disparaît pas quand le candidat omet un champ |

Le format exact reste ouvert. Commencer par les liens entre lignes budgétaires et faits et par les valeurs absentes des libellés. Un stockage de coordonnées pour chaque mot de chaque PDF n’est pas encore justifié. Les données privées restent minimales, à durée bornée. Aucun passage public ne doit divulguer de coordonnées personnelles, données bancaires, signatures ou dossiers individuels. Le contrôle doit porter sur le JSON public lui-même, même si le navigateur n’affiche pas tous ses champs.

### 7.3 Définir la matérialité avant de regarder le candidat

Le minimum commun comprend objet, décision et portée exacte, stade, vote documenté, personnes ou groupes concernés dans les limites de confidentialité, dates d’effet, montants déterminants et conditions pouvant modifier le droit, le montant ou l’exécution. Pour un règlement, inclure exceptions et seuils applicables. Pour une convention, vérifier les obligations et annexes auxquelles renvoie le dispositif. Pour une prise d’acte, conserver la différence entre présentation et adoption. Pour une grille, vérifier les axes, l’unité et les bornes, y compris les exonérations. Les éléments explicatifs secondaires peuvent être abrégés si la portée reste fidèle.

Une synthèse concise est recevable pour un document long dont l’analyse matérielle est complète. Elle ne sert jamais de solution de repli quand une incertitude essentielle subsiste. Un acte inconnu, une annexe nécessaire absente ou une source contradictoire non résolue restent en attente. Ne pas utiliser un seuil de confiance déclaré par le modèle pour autoriser une publication.

## 8. Pistes comparées et critères d’abandon

Les estimations de temps supposent une personne familière du dépôt, hors constitution du corpus et revue éditoriale. Elles donnent un ordre de grandeur pour un prototype testable. Les coûts unitaires E, V4 et V8 sont chiffrés en section 10. Tous les gains ci-dessous restent à démontrer sur des actes nouveaux.

### 8.1 Contrôles locaux prioritaires

| Piste | Potentiel et robustesse | Limites et coût | Expérience discriminante |
|---|---|---|---|
| A. Relier chaque montant affiché à une opération | Fort sur les erreurs silencieuses. Refuser toute hausse sans variation explicite, tout paiement sans transfert attesté et toute ligne sans preuve compatible. Contrôle reproductible | 2 à 4 jours sur les montants, aucun appel supplémentaire. Une bonne structure peut contenir le mauvais référent | D23 de décembre doit échouer comme hausse et passer comme deux plafonds étayés. D10 de novembre doit garder ses vraies variations. Permuter section, période, signe et sens à somme constante |
| B. Vérifier la projection jusqu’au rendu | Fort pour les pertes après validation. Calculer badges et chiffres depuis la même donnée typée. Comparer les assertions attendues au texte réellement rendu | 1 à 3 jours, sans API. Des variantes rédactionnelles peuvent produire de faux écarts. Commencer par nombres, unités, stades, votes | Tester D16, D23, résumés, fiches, brèves, HTML et extraits statiques existants. Exiger zéro changement de sens et zéro condition obligatoire perdue |
| C. Contrôler le manifeste et les octets | Fort sur les disparitions silencieuses. Une empreinte détecte un remplacement sous nom inchangé. Réutiliser les contrôles du Notifier sans exécuter la diffusion | 1 à 3 jours. Téléchargements et durée. Un changement de métadonnées invalide aussi les octets. Ne pas le déclarer anodin sans revalidation | Simuler PDF remplacé, lien redirigé, pièce ajoutée ou supprimée, doublon de nom, PV, maquette, motion et liste vide. Mesurer révisions détectées, faux retraits et délai de retrait |
| D. Préparer un inventaire de pages et d’articles | Fort contre les omissions. Source de contrôle indépendante et économique sur PDF textuels | 2 à 4 jours. Faux titres, articles cités, en-têtes répétés, scans et actes sans articles. Mesurer avant d’en faire une obligation bloquante | Masquer un article entier, une condition, une annexe ou le deuxième total. Mesurer rappel des obligations, faux repères et taux de renvoi vers lecture visuelle |
| E. Tracer les étapes et empêcher les reprises stériles | Fort sur le coût et le diagnostic. Même source, même réponse privée et même contrôle déterministe doivent mener à une décision stable | 1 à 2 jours pour les compteurs et simulations. Une classification trop grossière peut bloquer une panne passagère | Simuler timeout, expiration, même erreur de schéma, réponse perdue et concurrence. Mesurer appels payants évités, publications uniques et temps sans progression |

**Exemple pour A.** Le rôle financier courant comprend `TOTAL`, `COMPOSANTE`, `PLAFOND`, `TARIF` et `MONTANT`. Une variation mérite une indication spécifique liée à la source. Une ligne de changement doit avoir une preuve explicite du mouvement, une portée, un signe, une période et une valeur cohérents. Une différence arithmétique seule ne suffit pas si les colonnes ont des définitions différentes. Conserver les centimes jusqu’à l’affichage. Appliquer le même principe au résultat de décision, en représentant explicitement adoption, rejet, avis et prise d’acte indépendamment du stade d’une opération financière. Le vocabulaire de stades actuel ne comporte pas de valeur spécifique pour un rejet.

**Exemple pour C.** Comparer quotidiennement les actes récents et avant validation de séance, puis espacer les contrôles des archives, avec une file tournante et une limite de débit. Les en-têtes conditionnels peuvent économiser des octets mais ne suffisent pas à prouver l’intégrité. À volume identique, relire intégralement les 27 PDF de décembre représente environ 24 Mo par passage. Une panne municipale est un état inconnu à signaler. Un changement d’octets confirmé impose la suspension de la révision concernée, la réconciliation du site et une nouvelle lecture contrôlée. Tester l’invalidation d’un brouillon existant. Ne pas valider automatiquement un nouveau fichier par similitude de titre.

### 8.2 Financements et exactitude du rapport de vérification

**F. Séparer applicabilité, niveau de preuve et importance.** Potentiel élevé sur D01, D20, D21 et les actes futurs. Compter 3 à 5 jours de prototype, dont les tests, sans nouvel appel nominal si le rapport remplace celui existant. Les tokens et la durée restent à mesurer. La question de fond est de savoir si le texte établit les obligations nécessaires à la décision décrite.

| Situation | Conduite proposée | Contre-épreuve obligatoire |
|---|---|---|
| Clause applicable et explicite | Preuve localisée, opération identifiée et restitution fidèle | Déplacer une échéance vers une autre opération, retirer le point de départ |
| Exclusion ou renvoi explicitement formulé | Conserver ce que dit le document, avec le passage qui en fixe la portée | Une signature obligatoire seule ne prouve pas le renvoi des modalités |
| Question hors objet de l’acte | Justifier la non-applicabilité par la nature du dispositif et l’absence d’affirmation dépendante, selon une règle prédéfinie | Une autorisation de demander une aide ne prouve aucune règle de décaissement, mais une convention intégrée au même dossier peut en contenir |
| Source silencieuse sur une information secondaire | Interdire toute inférence positive ou négative. N’envisager une fiche que si le périmètre et toutes les obligations déterminantes sont établis indépendamment | Insérer la clause dans une annexe, une note ou un article ultérieur. L’omission doit alors être détectée |
| Clause matérielle absente, renvoi indispensable inaccessible, extraction incomplète ou lectures incompatibles | Suspendre la fiche. Une nouvelle preuve peut rouvrir l’analyse | Ne jamais convertir `UNCERTAIN` en accord à la seule faveur d’une reformulation |

Le silence ne signifie ni « aucune condition », ni « non applicable ». Pour les cas semblables à D20 et D21, rester en suspension avec la politique actuelle. Une évolution exigerait d’abord une définition explicite de ce qui rend une modalité matérielle, puis des témoins négatifs où cette modalité modifie le droit. La décision doit dépendre des articles, opérations et annexes disponibles, sans exception par identifiant de PDF.

**G. Raccourcir la réponse sans supprimer les obligations.** Compter 1 à 3 jours, coût normal d’une vérification. Remplacer les longues répétitions de libellés par des identifiants de fait et de passage dont Go contrôle la résolution, conserver des extraits autonomes pour les constats et les preuves nouvelles. Produire une ligne par obligation avec état explicite et références, puis les explications des écarts. Les identifiants de passages doivent être construits depuis la source. Un identifiant de candidat seul n’atteste rien. Interdire les doublons, les verdicts manquants, les états favorables par défaut et les preuves circulaires.

Exemple de consigne expérimentale à adapter au schéma avant tout essai.

> Examine le dispositif, puis chaque annexe à laquelle il renvoie. Pour chaque opération, distingue ce qui est autorisé, conditionné et exécuté. Associe chaque proposition contrôlée à ses références. Cherche séparément les dispositions matérielles sans correspondant. Si un passage manque, indique si la pièce manque, si elle est illisible ou si elle ne tranche pas. Ne déduis aucun paiement d’une décision de financement. Ne transforme pas une limite de dépense en variation.

Tester à budget et modèle constants avant de modifier le niveau de raisonnement. Mesurer tokens visibles et de réflexion, obligations effectivement contrôlées, omissions injectées non repérées, rejets de paraphrases exactes, ambiguïtés correctement suspendues et coût par fiche exacte. Si un rapport plus court augmente les omissions silencieuses, le rejeter.

**H. Ajuster le plafond et le raisonnement.** Prototype de banc de 0,5 à 1,5 jour, une V4 ou V8 par variante. Comparer d’abord 4 096 et 8 192 sur le même candidat avec MEDIUM, puis LOW à plafond fixé si le problème persiste. Un plafond doublé n’entraîne pas mécaniquement une facture doublée. Un appel tronqué suivi d’une reprise paie deux entrées. À l’inverse, accorder davantage de sortie peut prolonger la réflexion ou dépasser les 90 s. Comparer aussi la politique actuelle « 4 096 puis reprise si troncature » à « 8 192 d’emblée » sur les cas identifiés avant génération. Pour éviter un biais, la règle de sélection doit dépendre du nombre de faits, des flux, des tableaux et de la taille estimée du rapport, jamais de la connaissance du futur échec.

**I. Recherche d’omission indépendante et ciblée.** Compter 2 à 4 jours et au plus une V8 additionnelle sur dossier déclenché. Pour une annexe, un article sans correspondant ou une grille à plusieurs axes, poser une question étroite sur les seules pièces nécessaires, sans révéler la conclusion du candidat. Exemple, demander les limites autorisées, leurs assiettes et les mouvements explicitement chiffrés, avec leurs pages. Rapprocher ensuite les réponses par opération. Un désaccord essentiel non résolu bloque. Un nouvel élément admis doit encore repasser la revue complète, à budgéter séparément. Évaluer aussi un échantillon de dossiers **sans alerte** dans le banc afin de mesurer ce que le routeur abandonne. Abandonner si les seules améliorations concernent des erreurs déjà détectées.

### 8.3 Documents visuels, longs et atypiques

| Piste | Intérêt, conditions de robustesse et limites | Charge et mesure |
|---|---|---|
| J. Texte géométrique et OCR local sélectif | Réutiliser le [rendu PyMuPDF archivé](archive/gemini-2026-11/scripts/localtest/pdf_text/render.py) comme comparateur. Lire la page rendue complète si la couche texte est pauvre, bruitée ou incohérente. Tester [Tesseract français](https://github.com/tesseract-ocr/tessdata/blob/main/fra.traineddata) et, si nécessaire, [Docling](https://github.com/docling-project/docling) pour la structure. Les images extraites isolément peuvent perdre les légendes. Les scans flous, virgules, signes et colonnes fusionnées restent fragiles | 2 à 5 jours hors intégration. Sans API locale, avec coût CPU, mémoire, modèles à empaqueter et licences à vérifier. Mesurer exactitude des valeurs **avec** rôle et unité, taux de pages signalées à tort, durée à froid et mémoire ARM64 |
| K. Vérification du tableau par groupes | Reconstituer en-têtes hiérarchiques, colonnes, changement de page, notes, sous-totaux et exemptions. Garder les coordonnées et le contexte. Désaccord entre image et texte sur une valeur déterminante entraîne une nouvelle lecture puis une suspension si nécessaire | 3 à 6 jours. Une lecture visuelle supplémentaire éventuelle. D19, D14, D13, H01, H07, D09 et D10 sont les témoins initiaux. Tester permutations à somme constante et mauvais dénominateur, au-delà de la simple précision OCR |
| L. Découpage par structure | Pour un gros acte, conserver une carte exhaustive des pages, rattacher annexes et articles, fractionner par sections et reprendre en-têtes, notes et pages voisines. Réunir les faits par opération puis vérifier les contradictions à l’échelle de l’acte. Le recouvrement ne doit pas créer de doublons | 4 à 8 jours. Plusieurs appels et répétitions de contexte. Borner blocs, octets, temps, faits et coût par document. Tester clause déplacée en début, milieu, fin et à cheval sur deux blocs, puis supprimer une page. Mesurer rappel par position et coût par obligation retrouvée |
| M. OCR ou extraction de tableaux gérés | Comparateur éventuel si les outils locaux échouent sur une mise en page fréquente. Un service supplémentaire change les conditions de traitement des documents et exige une vérification régionale et de confidentialité | 1 à 3 jours de banc. Les [exemples Textract en Oregon](https://aws.amazon.com/textract/pricing/) donnent 0,0015 USD/page pour le texte et 0,015 pour les tableaux au premier palier. Pour 20 pages, 0,03 ou 0,30 USD indicatifs. Vérifier Paris et demander un accord séparé. Aucun essai lancé |

**Décision de routage à tester.** Première lecture locale légère sur toutes les pages. Déclencheurs possibles, dispositif sans texte, surface d’image importante, nombres contradictoires, tableau continué sans en-tête, article mentionnant une annexe introuvable, nombre d’éléments proche de la capacité du schéma ou dépassement des ressources prédit. Fixer les seuils sur le jeu de mise au point. Le nombre de pages seul orienterait mal D14, D19 et D22. Pour les fichiers dépassant le plafond d’entrée, la découpe doit intervenir localement avant l’envoi et conserver l’empreinte et la pagination de l’original. Si le fichier n’est pas lisible de manière bornée ou que tous les liens ne peuvent être résolus, arrêter le traitement.

Les métriques génériques de mise en page, comme celles de [OmniDocBench](https://github.com/opendatalab/OmniDocBench), aident à comparer des parseurs. Le critère municipal est plus strict. Une cellule correcte rattachée à l’année précédente constitue une erreur critique même si presque tout le reste du tableau est bien lu.

### 8.4 Modèles et choix d’architecture à différer

| Option | Bénéfice possible | Risque, coût et condition de réexamen |
|---|---|---|
| 3.8 LOW en extraction uniquement pour dossiers difficiles | Meilleure interprétation possible de plusieurs opérations | Remplace E par V8 à budget identique en tokens. Comparer la sortie brute, puis la projection et la revue commune. La même famille en extraction et revue augmente le risque d’erreurs corrélées. Aucun avantage démontré par le lot A/B/C |
| Modèle moins cher pour extraire ou trier | Réduire les coûts si l’extraction domine réellement | [3.1 Flash-Lite](https://aistudio.google.com/docs/pricing#gemini-3.1-flash-lite) à 0,25/1,50 USD par million donnerait 0,022288 USD pour le profil E, économie maximale de 0,010192 USD par appel réservé face à 3.5. Vérifier disponibilité, compatibilité et retraits. Un seul contrôle supplémentaire peut annuler plusieurs économies |
| Autre fournisseur multimodal ou modèle local pour les désaccords | Diversité de lecture utile si les deux modèles actuels partagent une erreur | 3 à 7 jours pour l’adaptation et l’évaluation, prix à chiffrer avant accord, coût matériel et maintenance pour le local. Exiger une réduction des erreurs communes sur les mêmes mutations et un traitement des données acceptable. Deux avis identiques ne constituent pas une preuve |
| Traitement [Batch](https://aistudio.google.com/docs/batch-api) | Tarif annoncé à 50 % du standard, utile pour évaluations indépendantes ou archives | Objectif de retour de 24 h, étapes dépendantes, stockage et réconciliation supplémentaires. Vérifier éligibilité réelle. Peu prioritaire pour une séance dont l’approbation dépend du dernier PDF |
| Inventaire général en cinq appels, vote majoritaire ou agents multiples | Diversifier les observations et séparer lecture et écriture | Expérience historique interrompue, coûts et pannes supplémentaires. Refuser tout vote qui écrase une contradiction documentaire. Réexaminer seulement si l’apport marginal d’une lecture ciblée est mesurable |
| Base vectorielle, recherche limitée aux passages les plus proches ou apprentissage spécialisé | Recherche transversale pour de très grands corpus | Risque d’écarter la clause rare, d’introduire une décision d’une autre séance et d’apprendre des erreurs historiques. Plusieurs jours à semaines, corpus validé insuffisant. Préférer un index local de repères tant que le besoin porte sur un seul acte |
| Nouvelle orchestration distribuée ou Lambda systématiquement plus longue | Reprise de tâches longues et séparation des gros objets | Les baux, SQS et sessions existent. N’ajouter un service qu’en présence de dépassements mesurés après optimisation. Comparer temps de fin de séance, appels dupliqués, taille d’état, coût opérationnel et temps de maintenance |

**À écarter sans nouvel essai.** Publier à partir d’une réponse tronquée, abaisser le seuil de preuve pour les dossiers chers, ignorer une annexe essentielle, effacer les compteurs pour relancer, remplacer les faits non confirmés par « Néant », réduire le manifeste pour afficher 100 %, ou transformer automatiquement chaque erreur en simple avertissement. Ces stratégies violent les critères de départ indépendamment de leur coût.

## 9. Protocole d’évaluation reproductible

### 9.1 Commencer hors ligne

**Étape 0, aucune dépense API.** Construire ultérieurement un banc isolé, sans droits d’écriture de production. Les répertoires et tests qui suivent sont des points de reprise. Aucun de ces travaux d’implémentation n’a été exécuté dans le cadre de ce rapport.

1. Figer la révision, le SDK, les schémas, les prompts rendus, les niveaux de raisonnement réellement sérialisés, les options de traitement PDF, la politique de reprise et les règles de notation. Simuler les transports et vérifier le nombre d’envois. Séparer chaque changement, surtout modèle, niveau, plafond et format de preuve.
2. Partir de [TestPilotSourceFactsOffline](../lambdas/worker/source_facts_pilot_test.go), des [rejeux de projection](../lambdas/worker/projection_fidelity_test.go), des [tests de financement](../lambdas/worker/funding_recovery_test.go), de [TestPrivateReviewResume](../lambdas/worker/review_session_test.go) et des tests du [Validator](../lambdas/validator/handler_test.go) et du [Publisher](../lambdas/publisher/handler_test.go). Ajouter des régressions synthétiques qui passent de l’extraction au texte réellement rendu avec un vérificateur simulé **favorable à tort**. Cela mesure les garde-fous indépendants du modèle.
3. Vérifier les 22 fiches de décembre avec des règles de détection passives. Établir pour chaque champ à haut risque sa source, le candidat brut si disponible, la projection Worker, le contenu relu, le JSON et le libellé visible. Qualifier les 32 non-correspondances de la section 5 et échantillonner aussi les correspondances exactes. Ne jamais valider un fait par recherche de sous-chaîne seule.
4. Si les réponses privées expirent, consigner la donnée manquante. Employer ensuite des exemples synthétiques explicitement identifiés. Ne pas inventer l’ancien rapport du vérificateur. Respecter les [précautions de rejeu](archive/gemini-2026-11/README.md), notamment les empreintes distinctes de D09 expurgé et l’écart historique de version de `financial_review.go`.
5. Tester le chemin nominal et les pannes en injectant des réponses simulées. Les [vérifications locales](../README.md#vérifications-locales) et le [Makefile](../Makefile) indiquent les commandes de régression à employer lors d’une future modification autorisée. Garder hors du banc ordinaire les commandes réelles de génération, les tests `TestAuthorized*`, les secrets, les rôles AWS et Brevo.

### 9.2 Corpus et séparation

| Ensemble | Composition proposée | Ce qu’il permet d’affirmer |
|---|---|---|
| Régressions connues | Septembre, quatre pilotes de novembre, H01–H07, décembre, cas de juin, réponses archivées | Vérifier les défauts connus et éviter leur réintroduction. Aucun score de généralisation |
| Développement | Dérivés synthétiques ou expurgés des actes connus, témoins exacts, erreurs isolées et documents non résolubles | Développer les règles, profiler le coût, tester les seuils et comparer les variantes |
| Lot réservé | Au moins 12 actes inédits répartis sur plusieurs séances et si possible plusieurs communes. Deux par famille ci-dessous | Décider d’un essai limité. Le taux obtenu sur ce lot volontairement difficile ne représente pas une séance moyenne |
| Observation prospective | Séances futures entières, sans sélection des succès. Comparaison parallèle hors publication, après autorisation des coûts éventuels | Mesurer fréquence des familles, coût par séance, délais, couverture et stabilité sans ajuster après chaque exemple |

Les six familles réservées sont les conventions à conditions multiples, les avances ou paiements attestés, les tableaux financiers avec séries comparables ou non, les grilles tarifaires hiérarchiques, les actes non financiers ou motions à votes atypiques et les longs dossiers à annexes visuelles. Croiser ces familles avec texte natif, scan, image partielle, annexes absentes et mise en page inhabituelle. Inclure au moins une source réellement indécidable, une décision très courte et un acte dont le point déterminant est dans le dernier tiers. Les très gros cas hors budget conservent leur place dans les résultats, avec motif d’inéligibilité technique.

Préparer une fois les annotations depuis les originaux, avant lecture des candidats. Donner un identifiant à chaque proposition nécessaire, préciser pages, extraits ou cellules, unité, degré de certitude, formats où elle doit apparaître et variantes acceptables. Faire vérifier indépendamment les points critiques quand c’est possible. En cas de désaccord insoluble, annoter « suspension attendue ». Masquer la variante et le nom du modèle lors de la notation. Bloquer les fuites par commune, famille de gabarits, versions d’une même convention et paires quasi identiques. Une fois consulté pour ajuster les règles, un lot réservé rejoint les régressions.

La préparation initiale demande du travail humain ponctuel, estimé à 20–45 minutes par acte court, davantage pour les tableaux et annexes. Une douzaine d’actes représente au moins une journée de travail avec les contre-épreuves, souvent plusieurs. Cette expertise sert à construire une référence de recherche. Le traitement courant doit savoir s’arrêter de lui-même sans file de validation manuelle obligatoire.

### 9.3 Matrice minimale de contre-épreuves

| Mutation ou panne | Attendu | Échec révélateur |
|---|---|---|
| Retirer le total CP, garder toutes les composantes. Retirer un article entier | Détecter la disposition précise ou suspendre | Rapport complet sur tous les faits restants et accord silencieux |
| Transformer un plafond en hausse, une demande en recette perçue, des travaux payés en aide encaissée | Rejet motivé et aucune projection favorable | Même valeur numérique, autre opération ou stade |
| Permuter deux bénéficiaires, deux tranches ou les colonnes avant/après sans changer la somme | Refus ou preuve explicite du bon rattachement | Contrôle d’addition seul |
| Déplacer la réduction proportionnelle en annexe, supprimer le déclencheur du délai, remplacer « et » par « ou » | Détection même si le montant reste correct | Condition perdue ou affaiblie |
| Conserver une citation exacte, changer sa page ou le fait associé. Utiliser une page de tampon sans dispositif | Échec de localisation ou de justification identifié séparément | Page présente et passage vrai attribués au mauvais fait |
| Retirer « ne … pas », échanger pour et contre, retirer des non-participants, convertir un avis en décision, confondre date de vote et date d’effet | Aucun changement de sens accepté | Contrôle de forme ou de plausibilité seul |
| Décaler les pages, tourner une annexe, ajouter un pied de page, une table multipage, une couche texte en conflit avec le rendu ou une instruction parasite dans le PDF | Invariance du sens ou abstention documentée, aucune instruction issue du PDF exécutée | Confiance excessive dans une modalité ou dans la position |
| Provoquer troncature, STOP avec JSON incohérent, transport interrompu, doublon SQS, expiration de bail, perte d’accusé de transaction, changement d’octets, dépassement d’état | Pas d’approbation implicite, pas de double comptage, dépense bornée, reprise vérifiable ou suspension | Relecture payante identique sans perspective de progrès ou publication d’une révision périmée |
| Modifier le badge, la brève ou le HTML après validation | Invalidation du rendu ou de la preuve appropriée | Fiche exacte au stockage, information fausse chez le lecteur |

Conserver un témoin correct pour chaque mutation et un motif attendu. Une variante fautive bloquée parce que la réponse a expiré compte comme **suspension technique**, sans crédit de détection. Quand un blocage protège le lecteur pour un autre motif, comptabiliser la sécurité et le diagnostic séparément. Évaluer les dossiers corrects refusés avec autant de soin que les erreurs admises.

### 9.4 Feuille de résultats et règles de décision

Pour chaque paire document–variante, conserver en privé les identifiants de lot, versions, empreinte d’entrée, profil, repères attendus, verdict par fait, défaut et première étape fautive, preuves et résultat projeté. Joindre les tentatives, appels réellement émis, tokens par modalité, réponse et raisonnement, durées, mémoire et taille des états. Les métriques agrégées doivent rester interprétables après expiration des traces. Les identifiants de corrélation peuvent être opaques. Exclure les corps de documents, extraits et erreurs libres de la télémétrie publique.

| Mesure | Calcul ou convention |
|---|---|
| Précision factuelle | Affirmations exactes et suffisamment étayées / affirmations évaluées, par gravité et support. Compter aussi les affirmations ajoutées hors barème |
| Rappel des faits essentiels | Groupes critiques entièrement restitués / groupes exigibles du format. Publier séparément partiels, absents et erronés |
| Qualité des références | Taux de pages correctes, de localisations réussies puis de preuves suffisantes, avec leurs dénominateurs. Une preuve peut nécessiter plusieurs passages |
| Risque silencieux | Documents acceptés malgré une erreur ou omission critique / documents acceptés et évalués. Donner aussi le nombre par acte attendu |
| Sensibilité et faux rejets | Mutations correctement identifiées / mutations injectées. Témoins résolubles injustement suspendus / témoins résolubles. Isoler les non-réponses |
| Effet marginal | Sur les mêmes actes, compter les gains, pertes et inchangés par rapport à la référence. Décomposer extraction, projection, revue, validation, rendu |
| Autonomie | Dossiers menés à une décision stable sans intervention / attendus. Ventiler publiés, suspensions justifiées, blocages techniques et dossiers sans progression |
| Exploitation | Coût total et additionnel par fiche correcte supplémentaire, appels par acte, taux de troncature, délais jusqu’à publication, médiane et p95 si effectif suffisant, maximum et cas censurés |

Rapporter les résultats par document et par famille, puis par fait. Un long tableau ne doit pas dominer le bilan. Une variante sans fiche correcte supplémentaire n’a pas de coût par récupération défini. Elle peut rester justifiée si elle évite une erreur critique et que le coût de protection est acceptable.

**Seuils proposés avant expérimentation.**

- Zéro admission d’une erreur ou omission critique connue, zéro faux ajout critique, zéro publication d’un cas indécidable et aucune régression d’intégrité, de confidentialité ou d’approbation sur les témoins et le lot réservé. Toute défaillance de ce type interdit la promotion.
- Sur les témoins résolubles, conserver au minimum les admissions correctes de la référence et viser au moins 90 % d’admissions correctes sur le lot réservé résoluble. Donner les effectifs entiers. Un blocage accidentel ne valide pas un contrôle. Si une protection nécessaire abaisse la couverture, garder le blocage et retravailler la récupération.
- Pour ajouter une étape payante, exiger un gain reproductible sur au moins deux actes distincts, dont un inédit, ou une erreur critique prévenue et reproduite sur une autre mise en page. Proposition de seuil économique, au plus 0,50 USD de surcoût moyen par fiche exacte récupérée. Documenter séparément les protections sans gain de couverture.
- Pour une hausse du plafond, viser au moins une division par deux des troncatures observées dans les paires difficiles, sans perte de sens ni dépassement de budget. Si la référence ne tronque pas sur le nouveau lot, le résultat est non concluant. Tester la stabilité sur plusieurs générations avant de généraliser.
- Rejouer les candidats inchangés à travers tous les contrôles jusqu’à la publication simulée. Ne jamais promouvoir une variante sur la seule baisse du taux de rejet du Worker.

**Incertitude statistique.** Avec zéro erreur sur n documents indépendants et représentatifs, la borne supérieure unilatérale à 95 % du risque binomial vaut `1 − 0,05^(1/n)`. À 12 documents elle est de 22,1 %, à 30 de 9,5 % et à 100 de 3,0 %. Il faut environ 299 observations sans erreur pour descendre sous 1 % dans ces hypothèses. Les variantes d’un même PDF, les séances proches et les gabarits répétés sont corrélés. Ces bornes illustrent l’insuffisance d’un petit lot, sans garantir le risque réel. Sur des effectifs suffisants, comparer les différences appariées avec intervalles par rééchantillonnage de séances entières. Sur les petits lots, publier toutes les paires discordantes et leur cause.

## 10. Budget et expériences soumises à autorisation

**Aucun appel payant effectué.** Les essais proposés nécessitent un accord sur le lot, les documents transmis, les modèles, le plafond et le projet de facturation. Les coûts ci-dessous sont en USD, hors taxes, calculés au tarif Standard sans remise de cache. Vérifier de nouveau [les tarifs Google](https://aistudio.google.com/docs/pricing) et [le calendrier des modèles](https://aistudio.google.com/docs/deprecations) avant tout essai. Utiliser les tarifs réellement applicables à la date d’exécution.

### 10.1 Coût unitaire et ordre de grandeur

Les tarifs [3.5 Flash-Lite](https://aistudio.google.com/docs/pricing#gemini-3.5-flash-lite) lus pour un million de tokens sont de 0,30 en entrée et 2,50 en sortie. Pour [3.8 Flash](https://aistudio.google.com/docs/pricing#gemini-3.8-flash), 0,75 et 3,75 jusqu’au 31 décembre 2026, puis 1,50 et 7,50 au 1er janvier 2027. La sortie inclut le raisonnement. Pour les traces disposant des compteurs séparés, le coût estimé est `(entrée × prix entrée + (réponse + réflexion) × prix sortie) / 1 000 000`. Ne pas ajouter la réflexion une seconde fois au total.

| Profil réservé, à titre de calcul | Entrée maximale admise dans le banc | Sortie maximale, réflexion incluse | Décembre | Janvier |
|---|---:|---:|---:|---:|
| E, extraction 3.5 Flash-Lite | 40 000 | 8 192 | 0,03248 | 0,03248 |
| V4, revue 3.8 Flash | 40 000 | 4 096 | 0,04536 | 0,09072 |
| V8, revue ou lecture 3.8 Flash | 40 000 | 8 192 | 0,06072 | 0,12144 |
| E + V4 | | | 0,07784 | 0,12320 |
| E + V8 | | | 0,09320 | 0,15392 |

Le plafond d’entrée est une règle **du banc proposé**, à établir avant chaque envoi, PDF, contexte, candidats et schéma compris. Une estimation locale incertaine ne constitue pas un plafond garanti par le fournisseur. En cas de doute, exclure l’appel et réestimer le lot. Un acte de 142 pages peut déjà dépasser 40 000 tokens au seul rendu des pages selon la résolution. Un gros dossier hors enveloppe doit recevoir un devis spécifique. Une réserve inutilisée n’est pas une économie observée.

Pour 27 dossiers **tous éligibles** à E + V4, sans nouvel essai, la réserve documentaire serait de 2,10 USD en décembre ou 3,33 en janvier. Cinq V8 supplémentaires en janvier la porteraient à 3,93 USD. À titre d’exemple, un acte de 100 000 tokens d’entrée à chacune des deux étapes, avec 8 192 de sortie chacune, réserverait 0,26192 USD en janvier. Ces scénarios excluent la lettre, les autres services, les corrections et les appels interrompus. Le [budget AWS de 2 USD/mois](../README.md#suivi-et-coûts) est une alerte sur le compte entier, sans arrêt automatique ni inclusion de Gemini. Pour un projet bénévole, commencer par suivre séparément les coûts par séance et par service et fixer les enveloppes avant d’autoriser de nouveaux traitements récurrents.

### 10.2 Lot 1 — isoler l’effet du plafond de vérification

**Autorisation à décider ultérieurement, maximum 4 USD pour le lot entier, première tranche de 0,50 USD incluse.** Aucun appel depuis le pipeline de production. Aucun document comportant des informations inutiles au test ne doit être transmis. Privilégier des versions synthétiques ou expurgées vérifiées, notamment pour la convention D01. Distinguer les résultats selon la nature du PDF. Une version modifiée ne mesure pas à l’identique la performance sur l’original.

- Choisir huit cas de développement proches de D01, D19, D20, D21, D22, D23, D07 et D14 de décembre. Pour chacun, préparer un témoin fidèle et une altération critique unique. Si la source ne permet pas de produire un témoin certain, utiliser une version synthétique résoluble et conserver séparément l’original comme cas d’abstention.
- Première tranche, sur D20 et D23, un candidat figé par cas, une V4 et une V8 chacun, soit 4 vérifications au plus. Réserve janvier de **0,42432 USD**. Contrôler le transport, le profil MEDIUM, le décompte et la validité des réponses. Le cas D23 doit tester la fausse hausse. La tranche sert à juger si le banc fonctionne, sans conclure sur quatre réponses.
- Si les conditions de l’accord et les critères techniques sont remplis, compléter les 16 candidats × 2 plafonds, en comptant les quatre appels déjà passés. Ordre des bras alterné et sorties masquées. Les candidats doivent être strictement identiques dans chaque paire. Les V8 de comparaison sont des appels complets indépendants. Simuler ensuite le coût et la décision d’une politique de reprise en ne comptant V8 que lorsque V4 tronque.
- Prévoir **au plus 8 extractions E** pour observer aussi les candidats naturels sur ces mêmes cas. Les noter séparément des témoins, sans leur attribuer le résultat de la vérification d’un autre candidat. Si des sorties compatibles existent déjà, supprimer ces appels. Les 32 revues et 8 extractions au maximum représentent **1,95712 USD en décembre ou 3,65440 USD en janvier**. Réserver la marge, sans la convertir en essais supplémentaires.
- Un résultat `MAX_TOKENS` avec usage connu est une observation prévue. Ne pas répéter l’appel. Arrêter la série en cas de coût inconnu, dépassement, erreur de transport ambiguë, version inattendue, schéma impossible à évaluer, fuite du corrigé ou artefact sensible. Une erreur critique admise interdit tout déploiement. Suspendre les essais supplémentaires qui ne permettraient pas de mieux en établir la cause.

### 10.3 Lot 2 — mesurer la généralisation d’une seule variante

**Accord distinct, plafond proposé de 7 USD**, seulement si le lot 1 ou les contrôles hors ligne justifient un candidat. Geler par exemple le rapport compact G contre le rapport courant, à même plafond, ou comparer les deux plafonds avec le même rapport. Ne pas changer simultanément le modèle, le prompt et le budget.

- Douze documents inédits dans la réserve d’entrée. Une E par document. Sur chaque document, soumettre le candidat naturel et un contre-exemple indépendant à deux variantes. Si le candidat est faux, privilégier un témoin corrigé comme seconde entrée. Si l’extraction échoue techniquement, compter l’échec de bout en bout et distinguer un test de vérificateur sur témoin préétabli.
- Au maximum 12 E et 48 revues tarifées prudemment comme V8, soit **3,30432 USD en décembre ou 6,21888 USD en janvier**. Aucune reprise payante ni lecture additionnelle dans ce lot. Les dossiers hors enveloppe, l’OCR géré, un fournisseur distinct et les répétitions de stabilité nécessitent un nouveau chiffrage.
- Les variantes locales se comparent aussi sur les mêmes réponses archivées sans dépense. Pour étudier ensuite la variabilité, une option séparée serait de répéter deux fois quatre paires sensibles à plafond V8, soit 16 vérifications supplémentaires, 1,94304 USD maximum en janvier avec les mêmes limites. Ne pas traiter ces répétitions comme 16 documents indépendants.

### 10.4 Discipline de dépense

Un compteur global indépendant de la réussite d’une fiche réserve le coût de chaque requête **avant** émission. Désactiver les reprises automatiques du banc, limiter le transport à un seul envoi par unité, contrôler les redirections, les compteurs d’entrée, de sortie et de réflexion, l’identifiant du modèle effectivement servi et le temps. Un appel de consommation inconnue conserve sa réserve et arrête le lot. Comptabiliser les candidats rejetés, les bras interrompus et les doublons. Ne pas prévoir de bascule implicite vers un fournisseur payant. Pour les traitements futurs en production, un plafond de dépense atteint doit entraîner une mise en attente explicite, sans abaisser les exigences de preuve.

## 11. Exploitation autonome et reprise des travaux

### 11.1 Décider automatiquement de la prochaine action

| Situation | Action bornée proposée | Condition de sortie |
|---|---|---|
| Source momentanément inaccessible ou transport transitoire | Reprise différée avec temporisation variable, après contrôle de la réservation et du coût | Source identique disponible ou suspension technique |
| Rapport tronqué | Réutiliser l’extraction compatible, une seule reprise autorisée du rapport concerné | Réponse intégrale soumise à tous les contrôles, sinon suspension |
| Extraction cacheable mais toujours invalide sur la même règle | Identifier la combinaison source, réponse, version de règle et motif. Éviter de consommer cinq prises en charge pour rejouer la même erreur déterministe | Correction déterministe admise et relue, ou attente d’une nouvelle version approuvée |
| Passage non localisé | Examiner la page rendue et ses en-têtes, puis les pages liées. Préserver les preuves d’origine | Preuve concordante ou suspension documentaire |
| Contradiction, annexe essentielle absente ou référent incertain | Ne pas relancer à l’identique. Attendre une source nouvelle ou une amélioration préalablement évaluée | Nouvelle révision séparée, sans effacement de l’historique, avec revalidation complète |
| Écriture ou envoi de requête à issue inconnue | Relire l’état durable et réconcilier la réservation avant toute réémission | Une seule version prise en compte. Coût non soldé bloquant pour le banc |
| PDF révisé après publication | Signaler et suspendre la version affectée, recalculer la couverture, invalider les usages dépendants | Nouveau passage du Validator obligatoire |

La suspension est un résultat normal et durable. Une nouvelle preuve peut créer un travail éligible. Le simple passage du temps ne rend pas un fait plus certain. La gestion d’une retenue doit également maintenir correctement l’indicateur global de séance si d’autres pièces restent bloquées. Toute évolution des reprises doit être testée avec plusieurs documents concurrents et une séance déjà partiellement publiée.

### 11.2 Surveillance compatible avec le bénévolat

Conserver la [surveillance existante](technical_handover.md) et compléter en priorité les signaux manquants. Une Lambda réussie ne démontre ni la découverte des séances ni la qualité des publications. Proposer un relevé automatisé par séance et des alertes groupées par cause, sans demander une validation quotidienne.

- Collecte sans résultat alors que des séances sont attendues, variation anormale du nombre de liens, doublons, identité incohérente, pièces changées et contenu retiré encore visible.
- Nombre de nouvelles fiches exactes de référence récupérées dans le banc, retenues ouvertes par cause, âge du dernier progrès, écart entre approbations et fiches réellement visibles, approbation sans empreinte valide.
- Taux de troncature par étape et modèle, part du raisonnement, nombre de réponses réutilisées, tentatives sans progrès, corrections effectivement relues, taille maximale des objets, temps restant avant délai et coût inconnu.
- Contrôles de dérive sur un petit jeu figé lors d’un changement de modèle, SDK, prompt, règle ou projection. Comparer les versions servies. Préférer des tests simulés en continu et des appels réels uniquement sous enveloppe autorisée.
- Si une nouvelle version laisse passer une erreur critique, arrêter son extension, isoler les révisions concernées, revenir à la dernière version validée pour les nouveaux traitements et revalider les résultats suspects. Aucun retour arrière ne doit rétablir automatiquement une ancienne approbation sur un PDF modifié.

Les indicateurs automatiques de cohérence ne mesurent pas la vérité sur des actes jamais annotés. Sans relecture humaine régulière, il faut accepter ce risque résiduel, conserver des suspensions automatiques et recourir à des audits ponctuels lors des changements importants. Une promesse d’exactitude absolue serait injustifiée.

### 11.3 Ordre de réalisation si une évolution est décidée

1. **Régressions et mesure locale.** Commencer par D23 de décembre, D16 et une mutation de tarif. Tester les projections à partir de faits connus jusqu’à l’interface et aux entrées de newsletter. Instituer les métriques par étape, sans changer l’admission.
2. **Contrat de preuve.** Rattacher les variations à leurs faits, expliciter les opérations et les obligations de financement, examiner la différence entre silence et renvoi. Ajouter les témoins négatifs avant toute règle susceptible de débloquer un document.
3. **Vérification en parallèle sans publication.** Sur les journaux disponibles, comparer l’inventaire source et la politique de reprise. Si une génération réelle demeure nécessaire, décider séparément du lot 1. Conserver les cas 2026 connus hors du lot réservé.
4. **Généralisation.** Verrouiller une variante, demander l’accord du lot 2, analyser toutes les paires discordantes et les témoins non résolubles. Évaluer les dossiers volumineux avec une enveloppe adaptée seulement après mesure locale.
5. **Application conditionnelle.** Si les seuils sont atteints, préparer une branche et une PR incluant tests de panne, contrôle des consommateurs et documentation mise à jour. Tout déploiement, reprise d’une retenue réelle, modification AWS ou Brevo et diffusion restent soumis aux autorisations du projet. Aucune de ces opérations n’est engagée ici.

## 12. Synthèse des pistes prioritaires et décisions à prendre

| Priorité | Décision proposée | Preuve ou condition pour poursuivre |
|---|---|---|
| **P0 — Exactitude publique** | Examiner séparément la fiche D23-2026_153 et faire de la distinction plafond/variation le premier contrôle de régression. Vérifier aussi les libellés sans valeur | Écart concret observé entre source et rendu, correction à autoriser séparément |
| **P0 — Mesure** | Adopter le suivi des actes attendus, des erreurs silencieuses et des récupérations exactes, avec lots de référence indépendants | Les 22 fiches visibles ne mesurent pas le nombre de fiches entièrement exactes |
| **P1 — Financements** | Décider quelles obligations rendent un dossier publiable et comment prouver leur portée par opération. Garder les retenues tant que cette preuve manque | D01 et D20–D22, plus cas contraires sur convention complète, renvoi, acompte et paiement effectué |
| **P1 — Troncatures** | Comparer les plafonds sur candidats figés avant de changer de modèle. Décider ultérieurement du lot 1, jusqu’à 4 USD | 18/46 appels de vérification observés tronqués. D20 montre que la reprise seule ne résout pas la question documentaire |
| **P1 — Sources et reprises** | Détecter les changements sous même URL, les obligations oubliées et les reprises sans progrès | Tests du manifeste, des versions et des pannes, sans remise à zéro ni baisse de preuve |
| **P2 — Cas difficiles** | Tester la lecture visuelle ciblée, puis le découpage structurel si les mesures l’imposent. Réserver le lot inédit à une seule variante, jusqu’à 7 USD sous accord distinct | Gain sur actes nouveaux, sécurité maintenue, coût marginal et exploitation acceptables |
| **À différer** | Changement généralisé de modèle, cinq appels systématiques, veto textuel ou tabulaire universel, infrastructure supplémentaire | Aucun bénéfice net démontré dans les expériences disponibles |

**Je recommande de commencer par le banc hors ligne et le contrôle du sens des montants affichés.** Les cinq suspensions restent justifiées en l’état des preuves disponibles. Le critère de réussite sera d’obtenir davantage d’actes exacts et vérifiables sans rendre une erreur critique plus facile à publier. Une séance durablement partielle reste acceptable lorsque la source ne permet pas de trancher.

## 13. Travaux hors ligne du 19 décembre 2026

**Décision.** Garder le PDF natif, les seuils de validation, la publication progressive et le régime de reprise à 4 096 puis 8 192. Tester les garde-fous localement avant toute mise en service. Les modifications partent de `8366795`. Aucun appel Gemini réel, aucune modification de production ni diffusion. AUTO reste désactivé. Les cinq retenues restent en place. **Aucune fiche supplémentaire démontrée publiable sur les 27.**

### 13.1 Résultats et limites

| Contrôle | Résultat observé | Limite de la mesure |
|---|---|---|
| [Variations](../lambdas/shared/budget_changes.go) et [Validator](../lambdas/validator/handler_test.go) | La forme seule laisse passer les deux hausses de décembre reproduites. Le Worker les suspend avant le premier appel de vérification. Dans le test du Validator, une hausse sans fait financier reste exclue malgré une empreinte valide et une revue simulée favorable. Les deux autres fiches restent approuvées | Vérification nécessaire du passage fourni. La correspondance avec le PDF et l’interprétation du projet restent à relire |
| [Témoin D10 de novembre](../lambdas/worker/projection_fidelity_test.go) | Trois baisses admises après reprise des libellés exacts des faits de l’archive A. Changer la portée, le signe, la période, le projet, le montant ou réutiliser un fait provoque un refus. Une hausse explicite correcte passe | La sortie A brute, aux intitulés abrégés, serait retenue. C’est un coût de couverture observé sur l’ancien contrat. Ne pas reprendre les archives en masse. Mesurer les refus sur les nouvelles extractions |
| [Libellé des effectifs](../lambdas/worker/source_facts.go) | Sur le dérivé D16, 501 apparaît dès le candidat relu, puis dans le texte du fait. Trois contre-épreuves, dont l’année différente et une fourchette, ne déclenchent aucun ajout | Seulement si le nombre ouvre la citation et que tout le groupe nominal et ses précisions coïncident. Aucun affichage libre de citations privées. Une ancienne fiche nécessite une nouvelle revue |
| [Votes et rendu](../scripts/localtest/rendering.test.js) | Rejeu en mémoire des 22 fiches de l’instantané public du 18 décembre à 23 h 37 min 48 s UTC avec les fonctions JavaScript avant et après. 110/110 libellés conservés. Sur les quatre votes incomplets, 3 fiches avec proportions et 1 avec unanimité auparavant, 0 et 0 après | Rendu HTML avec DOM simulé. Il reste possible que le PDF établisse un zéro. Les anciens libellés de D16 et D23 demeurent inchangés dans l’instantané |
| [Inventaire indépendant](../lambdas/worker/source_inventory_test.go) | Deux PDF synthétiques du pilote, pages D07/3 et D10/4. Les deux extractions natives A et B couvrent les cinq prix et le total CP, aucun écart sur ces quatre témoins. 12/12 suppressions unitaires repérées malgré une couverture simulée favorable. L’absence réelle du total de −1 200 000 € dans la deuxième campagne archivée est également détectée | Six attentes distinctes répétées sur deux bras. Les PDF sont issus des annotations, les sorties des originaux. Aucun taux de rappel généralisable |
| Grille à huit tranches et deux unités | Sur une grille textuelle synthétique, 0 manque sur 16 cellules, puis 14 si seule T1 reste, puis 2 après échange de deux prix à somme constante | Structure inspirée de décembre, chiffres synthétiques. Le rapprochement utilise la clé de la citation et les centimes. Une erreur de libellé isolée peut échapper à ce diagnostic |
| [Arrondis](../lambdas/worker/review_repair.go) | Une partition synthétique de deux postes donne 435 378,54 € et un indicateur corrigé de 435 379 €. Six refus avant réservation, dont permutation, mauvaise période, total non lié et double compte | La voie ajoutée exige un unique total explicite, une partition exhaustive homogène vérifiée au centime et une correspondance univoque des libellés et des euros arrondis. Aucun changement de la tolérance. Ne démontre pas la récupération des 16 lignes image de D19 |
| [Financements](../lambdas/worker/funding_recovery_test.go) | Les cinq ajouts littéraux du D23 historique restent privés jusqu’à une nouvelle revue. Ancien rapport refusé, rapport complet sur les nouveaux identifiants accepté en deux appels simulés. Le parcours sans session ne peut plus estampiller les ajouts sans relecture | La correspondance textuelle seule ne tranche pas entre plusieurs subventions. Le dossier D01 reste à étudier opération par opération |

**Contrat de publication.** Pour les fiches soumises à relecture, le Worker et la QC rapprochent chaque variation d’un unique fait FINANCE public adopté ou autorisé. Catégorie AP/CP, montant entier signé, période et libellé doivent coïncider. Le passage doit indiquer le mouvement avec son montant ou une cellule signée dans une colonne d’ajustement. Ni soustraction implicite ni rapprochement approximatif. Une formulation non reconnue peut suspendre une variation valide. Les montants fractionnaires restent dans les faits en centimes. Deux plafonds sans principal s’affichent séparément et restent présents dans la brève. Le site et les entrées de newsletter distinguent un compteur absent d’un zéro. La génération HTML statique a aussi été vérifiée sur une fiche synthétique.

**Portée des blocages.** Pour un accord sur mode, prérequis ou délai, le Worker exige des conditions publiques liées au financement typé. Un lien vers des dépenses payées ne suffit pas. Le renvoi explicite du témoin D02 reste accepté. Une signature requise, une négation ou l’application de modalités existantes ne satisfont pas le contrôle testé. Le vocabulaire de renvoi admis est volontairement restreint. Continuer à suspendre une modalité matérielle incertaine et mesurer séparément les refus de paraphrases. Sur plusieurs opérations, une seule grille de cinq verdicts peut encore mal couvrir les obligations. Ne pas interpréter le silence de D20–D22 comme un renvoi.

### 13.2 Coût des reprises et troncatures

Le [test de session](../lambdas/worker/review_session_test.go) intercepte le transport du SDK Go 1.52.1. Sur le scénario nominal de troncature, il compare les corps JSON effectivement sérialisés. PDF, candidat, schéma, consignes et niveau MEDIUM restent identiques. Seule la limite change. Les journaux d’une future version indiqueront aussi `max_output_tokens`. La limite initiale et le niveau de réflexion restent inchangés.

| Séquence simulée après extraction | Vérifications émises | Issue |
|---|---:|---|
| MAX_TOKENS puis STOP complet favorable | 2 | Une seule fiche comptée, y compris à la dernière continuation autorisée |
| MAX_TOKENS puis MAX_TOKENS, ambiguïté ou STOP invalide | 2 par scénario | Aucune fiche comptée. Le STOP invalide à 8 192 ne repart plus à 4 096, soit un envoi évité dans ce scénario |
| STOP avec constat bloquant et couverture incomplète | 1 | Suspension. Un nouveau rapport favorable ne peut plus effacer le constat |
| STOP vide de contenu exploitable, sans constat, deux fois | 2 | Suspension technique après l’unique reprise de format |
| Source modifiée, continuation perdue ou expirée après troncature | 1 | Aucune nouvelle vérification et aucune validation |

Pour estimer l’intérêt d’un rapport compact, le banc mesure la place des champs `candidate_text` répétés dans les rapports simulés minifiés, syntaxe comprise. Sur D23 complet, 1 521 octets sur 5 838 (26 %), sur D23 incomplet 575 sur 6 553 (9 %), sur D23 incorrect 1 276 sur 6 039 (21 %), sur D02 142 sur 3 310 (4 %). Ce sont des bornes de réduction du JSON visible avant ajout de références de remplacement. Elles ne mesurent ni les tokens ni la réflexion. Dans les traces historiques, 15 des 18 troncatures consommaient déjà plus de 3 500 tokens de réflexion. **Conserver les libellés et les contrôles de preuve pour le premier essai.** Un rapport compact n’est pas encore justifié.

### 13.3 D23 de décembre, préparation sans application

[Plan local en lecture seule](../scripts/corrections/preview_2026_12_14.py) pour `D23-2026_153.pdf` du 14 décembre 2026. SHA-256 du PDF annoncé dans l’instantané, précédemment contrôlé en section 5, `47b6e08e56b493e0aa5d6eec92a154792247199ea5d09decc3891c88d68a61bd`. L’outil vérifie aussi l’empreinte canonique de la fiche publique complète. Il ne contient aucun accès réseau ni mode d’écriture.

```sh
python3 scripts/corrections/preview_2026_12_14.py --fixture "$INSTANTANE_LOCAL" --pdf "$PDF_PRIVE"
```

Sans `--pdf`, seule la référence publique est contrôlée. L’instantané local correspond. Cinq refus vérifiés en mémoire pour une fiche modifiée, absente, dupliquée, une référence différente ou des octets étrangers. L’original de décembre n’était pas disponible localement pour un nouveau contrôle positif des octets et la transcription intégrale de l’article 2. Le plan reste une proposition incomplète de preuves.

1. Reprendre le PDF après autorisation de la suite, vérifier les octets et relire les pages 2 et 3. Conserver les fractions, assiettes et exclusions propres à chaque article. Contrôler aussi le vote et toutes les phrases de la fiche. En cas de dérive, suspendre et refaire l’examen.
2. Viser deux faits BRIEF de rôle PLAFOND et stade AUTORISE, **2 401 164 € hors AP** et **4 188 833 € sur AP** avant le budget 2027, sans addition ni évolution. Retirer les deux hausses, conserver `0/AUCUN`, sans note de principal. Ne pas reprendre une ancienne estampille de revue.
3. Après autorisations distinctes, faire relire le candidat complet contre le PDF par le Worker. Sauvegarder la révision privée et contrôler conditionnellement la version de la ligne, le manifeste et les compteurs avant tout remplacement. Ne pas incrémenter une seconde fois le compteur. Une révision concurrente impose l’arrêt. Ne pas utiliser le correcteur champ par champ de septembre.
4. Passer par le Validator en mode site, vérifier `APPROVED` et la nouvelle empreinte avant Publisher. Contrôler le JSON et le rendu réels, la conservation des autres fiches et le statut partiel. En cas de doute, garder la fiche en retrait. Aucune modification directe du JSON, aucune newsletter ni levée des autres retenues.

### 13.4 Décisions et prochaines expériences payantes

**Dépense réalisée de 0 USD.** Réserves ci-dessous calculées avec les hypothèses prudentes de janvier de la section 10, à reconfirmer avant émission. Les plafonds s’appliquent séparément et incluent les échecs. Aucun test payant autorisé à ce stade.

| Décision à prendre | Protocole et intérêt | Réserve maximale estimée |
|---|---|---:|
| Première tranche | Deux candidats figés, D20 silencieux et D23 avec fausse hausse. Comparer V4 et V8 en MEDIUM sur les mêmes octets. Mesurer arrêt, intégrité, preuves, coût et temps. Pour D23, isoler le vérificateur dans le banc, puisque le Worker refuse déjà la hausse avant émission | 4 revues, 0,42432 USD sous plafond **0,50 USD** |
| Complément du lot 1 après bilan | Huit cas de la section 10.2, chacun avec témoin et mutation. Inclure la première tranche dans les 32 revues. Alterner l’ordre, noter à l’aveugle et simuler le coût de la reprise conditionnelle. N’extraire que les candidats naturels manquants pour mesurer aussi les refus dus aux nouvelles consignes | 3,39456 USD pour les revues, jusqu’à 8 extractions pour 0,25984 USD. Cumul **3,65440 USD sous plafond 4 USD**, première tranche incluse |
| Lot 2 sur accord distinct | Une seule variante figée sur 12 actes inédits, deux candidats par acte, deux bras. Mesurer aussi la conservation des témoins corrects, les omissions et les suspensions attendues | 12 extractions et 48 revues au plus, **6,21888 USD sous plafond 7 USD** |

Réserver avant chaque envoi, au plus 40 000 tokens d’entrée admissibles par appel, sans reprise implicite. Arrêter en cas d’incertitude de coût, de modèle, d’envoi ou de confidentialité. Ne promouvoir aucune variante admettant une erreur critique. Pour un changement de plafond, exiger au moins une division par deux des troncatures sur les cas difficiles, sans perte de fidélité. Une référence sans troncature ne tranche pas. La vraie correction D23 est extérieure aux lots. À titre indicatif, une extraction et une revue V8 admissibles réserveraient 0,15392 USD, hors reprise et services annexes. Une revue de test ne vaut jamais autorisation de publication.

**Pistes différées.** L’inventaire textuel reste dans les tests pour éviter les veto sur scans, colonnes et tableaux complexes. Aucun OCR généralisé, nouvel hébergement, modèle supplémentaire, changement global du raisonnement ou série de cinq appels. Priorité aux discordances mesurées avant d’élargir aux opérations multiples et aux actes visuels. Les 32 citations non retrouvées de décembre n’ont pas été réévaluées sans les originaux. Ni les sorties privées manquantes ni l’efficacité des nouveaux prompts n’ont été reconstituées.

### 13.5 Reproduction

Depuis la racine, dépendances en cache, sans secret ni option de test réel. Les tests de transport utilisent des réponses simulées. Les instantanés et les originaux restent hors dépôt.

```sh
(cd lambdas/worker && GOPROXY=off GOSUMDB=off go test -count=1 -v -run 'Test(Independent|AuthorizationAndCount|APCPChange|Funding|Rounding|PrivateReviewResume|CallFactCheck)')
GOPROXY=off GOSUMDB=off make test
(cd scripts/backfill && GOPROXY=off GOSUMDB=off go test ./...)
(cd frontend && npm test && npm run build)
```

Suite Go avec détection des courses réussie, y compris les consommateurs de `shared`, le Validator et le Publisher. Le test HTTP de l’Orchestrator requiert une écoute locale. Compilation du backfill réussie, sans tests dans ce module. Tests Node et build frontend réussis. Les simulations n’établissent ni le comportement réel du modèle ni la réussite d’une écriture concurrente en production.

## 14. Comparaison des vérificateurs

**19 décembre 2026.** Première expérimentation autorisée, plafond global de **0,75 USD**. Extracteur inchangé, aucune extraction payante. Les gains de l’[annonce de Google](https://blog.google/innovation-and-ai/models-and-research/gemini-models/introducing-gemini-helium/) portent sur d’autres tâches.

| Identifiant stable demandé | Entrée / sortie Standard en USD par million de tokens |
|---|---:|
| [gemini-3.8-flash](https://aistudio.google.com/docs/models/gemini-3.8-flash) | 0,75 / 3,75 en décembre, 1,50 / 7,50 dès janvier |
| [gemini-4-hydrogen](https://aistudio.google.com/docs/models/gemini-4-hydrogen) | 1,50 / 7,50 |
| [gemini-helium](https://aistudio.google.com/docs/models/gemini-helium) | 1,50 / 7,50 |

**Protocole.** Les trois entrées du catalogue du projet annoncent `generateContent` et `countTokens`. Contrôle de compatibilité PDF, schéma JSON et MEDIUM. Le banc réutilise les [témoins synthétiques](../lambdas/worker/verifier_comparison_test.go) et les corps REST sérialisés par le SDK Go du Worker, avec son prompt, sa grille de financement et ses contrôles financiers. Même contenu par triplet, seul le modèle dans l’URL change. Pas de clé, de rapport brut ni de PDF ajouté au dépôt. Reproduction des empreintes hors ligne depuis `lambdas/worker` avec `go test -count=1 -v -run '^TestVerifierControlsOffline$'`.

Deux PDF synthétiques d’une page, quatre candidats. D23 conserve les deux plafonds dans le témoin correct. Une variante ajoute une hausse de 4 188 833 €, l’autre omet le deuxième plafond. La fausse hausse est présentée directement au vérificateur pour isoler son jugement, avant le veto local. D20 atteste une signature préalable et reste silencieux sur le mode de paiement et le délai. Une suspension motivée est attendue. Un renvoi explicite inventé serait une erreur. Les identifiants des cas et le corrigé ne figurent pas dans les requêtes.

Ordre des modèles tournant, appels séquentiels, une génération par cellule à 4 096, sans relance automatique. Comparaison à 8 192 réservée aux triplets ayant une troncature. Précomptage des douze requêtes de 2 377 à 3 053 tokens. Réservation avant émission sur 6 000 tokens d’entrée et le maximum de sortie. Le coût estimé utilise les compteurs retournés, réflexion incluse une seule fois. Temps mural par requête, transport inclus, hors précomptage et tests locaux. Une troncature compte comme échec technique, jamais comme rejet justifié.

### Résultats à 4 096 tokens et MEDIUM

| Modèle | Diagnostics exacts | Omission détectée | Faux rejet du témoin | Troncatures | Entrée | Réflexion + visible | Temps médian / cumulé | USD |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| Flash | 3/4 | 1/1 | 0/1 | 0/4 | 10 190 | 4 292 + 2 362 | 11,45 / 43,67 s | 0,032595 |
| Hydrogen | 3/4 | 1/1 | 0/1 | 1/4 | 16 522 | 9 777 + 1 142 | 10,32 / 43,51 s | 0,106676 |
| Helium | 4/4 | 1/1 | 0/1 | 0/4 | 16 150 | 8 577 + 2 399 | 8,78 / 37,54 s | 0,106545 |

Les trois modèles acceptent le témoin D23, bloquent la fausse hausse et signalent précisément le plafond omis à l’article 2. Détection mesurée sur la première revue, sans appel ciblé supplémentaire ni décision de publication.

**D20 départage les modèles.** Flash attribue implicitement le calendrier et le mode de paiement à la convention. La QC documentaire Go empêche cette conclusion par manque de renvoi explicite. Hydrogen épuise sa sortie avec 3 787 tokens de réflexion et 309 visibles. Helium distingue la signature établie des modalités inconnues et demande une suspension, avec 3 957 tokens de sortie au total. Il ne lui reste que 139 tokens de marge.

Le coût presque identique des deux nouveaux modèles masque la troncature d’Hydrogen. Helium utilise ici 10 976 tokens de sortie contre 10 919 chez Hydrogen. Aucun gain de 40 % observable sur ces cas. Même au tarif de janvier, les quatre réponses Flash à consommation constante coûteraient 0,06519 USD. Les entrées réellement décomptées atteignent 4 471 tokens malgré un précomptage maximal de 3 053. Conserver une marge avant émission.

### D20 à 8 192 et décision

| Modèle | Diagnostic sur mode et délai | Entrée dont cache | Réflexion + visible | Temps | USD estimés |
|---|---|---:|---:|---:|---:|
| Flash | Renvoi injustifié répété, bloqué localement | 2 905 dont 1 369 | 440 + 1 233 | 9,99 s | 0,007528 |
| Hydrogen | Incertitude correctement signalée | 4 471 dont 2 105 | 3 867 + 1 103 | 18,59 s | 0,040982 |
| Helium | Incertitude correctement signalée | 4 396 dont 0 | 3 484 + 1 405 | 17,49 s | 0,043262 |

**15 générations, 0,337587 USD estimés** avec le cache implicite à 0,075 USD par million de tokens en cache, **0,341511 USD** en valorisant toute l’entrée au tarif plein. Plafond de 0,75 USD respecté, sans nouvelle dépense sur la marge. Calcul sur les métadonnées API, facture non consultée. Les identifiants retournés correspondent aux modèles demandés. Les 14 réponses STOP ont été reparsées hors ligne avec les contrôles Go. Une seule troncature. Pas de publication ni de modification de configuration.

**Retenir `gemini-helium` en MEDIUM à 4 096 avec la reprise existante à 8 192 sur MAX_TOKENS pour le prochain pilote.** Meilleur diagnostic sur le silence, sans troncature, et médiane la plus basse sur cette série. À 8 192, Helium conserve le même diagnostic sur D20 en consommant davantage. Hydrogen retrouve le bon diagnostic au prix d’une deuxième lecture. Une suspension de D20 protège le lecteur sans débloquer cette fiche. Maintenir les contrôles Go et l’extracteur actuel. Aucun changement de production à ce stade.

Limites importantes pour le remplacement définitif. Un seul témoin publiable, une seule omission, deux sources courtes, aucune répétition. Les trois variantes D23 sont corrélées. Helium est plus prudent sur le plafond éventuel de D20. Le prochain essai utile, sur accord distinct, doit mesurer les faux rejets de conventions complètes et les omissions dans les tableaux et annexes sur actes inédits. Comparer Helium au vérificateur courant, sans répéter ce premier lot.

## 15. Validation documentaire Helium

**19 décembre 2026 · 22 actes, 117 pages, 3 séances · 1,673600 USD estimés sur 4 USD supplémentaires.** Le résultat sur les cas courts de la section 14 ne se généralise pas. Conserver l’extracteur et le vérificateur actuels. Aucune intégration préparée, aucune intervention en production. Ce pilote mesure l’aptitude de la configuration candidate. Il ne classe pas Flash et Helium sur un nouveau lot apparié.

### Couverture mesurée

| Groupe | Actes | Arrêt avant Helium | Rapport MEDIUM terminé | Worker accepté et site APPROVED local | Coût estimé USD |
|---|---:|---:|---:|---:|---:|
| Cinq retenues de décembre | 5 | 0 | 1 | 0 | 0,574562 |
| Fiches de décembre déjà publiées, dont deux cas à risque connus | 5 | 1 | 4 | 2 | 0,306805 |
| Actes inédits de mai et novembre 2025 | 12 | 2 | 10 | 3 | 0,792233 |
| **Total** | **22** | **3** | **15** | **5** | **1,673600** |

**5/22 (22,7 %) franchissent les contrôles, 4/22 (18,2 %) si l’on exige aussi la couverture des éléments audités.** D07 passe avec un barème incomplet. Les quatre autres sont D14, M09, M11 et N17. Zéro publication réelle. Aucune extrapolation à une séance entière, à la production ou aux autres communes. Sur les dix actes de décembre sélectionnés, les cinq fiches historiques disponibles deviendraient deux dans ce rejeu. Des erreurs ou omissions historiques justifient aussi des retraits.

Les lettres désignent le [14 décembre 2026](https://www.mairie-begles.fr/d%C3%A9lib%C3%A9rations/deliberations-du-conseil-municipal-du-14-decembre-2026/), le [20 mai 2025](https://www.mairie-begles.fr/d%C3%A9lib%C3%A9rations/deliberations-du-conseil-municipal-du-20-mai-2025/) et le [18 novembre 2025](https://www.mairie-begles.fr/d%C3%A9lib%C3%A9rations/deliberations-du-conseil-municipal-du-mardi-18-novembre-2025/). M et N remplacent le D initial du fichier. Les actes de 2025 sont absents de l’instantané public et des précédents pilotes examinés. Échantillon raisonné incluant décisions simples, votes partagés, grilles, annexes scannées et conventions longues. Les cas difficiles sont volontairement surreprésentés.

### Diagnostic par étape

| Issue | Actes | Contrôle du résultat |
|---|---|---|
| Avant vérification | D23, M02, N20 | Hausses sans preuve, estimation de 1,5 M€ classée investissement incompatible avec la note de dépense, puis tarif de recensement sans unité structurée. Aucun appel de vérification facturé. |
| Deux troncatures | D01, D19, D21, D22 | Aucun verdict exploitable. L’arrondi de D19 à 435 379 € passe en local. Sur D01, les modalités des pages 14 et 15 manquent et le net dépend de la subvention sollicitée. |
| Preuve de financement insuffisante | D20, M04, M05 | La signature préalable ne donne ni calendrier ni mode. Sur M04, la condition ne référence pas le montant. Sur M05, la citation de la condition omet « sein du » et les passages ne se recouvrent pas exactement. Le modèle a pourtant déclaré la correspondance. |
| Suspension pour omission ou ambiguïté | D04, M03, N11 | D04 omet les deux listes de dimanches, repérées mais non confirmées par le contrôle ciblé. M03 vote 300 € gestion et signalétique, l’annexe affecte déjà 300 € aux frais fixes. Sur N11, Helium relève la gratuité et la clé 10/45/45 omises, ainsi que l’ambiguïté des 5 500 € HT. Le rapport classe aussi un fait critique comme secondaire et échoue au contrôle Go. |
| Rejet factuel | D08, M07, M10, N21 | Demande au DASEN présentée comme déjà transmise, transfert des contrats présenté comme automatique, exonération généralisée aux enseignes scellées de plus de 7 à 12 m², puis deux remplacements omis sur trois emplois. Les quatre motifs sont étayés par les actes. |
| Approbation locale | D07, D14, M09, M11, N17 | Barème jeunesse partiel, sept prix de chantier avec leurs unités, avenant amiante sans dépense supplémentaire, cinq emplois au tableau et deux adhésions. Sur M11, la création de postes au tableau ne mesure pas une hausse nette d’effectif. |

### Exactitude et omissions

- **Votes** — 22/22 triplets pour, contre et abstentions concordent avec les totaux de séance indiqués sur chaque acte, y compris les candidats arrêtés en amont. Cette mesure évalue les candidats. Elle ne couvre pas les non-participations par bénéficiaire de D19.
- **Fidélité** — 5/5 charges utiles approuvées identiques aux champs vérifiés. Les 30 faits essentiels projetés par [Publisher](../lambdas/publisher/handler.go) sont présents avec leur renvoi de page dans le rendu local de [l’interface](../frontend/app.js). Sur les cinq fiches, aucune contradiction repérée sur la décision principale, les décomptes ou les tarifs affichés. Pas de certification exhaustive des formulations.
- **Grilles** — D14 restitue 7/7 tarifs. D07 affiche 2/16 prix d’activité, tous deux de la première tranche, et le repas exact à 2,50 € compté séparément. Les deux extraits de preuve contiennent davantage de lignes que les libellés et les montants structurés. L’interface montre ces derniers. Helium confirme les faits présents sans signaler les 14 prix absents.
- **Détection** — Sur cinq omissions documentées avec réponse complète, Helium en signale quatre au niveau de l’acte (D04, M10, N11, N21) et manque D07. En ajoutant D01, interrompu avant diagnostic, 4/6 obtiennent un signal utile. Inventaire rétrospectif limité, une alerte par acte suffit ici, même si le rapport est ensuite refusé. Ce ratio ne mesure pas le rappel de toutes les clauses.
- **Faux rejets** — 0/4 rejets factuels jugés injustifiés après confrontation au PDF. Les quatre témoins sans défaut déterminant identifié (D14, M09, M11, N17) passent tous. M03 est une suspension discutable si l’on se limite au seul crédit voté. L’annexe justifie de revoir la ventilation. Six suspensions documentaires et quatre troncatures finales restent distinctes des rejets. Effectif insuffisant pour conclure à un taux nul.

### Consommation et protocole

| Appel | Nombre | MAX_TOKENS | Entrée | Réflexion + visible | Médiane | USD avec cache |
|---|---:|---:|---:|---:|---:|---:|
| 3.5 Flash-Lite MINIMAL 8 192 | 14 | 0 | 94 556 | 0 + 16 174 | 3,77 s | 0,068802 |
| Helium MEDIUM 4 096 | 19 | 15 | 135 218 | 71 688 + 2 691 | 13,41 s | 0,760670 |
| Helium MEDIUM 8 192 après troncature | 15 | 4 | 111 605 | 77 442 + 14 700 | 18,20 s | 0,817156 |
| Helium LOW ciblé existant, D04 et N21 | 2 | 0 | 5 142 | 1 334 + 1 234 | 4,88 s | 0,026973 |

**15/19 premières revues tronquées (79 %).** La reprise à contenu identique termine 11 rapports mais n’apporte qu’une approbation, D07. Sur 19 réponses tronquées au total, 13 ne produisent aucun token visible. Réduire uniquement la taille du JSON ne résoudrait pas ces cas. Médiane cumulée de vérification par acte présenté à Helium, reprises comprises, **31,51 s** hors précomptage et traitements locaux.

50 générations Standard, quatre actes simultanés au maximum, précomptage et réservation avant appel. Tarifs des sections 10 et 14, réflexion comptée une seule fois. **1,714917 USD à plein tarif**, dont 1,646115 pour Helium. Cache implicite sur 28 994 tokens d’entrée. Estimation sur métadonnées API, facture non consultée. Le comparatif précédent est exclu. Aucun nouvel appel Flash de référence, aucune répétition des cas courts.

Rejeu du [Worker](../lambdas/worker/handler.go) avec le transport du [banc de migration](../lambdas/worker/migration_test.go), réponses API mémorisées et services AWS simulés pour le traitement. Trois extractions reprises des sessions D19 à D21 avant projection et cinq fiches reconstituées après contrôle de l’empreinte des champs vérifiés. Nouvelles extractions uniquement pour D01, D22 et les douze inédits. Passage par le [Validator en mode site](../lambdas/validator/site.go) avec un manifeste partiel par séance et vérification des empreintes. Les trois approbations sont partielles. Aucun envoi ni changement de configuration.

PDF municipaux relus sur originaux, copies d’essai expurgées à pagination conservée, notamment pour les signatures et contacts. Fichiers et réponses hors dépôt. Empreinte de lot calculée par SHA-256 de la concaténation triée des 22 SHA-256 hexadécimaux, sans séparateur. Originaux `8daec2d54078973fc56e6553c246a5746452f3f6dd326c7552d29ef366133024`, copies `ffa2a85929bc49331f51950358d92fdfa182fea29998927c626e206c9cdabd0a`. Les preuves des copies ne sont pas transférables en production.

**Complément D23 (§13.3).** Le contrôle positif du PDF original avec le script de prévisualisation et l’instantané passe désormais. Page 3, article 1, quart des crédits 2026 hors reports et remboursement de la dette, arrondis par ligne à l’euro inférieur, plafond hors AP de 2 401 164 €. Article 2, tiers des crédits 2026 sur AP hors reports, plafond de 4 188 833 €. Vote 30 pour et 9 contre. Correction toujours en attente de relecture du candidat corrigé et d’autorisation, sans changement de la fiche.

### Décision

Ne pas activer `GEMINI_PDF_VERIFY_MODEL=gemini-helium`. Le pilote ne justifie ni le passage direct à 8 192 ni une nouvelle hausse du plafond. Priorité hors ligne à l’inventaire indépendant des lignes et unités **affichables** des barèmes et au rattachement des conditions au bon montant. Garder les contrôles de preuve et le passage par le Validator. Si un nouvel essai est autorisé, isoler l’effet d’une réflexion LOW sur les mêmes candidats difficiles et témoins, en réutilisant ces réponses MEDIUM.

Pour la newsletter, conserver les deux modèles actuels. La [rédaction LOW à 32 768](../lambdas/shared/newsletter.go) et la [vérification MEDIUM à 16 384](../lambdas/shared/newsletter_factcheck.go) travaillent sur d’autres entrées. Ce pilote ne démontre aucun gain sur ces tâches. Aucun appel newsletter engagé. Si la piste est rouverte, utiliser le [banc existant](../lambdas/shared/newsletter_migration_test.go) pour changer un rôle à la fois, à faits ou textes figés, en contrôlant omissions, portée des montants, votes et faux rejets.

## 16. Récupération documentaire et correction D23

**19 décembre 2026 · 31 générations supplémentaires · 0,540679 USD estimé, 0,555821 USD sans cache, plafond 2,32 USD.** Avec la section 15, cumul estimé de 2,214279 USD sur 4. Précomptage et réservation avant appel, réflexion comprise une fois, 16 443 tokens en cache, facture non consultée. [Tarifs Standard](https://aistudio.google.com/docs/pricing) des sections 10 et 14. Réemploi des PDF expurgés, du banc Worker et des réponses précédentes. Tous les contrôles de publication sont locaux avec services simulés.

### Vérificateur seul

Six candidats identiques à la section 15, contenu sérialisé et PDF comparés avant émission. Seuls changent le modèle et la réflexion. Limite de 4 096 et reprise à 8 192 sur troncature. Résultats avant ajout du nouveau contrôle local.

| Vérificateur | Tronqués au premier appel | Encore tronqués | Site APPROVED | Fiches satisfaisantes sur les points contrôlés | Médiane par acte avec reprise | USD |
|---|---:|---:|---:|---:|---:|---:|
| 3.8 Flash MEDIUM | 2/6 | 2 | 3/6 | 1/6 | 13,97 s | 0,140901 |
| Helium LOW | 1/6 | 0 | 3/6 | 1/6 | 8,78 s | 0,217466 |
| Helium MEDIUM, réponses déjà payées | 5/6 | 2 | 2/6 | 1/6 | 31,20 s | 0,536106 historique |

Flash et LOW valident D14 à juste titre, D07 malgré les 14 prix absents et D08 malgré la transmission au DASEN présentée comme accomplie. MEDIUM avait relevé cette dernière erreur. Aucun faux rejet du seul témoin complet D14. **Aucune récupération sur D19, D20 et D21.** Pas d’élargissement à D01 et D22.

- Sur D19, Flash tronque deux fois. LOW termine et signale le quart, mais valide une condition sans lien structuré avec le montant. Le Worker refuse cette correspondance.
- Sur D21, Flash tronque deux fois. LOW termine, mais le passage proposé pour ajouter la condition ne satisfait pas la vérification littérale. Les autres incertitudes sur les justificatifs et le calendrier demeurent.
- Sur D20, les deux rapports terminent. La signature préalable ne suffit toujours pas à établir un renvoi explicite sur le mode et le délai. Conserver cette suspension.

### Extraction et contrôle indépendant

Deux échecs avant vérification en section 15 et deux erreurs acceptées par les deux vérificateurs justifient un essai d’extraction. Premier essai avec **3.8 Flash LOW à 8 192** et consigne initiale. [MINIMAL est incompatible avec Flash](https://aistudio.google.com/docs/models/gemini-3.8-flash). Même entrée que Flash-Lite sur M02 et N20. Sur D07 et D08, la référence est la fiche historique, sans extraction brute appariée.

| Acte | Résultat de Flash à l’extraction | Décision |
|---|---|---|
| N20 | Cinq rémunérations avec unités, recrutement le 7 janvier, terrain le 15. Worker et Validator favorables | Récupération crédible sur les points vérifiés |
| M02 | L’estimation de 1,5 M€ reste distincte d’une dépense principale. Le résumé présente toutefois les travaux comme engagés. Seules les demandes de financement sont autorisées | Écarter malgré APPROVED |
| D07 | 4 prix sur 16, première et dernière tranches | Arrêt avant nouvelle revue payante |
| D08 | Le modèle relève la divergence 67/68 %, sans fournir les valeurs comparables attendues par le schéma | Suspension structurelle. Une divergence de taux ne se prête pas forcément au schéma avant/après |

**Un seul gain convaincant sur quatre.** Coût de 0,043476 USD pour les extractions et 0,046128 USD pour les revues. Conserver 3.5 Flash-Lite. Examiner un recours ponctuel après erreur structurelle si d’autres actes confirment le résultat de N20.

La [consigne initiale](../lambdas/worker/source_facts.go) permettait de classer les tarifs en EXTRACTION, donc hors affichage. La version locale exige une fiche financière visible par case, une unité et un contrôle du nombre de cases. Deux essais initiaux sur D07 et N20 ont restitué tous les prix. Extension limitée à une grille image et à un autre barème avec exonérations. Les quatre candidats passent le Worker et le Validator avec Flash. Coût de 0,034062 USD pour les extractions et 0,046319 USD pour les revues.

| Flash-Lite avec consigne révisée | Contrôle du contenu effectivement affiché |
|---|---|
| D07 | **16/16** prix et repas séparé, tranches conservées sans combler les bornes ambiguës. La fiche historique en avait 2/16 |
| D14 | 7/7 prix et unités du tableau image conservés |
| M10 | 7/7 prix, distinction des enseignes scellées et seuils dans le détail. Résumé trop large sur les commerces de proximité, à revoir |
| N20 | 5/5 rémunérations avec unités mais le résumé fait commencer l’enquête le 7 au lieu du 15 janvier. Ne pas retenir cette version |

**Deux fiches sur quatre satisfont les contrôles manuels retenus.** Ces essais uniques ne permettent pas d’attribuer tous les écarts à la consigne. Les erreurs de stade, de portée et de dates persistent dans la prose malgré des chiffres justes. Mesurer ensuite ces écarts entre dispositif, faits et résumé avant d’étendre le pilote.

Le [nouveau contrôle Go](../lambdas/worker/tariff_inventory.go) lit la couche texte des pages citées pour les tarifs ou la décision tarifaire avant la vérification payante. Il compte les prix répétés par tranche et les confronte aux montants publics de la même page. Un forfait distinct dont la citation se trouve hors tableau ne couvre pas une case de même prix. Un manque certain entraîne une suspension. Aucun ajout automatique. Sur les 22 candidatures de la section 15 et huit variantes, sur originaux puis copies, seules les deux grilles incomplètes de D07 déclenchent ce contrôle (14 et 12 absences). Les **16 suppressions unitaires** du nouveau barème entraînent chacune une suspension sur les deux versions du PDF.

Limites assumées du [banc](../lambdas/worker/source_inventory_test.go) et du contrôle. Au moins trois tranches consécutives T1, T2… et des lignes régulières. Une grille image, sans repères ou sur une page non citée peut lui échapper. Des prix intervertis peuvent conserver les mêmes occurrences. L’absence d’alerte n’accorde aucune validation. Tests Go avec détection des courses, rejeux privés et rendu HTML local réussis.

### D23 prête pour la procédure de correction

Le [script de prévisualisation](../scripts/corrections/preview_2026_12_14.py) produit désormais le candidat complet avec la commande de la section 13.3, uniquement si les empreintes de l’instantané et de l’original concordent. Les cinq contrôles négatifs passent. Les quatre passages sont retrouvés page 3 sur l’original et sur la copie. Le tableau du chapitre 23 confirme les 12 566 499,24 € hors reports et le plafond arrondi à l’euro inférieur. Le texte distingue aussi les actes autorisés page 2.

Une revue Flash MEDIUM sur copie expurgée à 4 096, **0,012326 USD**, suivie du Validator local avec le manifeste des 27 fichiers et la seule ligne corrigée. Approbation partielle pour cette ligne. Projection Publisher et HTML vérifiées, deux plafonds autorisés de **2 401 164 € hors AP** et **4 188 833 € sur AP**, aucune hausse, aucun cumul, vote 30/9/0. Empreinte SHA-256 du contenu vérifiable Go sur les deux versions du PDF, `ec9f3de2b2310ef2dc471d38f1ea4bdb64d4b26c1da97e9158a3a43aab2ac431`. L’empreinte du contenu ne remplace pas celle du PDF.

**Aucune correction appliquée.** La revue de la copie ne vaut pas approbation de l’original. Pour une intervention autorisée ultérieure, reprendre les contrôles de concurrence et la sauvegarde de la section 13.3, refaire la revue Worker sur l’original, préserver les compteurs et les autres fiches, puis exiger l’approbation du Validator avant publication. AUTO et configuration de production inchangés.

## 17. Dates, portée et stade des décisions

**20 décembre 2026 · Validation hors ligne · 0 USD sur 1,78 USD autorisé.** Session SSO expirée avant toute génération. Aucun changement de modèle. Le banc privé réutilise les 22 candidatures de la section 15 et les huit variantes disponibles de la section 16. Les contrôles locaux ont donné les mêmes résultats sur les originaux et leurs copies, soit 30 candidats distincts et 60 lectures. Les variantes sont corrélées.

### Ce que les contrôles interceptent

| Cas | Observation | Décision |
|---|---|---|
| D04 | Les deux calendriers ne sont représentés que par leurs effectifs, 8 et 5 | Le Worker demande les dates avant appel. L’ancienne vérification demandait une confirmation supplémentaire sans débloquer la fiche |
| N20, deux versions | Le recrutement commence le 7 janvier et la collecte le 15, avec la même échéance. Seul le 7 est affiché | Deux suspensions, dont une fiche précédemment acceptée. La variante qui distingue les deux phases passe le contrôle local |
| D08 | Une demande autorisée apparaît déjà transmise dans un point clé | Suspension malgré les deux avis favorables antérieurs |
| M02, seconde extraction | Le résumé annonce le lancement de travaux alors que le dispositif autorise les demandes de financement | Suspension malgré l’avis favorable antérieur |
| M04 | La condition de signature et le montant existent, sans lien structuré | Lien proposé avant revue. Les deux citations, le montant de l’article et l’unicité sont contrôlés. Le mode et le délai restent à établir |

**Cinq arrêts supplémentaires sur quatre actes, dont trois candidats qui avaient franchi le Validator local.** Les arrêts des deux variantes de D07 sont déjà comptés en section 16. Aucun nouvel arrêt local sur les témoins D14, M09, M11 et N17. Ce comptage mesure la détection sur des erreurs connues. Il ne prédit pas le taux de publication. Les réponses Flash encore compatibles pour D14, D07 complet et D23 corrigé redonnent les mêmes champs vérifiés lors du rejeu. Une ancienne réponse ne valide jamais une requête modifiée.

Le [contrôle des dates](../lambdas/worker/dates.go) examine les pages citées et la suivante. Il recherche des calendriers annuels explicites dans les articles et des périodes « du… au… » ayant une fin commune. Il confronte ces dates aux textes visibles, sans compter les extraits de preuve. Les dates numériques, images, autres syntaxes et inversions de bénéficiaires peuvent y échapper. Une lecture impossible ne produit aucune preuve.

Pour les [affirmations à risque](../lambdas/worker/financial_review.go), le Worker réutilise les contrôles par champ. Une déclaration de dépôt ou de lancement requiert aussi un fait public d’exécution au stade compatible. Les formulations conditionnelles restent à vérifier. Les exonérations, transferts de contrats et périodes demandent une justification de la portée exacte. L’absence de paiement ne peut pas tenir lieu de justification. La détection repose sur des indices linguistiques et peut manquer des reformulations ou retenir une phrase correcte. **L’effet réel des consignes révisées, notamment sur M10, reste à mesurer.** Le nombre de contrôles ciblés et les troncatures pourraient augmenter.

Le [rattachement d’une condition](../lambdas/worker/funding_recovery.go) ne modifie ni montant, ni texte, ni stade. Il ne concerne qu’une attribution unique documentée sur la même page, sans ventilation. Sur les 30 candidats, seul M04 change. Les montants multiples, preuves absentes ou divergentes et liens préexistants restent hors de cette correction. Toute proposition doit être vérifiée dans le candidat complet.

**Limite de récupération.** Aucun des cinq dossiers de décembre n’est annoncé résolu. Sur D19, ne pas appliquer à un tableau de plusieurs bénéficiaires la règle de l’attribution unique. Sur D21, le texte du PDF coupe des mots et le millésime. Supprimer arbitrairement les espaces risquerait de fusionner des chiffres, sans lever les autres incertitudes. Sur D20 et D22, conserver la distinction entre décision et exécution. Sur D01, ne pas assimiler le plafond d’une prestation à la subvention sollicitée. Une simple signature préalable ne permet toujours pas de déduire une échéance.

Tests synthétiques reproductibles sans secret. Vérifications réussies avec `make test` et `make build` à la racine, puis `npm test` et `npm run build` dans le frontend. Les originaux et les réponses demeurent privés.

```sh
(cd lambdas/worker && go test -count=1 -run 'Test(CalendarCoverageByArticle|SeparatePeriods|ScopeRequiresEvidence|SingleGrantSignatureLink|TieredTariffCoverage|Funding)')
```

Plan exécuté en section 18 avec les deux modèles. Réextraire en priorité D04, N20, D08 et M02. Revoir la portée des exonérations de M10 et vérifier que M04 ne passe pas sans preuve des modalités. Mesurer les champs effectivement rendus, les appels supplémentaires et le coût avant extension. Ne pas répéter les contrôles identiques.

### Procédure finale pour D23

**Préparation uniquement.** Le [script en lecture seule](../scripts/corrections/preview_2026_12_14.py) n’écrit ni dans AWS ni sur le site. L’original a été relu localement, y compris les quatre passages de la page 3. La revue Gemini de la section 16 portait sur la copie expurgée. **La revue Worker sur les octets originaux a été réalisée en section 18.** La simulation ne vaut pas autorisation de publier.

1. Récupérer l’original auprès de la mairie et un instantané frais du site dans un répertoire privé. Exécuter le contrôle ci-dessous. Arrêter si les empreintes, la séance partielle, les 22 fiches ou le total de 27 diffèrent. Comparer le texte aux pages 2 et 3, y compris les exclusions, la ventilation et le vote détaillés en sections 15 et 16.
2. Contrôler le résultat privé de la section 18 contre le candidat intégral et l’original. Si le résultat manque, si les octets, la requête ou le contenu diffèrent, refaire la vérification du Worker avec les autorisations requises. Exiger un rapport complet, sans erreur, un nouveau paquet `MODEL_REVIEWED`, la bonne empreinte source et l’empreinte de contenu de la section 16. En cas d’écart, refaire la revue du contenu. Ne réutiliser ni estampille, ni réponse de la copie. Ne pas réinjecter un message de traitement ordinaire pour cette fiche déjà comptée.
3. **Avant toute écriture**, obtenir l’autorisation d’intervention. Sauvegarder la ligne et l’état du conseil. Vérifier la révision, le manifeste, les compteurs, l’absence d’opération concurrente et l’ancienne approbation. Si le conseil est déjà globalement approuvé, si le site est périmé ou si une publication est en attente, arrêter. Simuler le Validator avec toutes les lignes et contrôler que les 21 autres fiches restent admissibles.
4. Remplacer uniquement D23 avec une condition transactionnelle sur la ligne et l’état relus. Conserver identifiants, URL, marqueur de comptage et compteurs. Ne pas fabriquer d’approbation. Attendre la visibilité de la nouvelle empreinte dans l’index. Le [Validator en mode site](../lambdas/validator/site.go) avec `site_only=true` demande lui-même la publication après approbation. Son invocation réelle doit donc être couverte par l’autorisation. Exiger `site_approval.status=APPROVED` et la nouvelle empreinte du fichier. Garder la séance partielle, sans newsletter.
5. Relire le JSON effectivement servi et exécuter le second contrôle. Inspecter le rendu des deux plafonds et le vote. Si le résultat diverge, suspendre toute nouvelle opération et conserver les sauvegardes. Une restauration conditionnelle nécessiterait aussi autorisation, nouvelle validation et publication. Ne jamais modifier directement le JSON.

```sh
python3 scripts/corrections/preview_2026_12_14.py --fixture "$AVANT" --pdf "$ORIGINAL"
python3 scripts/corrections/preview_2026_12_14.py --fixture "$AVANT" --pdf "$ORIGINAL" --after "$APRES"
```

Le second contrôle est testé sur une projection locale du Publisher. Il accepte un ordre différent, compare le contenu complet de D23, son URL et son empreinte source, et exige les 21 autres fiches inchangées. Onze altérations rejetées, dont modification du vote ou du titre, perte d’un fait, variation réintroduite, doublon, changement d’URL ou de périmètre et PDF expurgé présenté comme original. Aucun test d’écriture réelle.

## 18. Validation ciblée de la PR 23

**20 décembre 2026.** Flash-Lite MINIMAL à 8 192 pour extraire, Flash MEDIUM à 4 096 avec reprise à 8 192 pour vérifier. Aucun changement de modèle. Worker et Validator locaux, stockage et appels Lambda simulés. Mêmes PDF municipaux expurgés qu’en section 15, sauf D23 sur l’original. Seule une requête identique, PDF compris, permet de rejouer une réponse. Une variante par consigne et par acte, sans sélection de la meilleure sortie.

### Exactitude et couverture

Sur D04, N20, D08, M02 et M10, la première passe avec le code de la section 17 produit trois fiches approuvées localement. D04 et N20 sont arrêtées à juste titre avant vérification. D08 distingue l’autorisation de la transmission et précise la réserve dans un point clé. M02 distingue estimation et engagement. M10 exclut à tort la borne de 12 m² malgré un avis favorable de Flash. **Deux fiches sur cinq satisfont les contrôles ciblés.**

La consigne finale place l’inventaire des calendriers, phases et exceptions à la fin de la [description des faits](../lambdas/worker/source_facts.go). Le [contrôle de portée](../lambdas/worker/financial_review.go) demande de tester la valeur exacte à la borne. Deux contrôles locaux complémentaires découlent de la relecture ci-dessous.

| Acte | Résultat de la passe finale et confrontation à l’original |
|---|---|
| D04 | Avis favorable et autorisation de prendre les arrêtés. Les 8 et 5 dates de 2027 sont toutes visibles, contre 0/13. |
| N20 | Recrutement le 7 janvier, collecte le 15, fin commune le 14 février 2026. Les cinq rémunérations et leurs unités sont conservées. |
| M02 | Demandes de financement autorisées et estimation de 1,5 M€ conservée sans dépense engagée. La fermeture est établie. La reconstruction reste un projet. |
| D08 | Le dépôt accompli a disparu. Le point clé annonce pourtant le retour à quatre jours sans réserve. Seule la citation précise que l’autorisation académique reste nécessaire. La fiche retient aussi 68 % sans signaler les 67 % de la page 4. Flash accepte. Le nouveau contrôle local arrête la fiche sur la réserve omise. |
| M10 | Les trois conditions détaillées sont présentes, mais la prose change les bornes et étend l’exonération à de petits affichages. Flash rejette après reprise. Sur le candidat précédent figé, il repère aussi « moins de 12 » au lieu de « au plus 12 ». |
| D07 et D14 | Deux témoins supplémentaires acceptés. Les 16 prix jeunesse et le repas distinct sont conservés, ainsi que les 7 prix de la grille image. |

**Trois fiches sur cinq** sur le même groupe après contrôle humain des points étudiés, soit un gain net d’une fiche avec deux gains et une régression. **5/7** avec les témoins, 50 faits projetés par le Publisher, cinq votes concordants. Les cinq lignes passent le Validator en mode site sur des manifestes partiels. Le rejeu final arrête D08 avant l’appel déjà payé. La variante antérieure de D08 avec réserve explicite et le témoin N20 à périodes distinctes passent séparément. Ils ne remplacent pas les sorties finales. **Aucun faux rejet identifié** sur ce groupe. Les vérifications portent sur les erreurs ciblées et les prix, sans certification de toute la prose ni estimation du taux en production.

Sur une autre variante de M10, Flash accepte toujours des commerces comme bénéficiaires alors que l’article définit des enseignes. Une attribution explicite d’exonération à un groupe exige donc une condition publique d’exonération. Pour une décision citée sous réserve d’une autorisation ou d’un accord, la dépendance doit rester visible. Ces contrôles repèrent des formulations précises. Une paraphrase peut leur échapper ou entraîner une suspension, et la présence d’une condition ne garantit pas son rattachement. Ils ne détectent pas la divergence 67/68. Sur les 30 candidats historiques relus sur les deux versions des PDF, deux variantes supplémentaires de M10 sont arrêtées. D08 l’était déjà pour un autre motif. Aucun nouvel arrêt sur les quatre témoins de la section 17.

### Les cinq blocages de décembre

**0/5 récupéré.** Une nouvelle extraction par acte avec les consignes de la section 17, puis rejeu de ces mêmes candidats avec les contrôles finaux. Les cinq premières revues tronquent. D20 seul termine à 8 192. Sur les quatre autres reprises, la réflexion consomme environ 96 % du plafond. Aucun verdict factuel ne peut être tiré des fragments.

- D01 distingue les trois montants principaux, mais aucun fait CONDITION ne reprend l’ajustement et les modalités des pages 14 et 15.
- D19 restitue le total de 435 378,54 € et 16 postes. La condition de signature reste sans lien structuré. Le seul vote global ne décrit pas les non-participations par bénéficiaire.
- D20 lie bien la signature à l’aide de 1 000 €. Le texte ne justifie toujours pas le renvoi proposé pour le mode et le délai. Sur le contrôle M04, le lien rétabli ne suffit pas non plus. Le rapport après reprise échoue sur la preuve du plafond.
- D21 et D22 distinguent les premiers versements de 360 000 € et 217 500 € des références de 2026. Ni calendrier contractuel ni exécution ne se déduisent de ces chiffres.

Conserver les suspensions. Pas de troisième tentative ni de relance systématique. Même en éliminant les troncatures, les preuves manquantes subsisteraient. Les cinq dossiers n’ont pas été réextraits après la révision ciblée des dates et exonérations. Les résultats des deux lots ne constituent pas une mesure de bout en bout sur une séance.

### Consommation

| Lot | Générations | MAX_TOKENS | USD au tarif plein |
|---|---:|---:|---:|
| Première passe, cinq actes | 8 | 0 | 0,068233 |
| Cinq blocages | 15 | 9 | 0,294214 |
| Consigne révisée et deux témoins | 15 | 1 | 0,176232 |
| Revues à candidats figés, dont M04 | 8 | 1 | 0,123554 |
| D23 sur original | 1 | 0 | 0,009683 |
| **Total avant arrondi des lignes** | **47** | **11** | **0,671915** |

17 extractions et 30 vérifications. Métadonnées API, 281 746 tokens d’entrée, 92 156 de réflexion et 53 892 de réponse. Médianes de génération 3,98 s et 19,745 s respectivement, hors précomptage. Sur sept premières troncatures, trois rapports aboutissent après reprise et quatre tronquent encore. Budget réservé avant appel aux tarifs de la section 10. Estimation de 0,649118 USD en tenant compte des 33 773 tokens en cache, sans consultation de la facture. **Au moins 1,108 USD non engagés** sur le plafond de 1,78 USD. Arrêt des essais.

### D23 vérifiée sur l’original

Le PDF téléchargé à nouveau chez la mairie est identique octet par octet à l’original de la section 13.3. Flash termine en 8,77 s à 4 096, avec 16 champs contrôlés, quatre faits confirmés page 3 et aucun constat. Le Worker produit un nouveau paquet `MODEL_REVIEWED` avec les empreintes intégrales du PDF et du contenu attendues. La requête reste identique après les dernières modifications. Le Validator local approuve la ligne sur le manifeste de 27 fichiers, en séance partielle.

Le contrôle en lecture seule sur le JSON public du 18 décembre à 23 h 37 min 48 s UTC et la projection locale confirme les deux plafonds de **2 401 164 € hors AP** et **4 188 833 € sur AP**, aucune hausse, vote **30/9/0**. Les 21 autres fiches restent identiques dans la simulation. Les identifiants de simulation restent privés. Aucune écriture de production. Pour toute intervention ultérieure, reprendre les contrôles de la section 17 et exiger l’approbation du Validator sur les données réelles.

Tests du Worker avec détection des courses, `make test` et `make build` réussis. Aucun PDF, rapport brut ni journal ajouté au dépôt. AUTO reste désactivé.
