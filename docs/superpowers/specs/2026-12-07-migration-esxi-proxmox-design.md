# Outil de migration VMware vSphere/ESXi → Proxmox VE — Design

Date : 2026-12-07 · Statut : brouillon à valider · Nom du produit : à définir

## 1. Intention et pourquoi

Hugo doit migrer des hôtes ESXi (gérés par un vCenter) vers Proxmox VE et ne veut pas le faire VM par VM à la main. Il veut un outil qui automatise la migration de bout en bout, avec une interface riche pour choisir précisément ce qui part et où.

Sa propre migration sert de premier vrai terrain de test. Si l'outil fonctionne bien, il deviendra un **produit commercial** vendu à d'autres organisations qui quittent VMware. Conséquence : rien de spécifique à l'infra de Hugo ne doit être codé en dur. Tout ce qui varie d'un environnement à l'autre (réseaux, stockage, nœuds, choix des VM) passe par la configuration et l'interface.

## 2. Objectifs

- Migrer des VM depuis vSphere (vCenter, et à terme ESXi standalone) vers un cluster ou des nœuds Proxmox VE, sans intervention manuelle VM par VM.
- Interface web riche : parcourir l'inventaire source (vCenter → datacenters → clusters → hôtes → VM), filtrer, sélectionner, définir la cible de chaque VM et valider avant lancement.
- **Correspondances** (mapping) éditables et sauvegardées :
  - cluster vSphere → cluster Proxmox ; hôte ESXi → nœud Proxmox cible (par VM ou par défaut) ;
  - port group / VLAN vSphere → bridge Proxmox + tag VLAN ;
  - datastore → stockage Proxmox cible ;
  - tags vSphere → tags Proxmox.
  Clusters et tags sont **optionnels** : l'environnement de Hugo n'en a a priori pas, mais un client en aura.
- **Conservation de l'adressage réseau** : la VM garde ses IP, masques, passerelles, DNS et adresses MAC après migration, sans reconfiguration manuelle, sous Linux comme sous Windows.
- Conversion de la configuration matérielle (CPU, RAM, disques, firmware BIOS/UEFI, ordre de boot) vers le modèle Proxmox.
- Migration par **vagues** planifiables (ex. lancer une vague la nuit), avec suivi en temps réel, journaux par VM, et rapport final.
- Deux modes de migration (section 6) : **test** et **bascule**.

## 3. Non-objectifs (première version)

- Migration à chaud / arrêt court (synchronisation incrémentale puis bascule) : prévu plus tard, potentiellement en fonction premium.
- Migration de Proxmox vers VMware, ou d'autres hyperviseurs (Hyper-V, etc.).
- Gestion du cycle de vie Proxmox après migration (sauvegardes, HA, monitoring).
- Licences, facturation, multi-tenant SaaS : à traiter quand la question commerciale se posera.

## 4. Anti-objectifs (échec même si « ça marche »)

- **L'outil ne supprime ni ne modifie jamais rien côté VMware**, dans aucun mode. Seules actions autorisées côté source : lecture d'inventaire, lecture de la config réseau publiée par VMware Tools, extinction propre de la VM et son rallumage (mode test). En v2 seulement : création/suppression d'un snapshot temporaire créé par l'outil lui-même. L'intérieur de l'OS invité source n'est jamais modifié. Le ménage côté ESXi reste manuel.
- Une copie de test ne doit jamais perturber la prod (conflit d'IP/MAC sur le réseau).
- Pas d'écrasement d'une VM ou d'un disque existant sur Proxmox (VMID déjà pris, disque existant → erreur, pas d'écrasement).
- Pas de secrets en clair (mots de passe vCenter/Proxmox/invités) dans les journaux ou la base.

## 5. Contraintes

- Source : vCenter + ESXi 6.5 à 8.0 (plage supportée par l'import natif Proxmox). Environnement de Hugo : vCenter, probablement sans clusters ni tags. Nombre de VM, mix d'OS et type de stockage : non précisés (à relever à l'inventaire).
- Cible : Proxmox VE 8.2+ / 9.x. Cible du premier test : le nœud **`pve3`** de Hugo, qui **n'est pas vierge** (VM/CT existants : 100, 101, 102, 500, 998, 999, template 9000 ; stockages `localnetwork`, `backup-nas`). L'outil doit donc cohabiter avec l'existant : VMID libres attribués automatiquement, aucun écrasement, bridges existants réutilisés via le mapping.
- Accès : Hugo a un accès **root partout** (vCenter, chaque hôte ESXi, nœuds Proxmox, y compris SSH).
- Parc de Hugo (nombre de VM, part de Windows, cas particuliers) et échéance : non précisés. L'inventaire de l'outil les révélera ; v1 vise tout le périmètre de la section 2.
- Produit destiné à la prod de clients : robustesse, reprise sur erreur, traçabilité priment sur la vitesse de développement.
- Distribution simple chez un client : un seul binaire (ou une image) à installer.

## 6. Modes de migration

Migration **à froid** uniquement en v1.

### Mode test (v1 : avec courte extinction, décision de Hugo « améliorable plus tard »)
But : valider qu'une VM migre correctement sans risque réseau pour la prod.
1. Extinction propre de la VM source (l'import natif Proxmox exige une VM éteinte).
2. Copie des disques vers Proxmox.
3. **Rallumage automatique de la VM source** dès la fin de la copie (ou en cas d'échec).
4. La VM est créée sur Proxmox avec ses cartes réseau **déconnectées** (`link_down=1`) ou sur un bridge isolé choisi par l'utilisateur, pour éviter tout conflit d'IP/MAC avec l'originale.
5. L'utilisateur peut la démarrer et vérifier : boot, réapplication des IP, services.

v2 : mode test **sans coupure** (copie depuis un snapshot VMware pendant que la source tourne), via le moteur de transfert maison. Il faudra alors un journal persistant des snapshots créés par l'outil, nettoyés automatiquement au redémarrage après un plantage (choix de Claude).

### Mode bascule
1. Extinction propre de la VM source (arrêt invité via VMware Tools, extinction forcée seulement si l'utilisateur l'a autorisé).
2. Copie complète des disques.
3. Création et démarrage de la VM sur Proxmox, réseau branché.
4. La source reste **éteinte et intacte** : retour arrière immédiat possible en la rallumant (après avoir éteint la copie Proxmox).

## 7. Approches envisagées

| Approche | Principe | Pour | Contre |
|---|---|---|---|
| A. Orchestrer l'import natif Proxmox | L'outil fait inventaire, mapping, IP, vagues, suivi ; la copie passe par l'assistant d'import ESXi de Proxmox via son API | Rapide à construire, moteur de copie maintenu par Proxmox | Dépendance à ses performances (lenteurs signalées) et à ses limites via vCenter, moins de contrôle des erreurs |
| B. Moteur de transfert maison | Export des disques via API vSphere, conversion avec virt-v2v / qemu-img sur un worker, envoi vers Proxmox | Contrôle total, débit optimisable, injection VirtIO intégrée | Long à fiabiliser, machine de conversion en plus |
| **C. Hybride (choisie)** | Interface « moteur de transfert » interchangeable ; v1 = import natif Proxmox, moteur maison ajouté plus tard si besoin | Migration de Hugo rapide, produit évolutif | Une abstraction à concevoir proprement dès le départ |

**Choix : C**, validé par Hugo.

## 8. Décisions prises (le « comment » décidé)

- **Stack** (proposition de Claude, acceptée par défaut) : backend en **Go** (un seul binaire), interface web servie par le backend, base locale embarquée pour l'état (inventaires, mappings, vagues, journaux).
- **Accès** : vCenter pour l'inventaire et le pilotage des VM (extinction/rallumage) ; **connexion directe à chaque hôte ESXi** pour la copie (l'import natif est bien plus rapide et moins limité en direct que via vCenter). L'outil crée sur Proxmox un stockage de type `esxi` par hôte source au besoin, et le retire après usage s'il l'a créé lui-même.
- **Moteur de transfert** : interface interchangeable ; implémentation v1 = import natif Proxmox (stockage `esxi` + import de VM via l'API Proxmox).
- **La VM source n'est jamais modifiée de l'intérieur** (choix de Claude, cohérent avec la section 4) : toute la préparation se fait **hors ligne sur la copie**, sur le nœud Proxmox cible, via SSH root, avec les outils libguestfs (`virt-customize`, `virt-v2v-in-place` pour Windows) installés sur ce nœud. Pas de machine de conversion séparée, pas d'identifiants invités à stocker.
- **Conservation des IP** :
  - *Avant* migration : relevé **en lecture seule** de la config réseau publiée par VMware Tools dans l'API vSphere (IP, préfixe, passerelle/routes, DNS, par carte avec sa MAC) — aucun identifiant invité nécessaire. Si VMware Tools est absent ou incomplet : saisie/validation manuelle dans l'interface. La config relevée est toujours affichée pour validation avant lancement.
  - Conservation des **adresses MAC** sur les cartes VirtIO.
  - *Après* copie, hors ligne sur le disque : écriture d'une config réseau statique liée aux MAC (Linux : netplan / NetworkManager / ifupdown selon la distribution détectée, ce qui neutralise le renommage `ens192` → `ens18`) ; Windows : script de premier démarrage qui applique l'IP fixe à la nouvelle carte VirtIO et nettoie l'ancienne carte fantôme. Installation de qemu-guest-agent quand c'est possible.
- **Pilotes VirtIO Windows** : injectés hors ligne dans la copie (`virt-v2v-in-place` / ISO virtio-win) pour un boot direct en VirtIO SCSI.
- **Règle de non-suppression** côté VMware (section 4).
- **Migration par vagues** avec planification horaire.

## 9. Laissé au builder

- Choix de la base embarquée, du framework front, de la librairie vSphere (govmomi attendu) et du client API Proxmox.
- Format exact de stockage des mappings et des vagues.
- Stratégie de parallélisme (nombre de migrations simultanées par hôte source / nœud cible) et ses valeurs par défaut.
- Mécanique précise d'injection VirtIO et de réapplication réseau par famille d'OS, tant que les cas de la section 8 sont couverts.
- Authentification de l'interface web (au minimum un compte admin local, HTTPS).
- Nom du produit.
