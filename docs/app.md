# Application : mise à jour et sécurité

## Audit de départ

`composer audit` sur le `composer.lock` d'origine : **52 failles dans 14 paquets**, dont 1 critique et 2 hautes dans `laravel/framework`, et 7 hautes dans `league/commonmark`. Deux paquets sont abandonnés (`fruitcake/laravel-cors`, `swiftmailer`). Laravel 8 n'a plus de correctifs depuis janvier 2023, donc il n'existe aucun correctif en 8.x.

Après la migration : `composer audit` donne 0 faille, et `trivy image` donne 0 HIGH ou CRITICAL corrigeable.

## Corrections

| Avant | Après |
|---|---|
| Laravel 8.83, PHP 8.2 | Laravel 13 (support jusqu'en mars 2028), PHP 8.4 (jusqu'en décembre 2028) |
| sanctum, laravel-cors, laravel-mix, axios, lodash | Supprimés : rien ne les utilisait |
| `GET /api/counter/add` modifie les données | `POST`, limité par IP (`COUNTER_WRITE_PER_MINUTE`, 60 par défaut, partagé entre replicas via le cache BDD) |
| jQuery chargé depuis un CDN | `fetch()` natif. CSP stricte avec nonce, aucun script externe |
| Aucun en-tête de sécurité | CSP, HSTS, `X-Frame-Options`, `X-Content-Type-Options`, `Referrer-Policy`, `Permissions-Policy` |
| `TrustProxies` non configuré | `TRUSTED_PROXIES` (réseau des pods), seuls les en-têtes `X-Forwarded-*` |
| `APP_KEY` et mots de passe dans le compose, `APP_DEBUG=true` | Secrets injectés par Kubernetes. Image en `APP_ENV=production`, `APP_DEBUG=false` |
| `mysql_native_password` | Défaut MySQL (`caching_sha2_password`) |
| Factory cassée (`counter` au lieu de `count`) | Corrigée |
| Image : root, `composer:latest`, dépendances de dev, git/p7zip | Multi-stage épinglé par digest, `--no-dev`, UID 10001, port 8080, `ServerTokens Prod`, `expose_php=Off`, rootfs en lecture seule possible (seul `storage/` est écrit) |
| Pas de sonde | `/healthz` et `/readyz`, sans session ni cookie |

## Variables d'environnement

| Variable | Exemple | Note |
|---|---|---|
| `APP_KEY` | `base64:…` | Secret. `php artisan key:generate --show` |
| `APP_URL` | `https://app.<ip>.sslip.io` | |
| `DB_CONNECTION`, `DB_HOST`, `DB_PORT`, `DB_DATABASE` | `mysql`, … | |
| `DB_USERNAME`, `DB_PASSWORD` | | Secret |
| `CACHE_STORE` | `database` | Partagé entre replicas (limite de débit) |
| `SESSION_DRIVER` | `cookie` | Sans état côté serveur |
| `SESSION_SECURE_COOKIE` | `true` | Cookie seulement en HTTPS |
| `TRUSTED_PROXIES` | `10.42.0.0/16` | CIDR des pods k3s |
| `APP_FAULTY`, `APP_BUGGY` | `false` | Positionnés au build, pour les images de démo uniquement |
| `APP_VERSION` | `1.2.0` | Positionné au build. Renvoyé dans l'en-tête `X-App-Version` |

## Contraintes d'exécution

- `storage/` et `/tmp` doivent être inscriptibles (emptyDir). L'entrypoint recrée l'arborescence de `storage/`.
- Les migrations (`php artisan migrate --force`) tournent dans un Job dédié, pas au démarrage du pod.
