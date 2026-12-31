# Release et déploiement progressif

## Publier une version

```bash
git tag -a v1.2.0 -m "v1.2.0" && git push origin v1.2.0
```

La CI (`.github/workflows/ci.yml`) enchaîne :

1. Tests, audit, validation des manifests, build, scan trivy.
2. Push de `ghcr.io/kubernefreeze/kube-app:1.2.0`.
3. Job `release` : `scripts/set-version.sh 1.2.0`, puis un commit `chore(release): deploy 1.2.0` sur `main`. Ce commit modifie seulement `newTag` dans l'overlay prod et `appVersion` dans le chart.
4. ArgoCD détecte le commit. Il lance la migration, puis la release canary.

## Déroulé d'une release

Argo Rollouts donne le trafic à la nouvelle version par étapes :

| Étape | Trafic vers la nouvelle version | Durée |
|---|---|---|
| 1 | 0 % tant que son pod n'est pas `Ready` | environ 10 s |
| 2 | 10 % | 2 min |
| 3 | 50 % | 1 min |
| 4 | 100 %, puis les anciens pods s'arrêtent | environ 40 s |

- **Contrôle :** à partir de la première minute, le taux d'erreurs 5xx de la nouvelle version est mesuré toutes les 20 s dans Prometheus. Au-dessus de 5 % deux fois, la release est annulée et tout le trafic revient à l'ancienne version.
- **Annulée aussi si :** le pod n'est pas prêt après 3 min, ou si Prometheus ne répond pas.
- **Sans trafic :** il n'y a rien à mesurer, la release continue.
- **Pas de pod en moins :** l'ancienne version garde ses 2 pods jusqu'à la fin.
- **Arrêt propre :** `preStop: sleep 5`, puis Apache s'arrête avec `SIGWINCH` (arrêt gracieux, signal de l'image de base).
- **Pendant un drain :** le PDB `minAvailable: 1` et l'anti-affinity gardent au moins un pod sur un autre nœud.

Réglages : `web.canary` dans `charts/kube-app/values.yaml`.

## Suivre une release

```bash
# Terminal 1 : charge HTTP, versions vues toutes les 5 s, exit 1 au moindre échec
scripts/load.sh https://app.<ip-kube-1-avec-tirets>.sslip.io/api/counter/count 300 4

# Terminal 2 : poids de chaque version (stable, canary), puis mesures
kubectl -n app get traefikservice kube-app-web -w -o jsonpath='{.spec.weighted.services[*].weight}{"\n"}'
kubectl -n app get analysisrun
kubectl -n app describe rollout kube-app-web | tail -20
```

Dans ArgoCD, `kube-app` est `Suspended` pendant les pauses : c'est normal.

Ajouter `INSECURE=1` devant la commande si le certificat est celui de Let's Encrypt staging.

## Démo : version défaillante

Un tag `vX.Y.Z-faulty` construit une image où `/readyz` renvoie toujours 503 (`APP_FAULTY=true` au build). Le code est le même, seule la readiness change.

```bash
git tag -a v1.3.0-faulty -m "faulty demo" && git push origin v1.3.0-faulty
```

| Où | Ce qu'on voit |
|---|---|
| `kubectl -n app get pods` | 1 nouveau pod `0/1 Running`, les 2 anciens restent `1/1` |
| `scripts/load.sh` | `errors=0`, seule l'ancienne version répond |
| ArgoCD | Application `kube-app` `Progressing`, puis `Degraded` après `progressDeadlineSeconds` (180 s) |

## Démo : version buguée

Un tag `vX.Y.Z-buggy` construit une image saine en apparence (pods `Ready`), mais où une requête sur deux renvoie une 500 (`APP_BUGGY=true` au build). La readiness ne la bloque pas : seul le canary l'arrête.

```bash
git tag -a v1.3.0-buggy -m "buggy demo" && git push origin v1.3.0-buggy
```

`scripts/load.sh` compte ici de vraies erreurs, et finit par `FAIL` : c'est attendu.

| Où | Ce qu'on voit |
|---|---|
| `kubectl -n app get pods` | 1 nouveau pod `1/1 Running`, les 2 anciens restent |
| `scripts/load.sh` | environ 5 % d'erreurs pendant l'étape à 10 %, puis `errors=0` |
| `kubectl -n app get analysisrun` | `Running`, puis `Failed` à la deuxième mauvaise mesure |
| ArgoCD | `Suspended`, puis `Degraded` |

## Résultats mesurés

Avec le canary, sur le lab AWS (31/12/2026) :

| Test | Requêtes | Erreurs | Constat |
|---|---|---|---|
| Passage du Deployment au Rollout | 5 380 | 0 | en deux commits, certificat conservé |
| `0.2.5` vers `0.3.0` | 5 915 | 0 | 2 min 30 entre le tag et les premiers 10 %, puis 3 min 10 jusqu'à 100 % |
| Version `0.3.2-buggy` | 20 465 | 124 (0,6 %) | 51,8 % puis 49,1 % d'erreurs mesurées, annulée 82 s après son arrivée à 10 % |

Avec le canary, sur un cluster k3s local de 3 nœuds (31/12/2026) :

| Test | Requêtes | Erreurs | Constat |
|---|---|---|---|
| Passage du Deployment au Rollout | 13 390 | 0 | aucune nouvelle demande de certificat |
| Bonne version | 32 622 | 0 | 10 %, 50 %, puis 100 % en 3 min 15 |
| Version `-buggy` | 23 570 | 477 (2 %) | 50 % d'erreurs mesurées, annulée 80 s après son arrivée à 10 % |
| Version `-faulty` | 30 348 | 0 | aucun trafic vers elle, annulée au bout du délai (vérifié à part, avec un délai de 40 s) |
| Retour arrière par Git | | 0 | moins de 30 s |

Avant le canary (Deployment en rolling update), sur le lab AWS (29/12/2026) :

| Test | Requêtes | Erreurs | Constat |
|---|---|---|---|
| `0.2.2` vers `0.2.3` | 20 538 | 0 | environ 5 min entre le tag et la nouvelle version, bascule en 25 s, toujours 2 pods prêts |
| `0.2.4-faulty`, puis retour à `0.2.3` | 37 378 | 0 | aucune réponse de la version défaillante, `Degraded` après 3 min, retour en 2 min 42 après le push |

## Revenir en arrière

Le retour arrière passe par Git, comme tout changement :

```bash
git pull
scripts/set-version.sh 1.2.0
git commit -am "chore(release): roll back to 1.2.0" && git push
```

Autre possibilité : `git revert <commit chore(release)>`. Pour corriger, publier une nouvelle version (`v1.3.1`).

Une release annulée laisse l'ancienne version en service, mais Git contient encore la nouvelle : faire quand même ce retour arrière. Il est immédiat, sans repasser par les étapes.

Ne pas utiliser `kubectl rollout undo` : ArgoCD (`selfHeal`) remettrait la version écrite dans Git.

## Migrations

Le Job `kube-app-migrate` applique les migrations de la nouvelle version avant le début du rollout. Pendant le rollout, l'ancienne version sert encore. Une migration doit donc rester compatible avec la version précédente :
- d'abord ajouter une colonne ;
- supprimer l'ancienne dans une version suivante.
