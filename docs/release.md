# Release et déploiement progressif

## Publier une version

```bash
git tag -a v1.2.0 -m "v1.2.0" && git push origin v1.2.0
```

La CI (`.github/workflows/ci.yml`) enchaîne :

1. Tests, audit, validation des manifests, build, scan trivy.
2. Push de `ghcr.io/kubernefreeze/kube-app:1.2.0`.
3. Job `release` : `scripts/set-version.sh 1.2.0`, puis un commit `chore(release): deploy 1.2.0` sur `main`. Ce commit modifie seulement `newTag` dans l'overlay prod et `appVersion` dans le chart.
4. ArgoCD détecte le commit. Il lance la migration, puis le rolling update.

Le rollout est sans coupure :
- **Pas de pod en moins :** `maxSurge: 1`, `maxUnavailable: 0`. Un ancien pod ne s'arrête que lorsqu'un nouveau est `Ready`.
- **Sonde de readiness :** `/readyz` doit répondre, avec la BDD joignable.
- **Arrêt propre :** `preStop: sleep 5`, puis Apache s'arrête avec `SIGWINCH` (arrêt gracieux, signal de l'image de base).
- **Pendant un drain :** le PDB `minAvailable: 1` et l'anti-affinity gardent au moins un pod sur un autre nœud.

## Suivre un rollout

```bash
# Terminal 1 : charge HTTP, versions vues toutes les 5 s, exit 1 au moindre échec
scripts/load.sh https://app.<ip-kube-1-avec-tirets>.sslip.io/api/counter/count 180 4

# Terminal 2
kubectl -n app rollout status deployment/kube-app-web
kubectl -n app get pods -l app.kubernetes.io/component=web -o wide -w
```

Résultat attendu : les versions passent de l'ancienne à la nouvelle, avec `errors=0` du début à la fin.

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
| `kubectl -n app rollout status ...` | `Waiting for deployment rollout to finish: 1 old replicas are pending termination` |
| ArgoCD | Application `kube-app` `Progressing`, puis `Degraded` après `progressDeadlineSeconds` (180 s) |

## Résultats mesurés (29/12/2026, lab AWS)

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

Ne pas utiliser `kubectl rollout undo` : ArgoCD (`selfHeal`) remettrait la version écrite dans Git.

## Migrations

Le Job `kube-app-migrate` applique les migrations de la nouvelle version avant le début du rollout. Pendant le rollout, l'ancienne version sert encore. Une migration doit donc rester compatible avec la version précédente :
- d'abord ajouter une colonne ;
- supprimer l'ancienne dans une version suivante.
