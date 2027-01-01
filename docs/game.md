# Pod Invaders

Un Space Invaders multijoueur dont chaque ennemi est un vrai pod. Trois tirs détruisent une créature : le serveur supprime son pod, Kubernetes en crée un autre, et une nouvelle créature apparaît, dessinée d'après le nom du nouveau pod. Une couleur par nœud.

## Jouer

1. Grand écran : `https://game.<domaine>/screen`, connexion avec `alice` (groupe `k8s-admins`).
2. Joueurs : scanner le QR code. Un doigt vise et tire. Au clavier : flèches et espace.
3. Sur le grand écran : **Lancer 90 s**. Les tirs ne comptent que pendant une partie.

**Autoscaling :** choisir 50 bots. KEDA passe de 2 à 6 serveurs, puis revient à 2 quand on remet 0.

**Changer le code** ferme l'entrée aux anciens QR codes. Les joueurs déjà connectés restent.

## Comment ça marche

```mermaid
flowchart LR
  P[Téléphones] -->|WebSocket, port 8080| S[Serveurs de jeu x2 à 6<br>namespace game]
  E[Grand écran] -->|login, port 8081| S
  S <-->|scores, tirs| V[(Valkey)]
  S -->|lit et supprime des pods| K[API Kubernetes]
  K --> A[12 pods cibles<br>namespace arena]
```

- La position des ennemis dépend seulement de l'heure : serveurs et navigateurs la calculent chacun de leur côté.
- Chaque serveur gère ses joueurs. Valkey compte les tirs reçus, donc un pod n'est détruit qu'une fois, même touché depuis deux serveurs.
- Un serveur qui s'arrête renvoie ses joueurs vers un autre. Nom et score sont gardés.
- Si Valkey redémarre, les scores sont perdus et le jeu continue.

## Limites de sécurité

| Risque | Limite |
|---|---|
| Serveur de jeu piraté | son seul droit : lire et supprimer des pods dans `arena` (Role dans `kube-infra`) |
| Trop de suppressions | 2 par seconde pour tout le jeu, seulement pendant une partie |
| Inconnu sur Internet | le code du QR code ; lancer une partie demande un login `k8s-admins` |
| Pseudo choquant sur le grand écran | les noms sont générés |
| Pod cible détourné | aucun accès réseau, aucun jeton Kubernetes |

## Développer

Sans cluster, avec de faux pods :

```bash
docker run -d --rm --name valkey -p 127.0.0.1:6379:6379 valkey/valkey:9.2.2-alpine
cd game
FLEET=fake go run . serve       # grand écran : http://localhost:8081/screen
go test -race ./...
```

Pour jouer depuis un téléphone du même réseau : ajouter `PUBLIC_URL=http://<ip du PC>:8080`.

Les règles du jeu (`game/internal/game/rules.go`) ont une copie dans `game/web/assets/game.js` : modifier les deux.

## Publier

```bash
git tag -a game-v0.2.0 -m "game-v0.2.0" && git push origin game-v0.2.0
```

La CI teste, scanne, pousse l'image, puis modifie la version dans `deploy/game/overlays/prod`. ArgoCD déploie. Retour arrière : `scripts/set-version.sh 0.1.0 pod-invaders`, puis commit et push.
