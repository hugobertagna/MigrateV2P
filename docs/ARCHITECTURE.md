# Architecture de MigrateV2P

## Vue générale

```
                ┌──────────────────────────── MigrateV2P (un binaire Go) ───────────────────────────┐
 Navigateur ──► │ web/ (HTML, CSS, JS intégrés)  ──►  internal/api  (REST + auth + anti-CSRF)        │
                │                                        │                                            │
                │                         ┌──────────────┼───────────────┐                            │
                │                         ▼              ▼               ▼                            │
                │                 internal/vsphere  internal/engine  internal/store (JSON 0600)      │
                │                         │          │      │                                         │
                │                         │          │      └─► internal/prep ──(SSH)──┐             │
                │                         │          └─► internal/proxmox ──(API)──┐    │             │
                └─────────────────────────┼────────────────────────────────────────┼────┼─────────────┘
                                          ▼                                        ▼    ▼
                                vCenter (API REST /api)                  Proxmox VE (nœud cible)
                                          │                                        │
                                          ▼                                        │ import natif ESXi
                                   Hôtes ESXi  ◄───────────────────────────────────┘ (connexion directe)
```

## Paquets

| Paquet | Responsabilité |
|---|---|
| `cmd/migratev2p` | point d'entrée : options `-config`, `-demo`, `-listen`, `-set-password` |
| `internal/config` | fichier de configuration (écrit en `0600`), hachage du mot de passe de l'interface |
| `internal/model` | types métier (VM source, cartes réseau, correspondances, vagues, étapes) et vérifications avant migration |
| `internal/vsphere` | client REST vCenter 7.0 U2+ : inventaire, réseau invité relevé par VMware Tools, arrêt et rallumage. **Aucune opération de suppression ou de reconfiguration.** |
| `internal/proxmox` | client API Proxmox par jeton : nœuds, bridges, stockages, VMID, stockage d'import `esxi`, `import-metadata`, création de VM, suivi des tâches |
| `internal/engine` | moteur de vagues : machine à étapes, parallélisme, reprise, mode test et mode bascule, import natif (`native.go`) |
| `internal/guestnet` | génération des configurations réseau invité (netplan, NetworkManager, ifupdown, PowerShell) |
| `internal/prep` | préparation hors ligne de la **copie** sur le nœud Proxmox via SSH (`virt-customize`, `virt-v2v-in-place`) |
| `internal/api` | API REST, backend réel et backend démo |
| `internal/demo` | infrastructure simulée (vCenter, 3 hôtes, 9 VM, nœud `pve3`) |
| `web` | interface intégrée au binaire avec `go:embed` |

## Déroulé d'une VM dans une vague

| Étape | Mode test | Mode bascule |
|---|---|---|
| 1. Vérifications | pas de snapshot, données réseau valides (IP facultatives) | idem |
| 2. Extinction source | arrêt propre via VMware Tools (extinction forcée seulement si autorisée) | idem |
| 3. Copie | VMID libre revérifié, stockage `esxi` vers l'hôte, `import-metadata`, `qm create` avec `import-from` | idem |
| 4. Source rallumée | oui, **même en cas d'échec ou d'annulation** | — (source laissée éteinte) |
| 5. Préparation hors ligne | pilotes VirtIO (Windows) et réseau réécrit dans la copie | idem |
| 6. Démarrage | — (copie réseau débranché, démarrage manuel) | démarrage de la copie |

## Règles de sûreté

- L'interface `engine.Source` ne contient que `PowerState`, `GuestShutdown`, `PowerOff` et `PowerOn`. Un test (`TestSourceInterfaceHasNoDestructiveMethod`) échoue si une méthode destructive y est ajoutée.
- Sur Proxmox, rien n'est écrasé : les VMID viennent de `/cluster/nextid` et sont revérifiés juste avant la copie.
- En mode test, les cartes réseau de la copie sont créées avec `link_down=1` pour éviter tout conflit d'IP ou de MAC avec la VM d'origine.
- Les données saisies (IP, MAC, chemins de volume) sont validées avant d'apparaître dans une commande ou un script.
- Les secrets ne sont jamais renvoyés par l'API, et le fichier de configuration est en `0600`.
- L'interface envoie des en-têtes de sécurité (CSP, `X-Frame-Options`). Les requêtes qui modifient quelque chose doivent être en JSON, ce qui bloque les attaques CSRF.

## Conservation des IP

1. **Relevé** : l’API vSphere `guest/networking` donne les IP, préfixes, passerelles et DNS par MAC. Si VMware Tools est absent, on peut les saisir dans l’interface. **Sans IP connue, le réseau de la copie est laissé tel quel** (seuls les pilotes VirtIO sont injectés pour Windows).
2. **MAC** : chaque carte VirtIO reprend la MAC de la carte VMware.
3. **Linux** : un fichier `.link` systemd nomme chaque carte `netN` d'après sa MAC, puis une configuration statique est écrite pour la pile détectée. L'ancienne configuration est sauvegardée dans `/root/migratev2p-backup`.
4. **Windows** : `virt-v2v-in-place` injecte les pilotes VirtIO. Un script PowerShell de premier démarrage applique l'IP à la carte qui porte la même MAC et retire les anciennes cartes VMware fantômes.
