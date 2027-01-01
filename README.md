# kube-app

Application du projet Kube : un compteur Laravel avec MySQL, conteneurisé puis déployé en GitOps par ArgoCD sur le cluster de [`kube-infra`](https://github.com/KuberneFreeze/kube-infra).

Source d'origine : `sample-app-master` (Laravel 8, docker-compose). Elle a été mise à jour et sécurisée : voir [docs/app.md](docs/app.md).
Déploiement, sauvegardes, vérifications : [docs/deploy.md](docs/deploy.md).

## Contenu

| Dossier | Rôle |
|---|---|
| `src/` | Code Laravel 13 (PHP 8.4). |
| `Dockerfile`, `docker/` | Image multi-stage, non root, Apache sur 8080. |
| `charts/kube-app/` | Chart Helm : app + MySQL (chart officiel `mysql-innodbcluster`). |
| `deploy/` | Base et overlays kustomize lus par ArgoCD. |
| `.github/workflows/` | CI : tests, audit, validation des manifests, scan, push sur GHCR (privé). |

## Pod Invaders

Le dépôt contient aussi un jeu multijoueur dont les ennemis sont de vrais pods du cluster : code dans `game/`, chart dans `charts/pod-invaders/`, déploiement dans `deploy/game/`. Jouer, développer, publier : [docs/game.md](docs/game.md).

## API

| Méthode | Route | Rôle |
|---|---|---|
| `GET` | `/` | Page du compteur |
| `GET` | `/api/counter/count` | `{"value": N}` |
| `POST` | `/api/counter/add` | Ajoute 1, renvoie le total. Limité à 60 requêtes par minute et par IP. |
| `GET` | `/healthz` | Liveness (ne dépend pas de la BDD) |
| `GET` | `/readyz` | Readiness (BDD joignable) |

## Développement

```bash
cd src
composer install
cp .env.example .env && php artisan key:generate
php artisan test          # SQLite en mémoire
vendor/bin/pint --test    # style
composer audit            # failles connues
```

Image locale :

```bash
docker build -t kube-app:dev --build-arg VERSION=0.0.0-dev .
```

## Publier une version

```bash
git tag -a v1.0.0 -m "v1.0.0" && git push origin v1.0.0   # build, push GHCR, puis déploiement par ArgoCD
```

Release canary, versions défaillante et buguée, retour arrière, script de charge : [docs/release.md](docs/release.md).
