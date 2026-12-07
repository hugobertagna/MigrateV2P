# MigrateV2P

**Migration de machines virtuelles VMware vSphere / ESXi vers Proxmox VE, pilotée depuis une interface web.**

MigrateV2P lit l'inventaire de votre vCenter, vous laisse choisir les VM et leur destination, puis les copie vers Proxmox par vagues. Les VM gardent leurs adresses IP, et rien n'est jamais supprimé côté VMware.

![Inventaire MigrateV2P](docs/images/inventaire.png)

---

## Points clés

- **Sûr par conception** : aucune suppression ni modification côté VMware. En mode test, la VM source est rallumée après la copie. En mode bascule, elle reste éteinte mais intacte, ce qui permet un retour arrière immédiat.
- **IP conservées** : relevées via VMware Tools (ou saisies à la main), avec les MAC d'origine. La configuration réseau est réécrite **dans la copie**, jamais dans la source. Linux (netplan, NetworkManager, ifupdown) et Windows sont gérés.
- **Correspondances** : port group → bridge et tag VLAN, hôte ESXi → nœud Proxmox, datastore → stockage.
- **Vagues** : migrations par lots, parallélisme réglable, progression et journal en direct, reprise des VM non terminées.
- **Rapide** : utilise l'import ESXi natif de Proxmox, connecté directement aux hôtes ESXi.
- **Simple à déployer** : un seul exécutable sans dépendance, interface intégrée, état stocké dans un fichier JSON.
- **Mode démo** : essai complet sans aucune infrastructure.

## Démarrage rapide

### Avec les exécutables fournis

Les exécutables sont dans [`bin/`](bin/).

```bash
# Linux
chmod +x bin/migratev2p-linux-amd64
./bin/migratev2p-linux-amd64 -demo
```

```powershell
# Windows
.\bin\migratev2p-windows-amd64.exe -demo
```

Puis ouvrir **http://127.0.0.1:8080**.

### Depuis les sources

Go 1.24 ou plus récent, aucune dépendance externe :

```bash
go build -o migratev2p ./cmd/migratev2p
./migratev2p -demo
```

## Utilisation réelle

Le guide pas à pas est dans **[docs/INSTALLATION.md](docs/INSTALLATION.md)** : préparation du nœud Proxmox, service systemd, HTTPS et premier test.

En bref :

```bash
./migratev2p -set-password          # crée le compte de l'interface
./migratev2p -listen 0.0.0.0:8443   # lance le serveur
```

1. **Paramètres** : vCenter, jeton API Proxmox, identifiants root des hôtes ESXi, puis « Tester les connexions ».
2. **Correspondances** : réseaux, hôtes et datastores.
3. **Inventaire** : corriger les VM « À corriger », sélectionner les VM, créer une vague.
4. **Vagues** : lancer, suivre, démarrer les copies de test.

### Prérequis

| Composant | Version / besoin |
|---|---|
| vCenter | 6.7+ (API REST `/api`, ou ancienne API `/rest` détectée automatiquement) |
| ESXi | 6.5 à 8.0, accès root |
| Proxmox VE | 8.2+ ou 9.x, jeton API |
| Nœud Proxmox | `libguestfs-tools` ; pour Windows, `virt-v2v` et `virtio-win.iso` |
| Serveur MigrateV2P | accès SSH par clé en root vers les nœuds Proxmox |

### Options de la ligne de commande

| Option | Rôle | Défaut |
|---|---|---|
| `-config` | fichier de configuration | `migratev2p.json` |
| `-listen` | adresse d'écoute | `127.0.0.1:8080` |
| `-demo` | infrastructure simulée | désactivé |
| `-set-password` | définir l'utilisateur et le mot de passe de l'interface | — |

## Modes de migration

| | Mode test | Mode bascule |
|---|---|---|
| VM source | éteinte pendant la copie, puis **rallumée**, même en cas d'échec | éteinte proprement et **conservée intacte** |
| Copie Proxmox | cartes **débranchées** (`link_down=1`), démarrage manuel pour vérifier | **démarrée** avec le réseau |
| Usage | valider une migration sans risque pour la prod | basculer pour de bon |

## Documentation

- [Installation et premier test](docs/INSTALLATION.md)
- [Architecture et règles de sûreté](docs/ARCHITECTURE.md)
- [Document de conception](docs/superpowers/specs/2026-12-07-migration-esxi-proxmox-design.md)
- [Plan de développement](docs/superpowers/plans/2026-12-07-migratev2p.md)

## Développement

```bash
go test -race ./...     # tests unitaires et d'intégration (backends simulés)
go vet ./...
```

Compiler les exécutables :

```bash
GOOS=linux   GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/migratev2p-linux-amd64 ./cmd/migratev2p
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/migratev2p-windows-amd64.exe ./cmd/migratev2p
```

## Limites de la version 1.0

- Migration à froid uniquement. Le test sans coupure, par snapshot, est prévu pour la v2.
- Les VM avec un snapshot VMware doivent être consolidées avant la migration.
- vSAN, disques RDM, vTPM et VM chiffrées ne sont pas gérés.
- Version pas encore validée sur une infrastructure réelle. Commencez par un essai en mode test sur une VM non critique.

## Licence

Propriétaire. © 2026 Hugo Bertagna. Tous droits réservés.
