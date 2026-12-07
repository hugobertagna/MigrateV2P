# Installation et premier test

Ce guide suppose un vCenter, des hôtes ESXi en accès root et un nœud Proxmox cible (exemple : `pve3`).

## 1. Préparer le nœud Proxmox

```bash
# outils de préparation hors ligne
apt update && apt install -y libguestfs-tools
# Windows uniquement : virt-v2v et l'ISO des pilotes VirtIO
apt install -y virt-v2v
wget -O /var/lib/vz/template/iso/virtio-win.iso \
  https://fedorapeople.org/groups/virt/virtio-win/direct-downloads/stable-virtio/virtio-win.iso
```

Créer un jeton API (Datacenter → Permissions → API Tokens), par exemple `root@pam!migratev2p`, sans séparation des privilèges (ou avec `VM.Allocate`, `VM.Config.*`, `VM.PowerMgmt`, `Datastore.*`, `Sys.Modify`).

## 2. Installer MigrateV2P

Sur une machine Linux qui joint le vCenter, les ESXi et Proxmox (un conteneur ou une VM sur le Proxmox convient) :

```bash
install -m 0755 migratev2p-linux-amd64 /usr/local/bin/migratev2p
mkdir -p /etc/migratev2p && cd /etc/migratev2p
ssh-keygen -t ed25519 -N '' -f ~/.ssh/id_ed25519   # si besoin
ssh-copy-id root@pve3                              # clé pour la préparation hors ligne
migratev2p -set-password                           # compte de l'interface
migratev2p -listen 0.0.0.0:8443
```

Service systemd (facultatif) :

```ini
# /etc/systemd/system/migratev2p.service
[Unit]
Description=MigrateV2P
After=network-online.target

[Service]
WorkingDirectory=/etc/migratev2p
ExecStart=/usr/local/bin/migratev2p -listen 0.0.0.0:8443
Restart=on-failure

[Install]
WantedBy=multi-user.target
```

HTTPS : ajouter dans `migratev2p.json`

```json
"ui": { "tls_cert": "/etc/migratev2p/cert.pem", "tls_key": "/etc/migratev2p/key.pem" }
```

## 3. Configurer dans l'interface

1. **Paramètres** : URL du vCenter et compte, URL Proxmox (`https://pve3:8006`), ID et secret du jeton, identifiants root de chaque hôte ESXi (nom identique à celui affiché dans vCenter). Cocher « certificat auto-signé » si besoin, puis cliquer sur **Tester les connexions**.
2. **Correspondances** : associer chaque port group à un bridge et à un tag VLAN, chaque hôte à un nœud, chaque datastore à un stockage.

## 4. Premier test conseillé

1. Choisir **une VM Linux non critique**, marquée « Prête ».
2. Créer une vague en **mode test**, puis la lancer. La VM source s'éteint, est copiée, puis se rallume.
3. Une fois l'état « Prête à tester » affiché, cliquer sur **Démarrer la copie (réseau débranché)**.
4. Dans la console Proxmox, vérifier que la VM démarre et que `ip a` affiche la bonne IP sur `net0`.
5. Si tout est bon, refaire le test avec une VM Windows, puis passer en mode bascule.

## Dépannage

| Symptôme | Piste |
|---|---|
| « pas d'identifiants root pour l'hôte ESXi » | le nom saisi dans Paramètres doit être exactement celui de vCenter |
| « fichier .vmx introuvable » | vérifier que le stockage `mv2p-<hôte>` est actif dans Proxmox |
| « virt-customize absent » | `apt install libguestfs-tools` sur le nœud |
| Copie lente | l'import passe-t-il bien en direct par l'hôte ESXi ? (réseau 10 Gb conseillé) |
| IP absente après démarrage | consulter `/root/migratev2p-backup` (Linux) ou `C:\MigrateV2P\netconfig.log` (Windows) |
