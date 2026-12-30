# Déploiement (Helm + GitOps)

ArgoCD déploie `deploy/overlays/prod` dans le namespace `app`. L'Application `kube-app` est déclarée par kube-infra (`platform/app-onboarding`). Elle rend l'overlay avec le plugin `kustomize-envsubst`, qui remplace `${CLUSTER_DOMAIN}`.

## Arborescence

| Chemin | Rôle |
|---|---|
| `charts/kube-app/` | Chart de l'app. Dépendance `mysql-innodbcluster` 2.3.2 (chart officiel), vendorisée dans `charts/`. |
| `deploy/base/` | Le chart avec les valeurs communes (`managedBy: argocd`, issuer prod). |
| `deploy/overlays/prod/` | Domaine, tag de l'image, SealedSecrets du cluster. |
| `scripts/validate.sh` | `helm lint`, rendu, kubeconform. Lancé en CI. |

## Ce qui est déployé

| Wave | Objet | Rôle |
|---|---|---|
| -1 | SealedSecrets `kube-app-env`, `kube-app-db-root`, `kube-app-db-backup`, `ghcr-pull` | `APP_KEY`, mots de passe, pull secret GHCR |
| 0 | InnoDBCluster `kube-app` (1 serveur, 1 router), PVC sur `efs-nfs` | MySQL. ArgoCD attend qu'il soit `ONLINE`. |
| 0 | Deployment `kube-app-db-watchdog` | Si MySQL reste `OFFLINE` plus de 90 s après un arrêt des VM, relance la réplication de groupe. L'opérateur ne le fait que s'il démarre avant MySQL. Un seul serveur MySQL accepté. |
| 0 | ConfigMaps (dont le dashboard Grafana), Services stable et canary, IngressRoute, TraefikService, certificat TLS, AnalysisTemplate, PDB, NetworkPolicies, CronJob, PVC de sauvegarde | |
| 1 | Job `kube-app-db-setup` (hook) | Crée la base `app` et les utilisateurs `app` et `backup` (idempotent) |
| 2 | Job `kube-app-migrate` (hook) | `php artisan migrate --force` avec l'image de la version déployée |
| 3 | Rollout `kube-app-web` | 2 replicas sur des nœuds différents, release canary (Argo Rollouts) : voir [release.md](release.md) |

L'app joint MySQL par le router : `kube-app.app.svc:3306`.

## Sécurité

- **Pods de l'app :** niveau `restricted`. Non root, rootfs en lecture seule, aucune capability, seccomp `RuntimeDefault`, pas de token de ServiceAccount.
- **Réseau :** deny-all par défaut sur les pods de l'app.
  - Les pods web n'acceptent que Traefik (namespace `ingress`), sur le port 8080.
  - Les pods de l'app ne sortent que vers le DNS et MySQL (router et serveur).
  - MySQL n'accepte que le namespace `app` et l'opérateur.
- **Base de données :** l'utilisateur `app` n'a de droits que sur la base `app`. `backup` est en lecture seule. Le root sert uniquement au job `db-setup` et au `db-watchdog`.
- **Mots de passe :** ils passent par un fichier d'options client dans `/tmp`, jamais sur la ligne de commande.

## Vérifier

```bash
kubectl -n argocd get application kube-app          # Synced / Healthy
kubectl -n app get innodbcluster,pods,pvc
curl -s https://app.<ip-kube-1-avec-tirets>.sslip.io/api/counter/count
```

## Dashboard Grafana

`https://grafana.<ip-kube-1-avec-tirets>.sslip.io`, dashboard **Kube App** : pods prêts, version servie, erreurs, clics, latence, mémoire, sauvegarde, logs, et pendant une release la part du trafic et des erreurs de chaque version. Source : `charts/kube-app/dashboards/kube-app.json`, chargé par Grafana grâce au label `grafana_dashboard` de la ConfigMap. Une modification passe par Git.

- Les erreurs 5xx et les clics viennent des logs d'accès de Traefik (Loki) : Prometheus rate le premier événement d'une série neuve.
- Pas de p95 : Traefik mesure la latence par paliers trop larges (0,1 / 0,3 / 1,2 / 5 s). Le dashboard montre la moyenne et la part de requêtes sous 100 ms.

## Valider en local

```bash
scripts/validate.sh                       # domaine fictif
helm template kube-app charts/kube-app -n app | less
```

Après un changement de dépendance : `helm dependency update charts/kube-app`, puis committer `Chart.lock` et `charts/kube-app/charts/*.tgz`.

## Sauvegarde et restauration

Le CronJob `kube-app-backup` tourne chaque jour à 10:00 (Europe/Paris). Si les VM étaient éteintes à cette heure, il part au démarrage suivant, jusqu'à 20:00. Il fait un `mysqldump --single-transaction` vers le PVC `kube-app-backup` (EFS), avec 7 jours de rétention. Ce PVC n'est jamais supprimé par ArgoCD ni par Helm.

```bash
# Sauvegarde immédiate
kubectl -n app create job --from=cronjob/kube-app-backup backup-manual
kubectl -n app logs job/backup-manual
```

Le CronJob `kube-app-restore` est suspendu : il sert seulement de modèle, à lancer à la main.

```bash
# Contrôle : charge le dernier dump dans une base temporaire, compte les lignes, puis la supprime.
# La base de l'app n'est pas touchée.
kubectl -n app create job --from=cronjob/kube-app-restore restore-check
kubectl -n app logs -f job/restore-check

# Restauration réelle : REMPLACE les tables de la base `app`.
# L'état actuel est d'abord copié dans /backup/pre-restore-app-<date>.sql.
kubectl -n app create job --from=cronjob/kube-app-restore restore-live --dry-run=client -o yaml \
  | kubectl set env --local -f - RESTORE_TARGET=app -o yaml \
  | kubectl create -f -
kubectl -n app logs -f job/restore-live
```

Pour un autre dump que le dernier, ajouter `RESTORE_FILE=app-<date>.sql` après `RESTORE_TARGET=app`. Pour annuler une restauration, faire de même avec le fichier `pre-restore-app-<date>.sql`.

La restauration n'est pas sans coupure : chaque table est supprimée puis recréée (mesuré : 10 s, 2 erreurs 500 sur 687 requêtes).

Un job porte un nom unique : pour le relancer, changer son nom ou supprimer l'ancien. Un job en échec déclenche `CronJobFailed` sur Discord jusqu'à sa suppression.

## Secrets

Les valeurs sont dans le vault de kube-infra (`vault_app_secrets`). Pour resceller : voir `kube-infra/docs/secrets.md`.
