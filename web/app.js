/* MigrateV2P — interface web (vanilla JS, aucune dépendance) */
'use strict';

const $ = (s, r = document) => r.querySelector(s);
const $$ = (s, r = document) => Array.from(r.querySelectorAll(s));
const esc = (v) => String(v ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));

const ICONS = {
  grid: '<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>',
  server: '<rect x="3" y="4" width="18" height="7" rx="2"/><rect x="3" y="13" width="18" height="7" rx="2"/><path d="M7 7.5h.01M7 16.5h.01"/>',
  link: '<path d="M10 13a5 5 0 0 0 7.07 0l3-3a5 5 0 0 0-7.07-7.07l-1 1"/><path d="M14 11a5 5 0 0 0-7.07 0l-3 3a5 5 0 0 0 7.07 7.07l1-1"/>',
  layers: '<path d="m12 3 9 5-9 5-9-5 9-5Z"/><path d="m3 13 9 5 9-5"/>',
  settings: '<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.8l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-1.8-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.8.3l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1a1.7 1.7 0 0 0 .3-1.8 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.8l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.8.3H9a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.8-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.8V9a1.7 1.7 0 0 0 1.5 1H21a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1Z"/>',
  search: '<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>',
  refresh: '<path d="M21 12a9 9 0 1 1-2.64-6.36"/><path d="M21 3v6h-6"/>',
  check: '<path d="m5 12 5 5 9-10"/>',
  x: '<path d="M6 6l12 12M18 6 6 18"/>',
  arrow: '<path d="M5 12h14m0 0-5-5m5 5-5 5"/>',
  play: '<path d="M7 5v14l11-7L7 5Z"/>',
  stop: '<rect x="6" y="6" width="12" height="12" rx="2"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  chevron: '<path d="m9 6 6 6-6 6"/>',
  alert: '<path d="M12 9v4m0 4h.01"/><path d="M10.3 3.9 2.4 17.6A2 2 0 0 0 4.1 20.6h15.8a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0Z"/>',
  info: '<circle cx="12" cy="12" r="9"/><path d="M12 16v-4m0-4h.01"/>',
  power: '<path d="M12 3v9"/><path d="M6.3 7.3a8 8 0 1 0 11.4 0"/>',
  shield: '<path d="M12 3 4 6v6c0 5 3.5 8 8 9 4.5-1 8-4 8-9V6l-8-3Z"/><path d="m9 12 2 2 4-4"/>',
  inbox: '<path d="M3 13h5l2 3h4l2-3h5"/><path d="M5 5h14l2 8v6H3v-6l2-8Z"/>',
  save: '<path d="M5 3h11l3 3v13a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2Z"/><path d="M8 3v6h8"/><rect x="7" y="13" width="10" height="6" rx="1"/>',
  trash: '<path d="M4 7h16M10 11v6M14 11v6M6 7l1 13h10l1-13M9 7V4h6v3"/>',
};
const icon = (n, cls = 'i') => `<svg class="${cls}" viewBox="0 0 24 24" aria-hidden="true">${ICONS[n] || ''}</svg>`;

const S = {
  status: null, inv: null, target: null, maps: null, waves: [],
  sel: new Set(), host: '', q: '', os: '', ready: '',
  timer: null,
};

/* ---------- API ---------- */
async function api(method, path, body) {
  const opt = { method, headers: {} };
  if (body !== undefined) { opt.headers['Content-Type'] = 'application/json'; opt.body = JSON.stringify(body); }
  const r = await fetch(path, opt);
  let data = null;
  try { data = await r.json(); } catch { /* vide */ }
  if (!r.ok) {
    const e = new Error((data && data.error) || `Erreur ${r.status}`);
    e.problems = data && data.problems;
    throw e;
  }
  return data;
}

function toast(msg, bad = false, list = null) {
  const t = document.createElement('div');
  t.className = 'toast' + (bad ? ' bad' : '');
  t.innerHTML = esc(msg) + (list && list.length ? '<ul>' + list.map((x) => `<li>${esc(x)}</li>`).join('') + '</ul>' : '');
  $('#toasts').appendChild(t);
  setTimeout(() => t.remove(), list ? 9000 : 4500);
}
const fail = (e) => toast(e.message, true, e.problems);

/* ---------- helpers ---------- */
const gb = (n) => (n >= 1024 ? (n / 1024).toFixed(1).replace('.', ',') + ' To' : n + ' Go');
const ram = (mb) => (mb >= 1024 ? Math.round(mb / 1024) + ' Go' : mb + ' Mo');
const fmtTime = (t) => (t ? new Date(t).toLocaleString('fr-FR', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' }) : '—');
const hhmmss = (t) => new Date(t).toLocaleTimeString('fr-FR');
const totalGB = (vm) => (vm.disks || []).reduce((a, d) => a + d.size_gb, 0);
const isBlocked = (vm) => (vm.issues || []).some((i) => i.severity === 'block');
const osLabel = (vm) => ({ linux: 'Linux', windows: 'Windows' }[vm.os_family] || 'Autre');
const prettyOS = (g) => String(g || '').replace(/_64$/, '').replace(/_/g, ' ').toLowerCase().replace(/\b\w/g, (c) => c.toUpperCase()) || '—';
const ips = (vm) => (vm.nics || []).flatMap((n) => (n.ips || []).map((i) => i.address));
const allVMs = () => (S.inv ? S.inv.hosts.flatMap((h) => h.vms) : []);
const vmById = (id) => allVMs().find((v) => v.id === id);
function applyBars(root = document) { $$('[data-pct]', root).forEach((el) => { el.style.width = Math.max(0, Math.min(100, +el.dataset.pct)) + '%'; }); }
function bar(pct, cls = '') { return `<div class="bar ${cls}"><span data-pct="${pct}"></span></div>`; }

const STATUS = {
  pending: ['neutral', 'En attente'], running: ['info', 'En cours'], done: ['ok', 'Terminée'], failed: ['bad', 'En échec'], skipped: ['neutral', 'Ignorée'],
};
const statusPill = (s, labels = {}) => { const [c, l] = STATUS[s] || ['neutral', s]; return `<span class="pill ${c}">${esc(labels[s] || l)}</span>`; };
const modePill = (m) => (m === 'test' ? '<span class="pill brand plain">Mode test</span>' : '<span class="pill warn plain">Mode bascule</span>');

function readiness(vm) {
  const is = vm.issues || [];
  if (!is.length) return '<span class="pill ok">Prête</span>';
  return '<div class="pills">' + is.map((i) => `<span class="pill ${i.severity === 'block' ? 'bad' : 'warn'}">${esc(shortIssue(i))}</span>`).join('') + '</div>';
}
function shortIssue(i) {
  return { no_ip: 'IP inconnues', snapshots: 'Snapshot existant', windows_virtio: 'VirtIO injecté', unknown_os: 'OS inconnu', read_error: 'Lecture impossible' }[i.code] || i.message;
}

function setHeader(title, crumbs = '', actions = '') {
  $('#title').textContent = title;
  $('#crumbs').innerHTML = crumbs;
  $('#top-actions').innerHTML = actions;
  document.title = title + ' · MigrateV2P';
}

function mapsComplete() {
  const pgs = new Set(), hosts = new Set(), dss = new Set();
  allVMs().forEach((v) => { (v.nics || []).forEach((n) => pgs.add(n.port_group)); hosts.add(v.host); (v.disks || []).forEach((d) => dss.add(d.datastore)); });
  const m = S.maps || { networks: {}, hosts: {}, datastores: {} };
  const missing = [...pgs].filter((p) => !(m.networks[p] && m.networks[p].bridge)).length
    + [...hosts].filter((h) => !m.hosts[h]).length + [...dss].filter((d) => !m.datastores[d]).length;
  return { total: pgs.size + hosts.size + dss.size, missing };
}

async function loadBase(refresh = false) {
  const [inv, maps] = await Promise.all([api('GET', '/api/inventory' + (refresh ? '?refresh=1' : '')), api('GET', '/api/mappings')]);
  S.inv = inv; S.maps = maps;
  if (!S.target) S.target = await api('GET', '/api/target').catch(() => null);
}

/* ---------- router ---------- */
const ROUTES = { '': overview, inventory, mappings, waves, wave: waveDetail, settings };
async function route() {
  clearInterval(S.timer); S.timer = null;
  closeDrawer(); closeModal();
  const [name, arg] = location.hash.replace(/^#\/?/, '').split('/');
  const fn = ROUTES[name] || overview;
  const navName = name === 'wave' ? 'waves' : (name || 'overview');
  $$('#nav a').forEach((a) => a.classList.toggle('active', a.dataset.route === navName));
  const view = $('#view');
  view.innerHTML = S.inv || name === 'settings' || name === 'waves' || name === 'wave'
    ? '<div class="card card-b"><div class="skeleton"></div></div>'
    : `<div class="card"><div class="empty"><span class="spinner" aria-hidden="true"></span><strong>Lecture de l’inventaire vCenter…</strong><span>Toutes les VM de tous les hôtes sont lues une première fois. Avec beaucoup d’hôtes, comptez 1 à 2 minutes, puis les pages s’ouvrent instantanément.</span></div></div>`;
  try { await fn(view, arg); applyBars(view); } catch (e) {
    view.innerHTML = `<div class="card"><div class="empty">${icon('alert')}<strong>Impossible de charger cette page</strong><span>${esc(e.message)}</span><button class="btn" data-act="retry">Réessayer</button></div></div>`;
  }
  updateSelbar();
}

/* ---------- vue d'ensemble ---------- */
async function overview(view) {
  setHeader("Vue d'ensemble", '', `<a class="btn primary" href="#/inventory">${icon('plus')}Nouvelle vague</a>`);
  await loadBase();
  S.waves = await api('GET', '/api/waves');
  const vms = allVMs();
  const ready = vms.filter((v) => !isBlocked(v)).length;
  const blocked = vms.length - ready;
  const doneWaves = S.waves.filter((w) => w.status === 'done').length;
  const mc = mapsComplete();
  const migrated = S.waves.reduce((a, w) => a + w.done, 0);
  const steps = [
    [true, 'Connexions vCenter et Proxmox', S.status && S.status.demo ? 'Mode démo actif' : 'Vérifiables dans Paramètres', '#/settings'],
    [mc.missing === 0, 'Correspondances réseau, hôtes et stockage', mc.missing ? `${mc.missing} élément(s) à associer sur ${mc.total}` : 'Tout est associé', '#/mappings'],
    [S.waves.length > 0, 'Première vague en mode test', S.waves.length ? `${S.waves.length} vague(s) créée(s)` : 'Sélectionnez des VM dans l’inventaire', '#/inventory'],
    [S.waves.some((w) => w.mode === 'cutover' && w.status === 'done'), 'Bascule en production', 'Quand les tests sont validés', '#/waves'],
  ];
  view.innerHTML = `
  <div class="grid g4">
    ${kpi('server', 'VM inventoriées', vms.length, `${S.inv.hosts.length} hôte(s) ESXi`)}
    ${kpi('check', 'Prêtes à migrer', ready, `${gb(vms.filter((v) => !isBlocked(v)).reduce((a, v) => a + totalGB(v), 0))} au total`)}
    ${kpi('alert', 'À corriger', blocked, blocked ? 'IP à saisir ou snapshot' : 'Aucun blocage')}
    ${kpi('layers', 'VM migrées', migrated, `${doneWaves} vague(s) terminée(s)`)}
  </div>
  <div class="grid g2">
    <section class="card">
      <div class="card-h"><div><h2>Étapes</h2><p class="subtle">Le chemin conseillé pour migrer sans risque</p></div></div>
      <div class="checklist">${steps.map(([ok, t, d, href]) => `<a href="${href}"><span class="st ${ok ? 'done' : ''}">${ok ? icon('check') : ''}</span><span class="grow"><strong>${esc(t)}</strong><br><span class="subtle">${esc(d)}</span></span>${icon('chevron')}</a>`).join('')}</div>
    </section>
    <section class="card">
      <div class="card-h"><div><h2>Vagues récentes</h2><p class="subtle">Les 5 dernières</p></div><a class="btn sm" href="#/waves">Tout voir</a></div>
      ${S.waves.length ? `<div class="table-wrap"><table><thead><tr><th>Vague</th><th>Mode</th><th>VM</th><th>Statut</th></tr></thead><tbody>
        ${S.waves.slice(0, 5).map((w) => `<tr class="row" data-href="#/wave/${esc(w.id)}"><td><span class="name">${esc(w.name)}</span><br><span class="subtle">${fmtTime(w.created)}</span></td><td>${modePill(w.mode)}</td><td class="num">${w.done}/${w.total}</td><td>${statusPill(w.status, { done: 'Terminée' })}</td></tr>`).join('')}
      </tbody></table></div>` : `<div class="empty">${icon('inbox')}<span>Aucune vague pour l’instant.</span><a class="btn sm" href="#/inventory">Choisir des VM</a></div>`}
    </section>
  </div>
  <div class="callout">${icon('shield')}<p><strong>MigrateV2P ne supprime jamais rien côté VMware.</strong> Les VM sources restent intactes : en mode test elles sont rallumées après la copie, en mode bascule elles restent éteintes pour un retour arrière immédiat.</p></div>`;
}
function kpi(ic, label, value, sub) {
  return `<div class="card kpi"><span class="label">${icon(ic)}${esc(label)}</span><span class="value num">${esc(value)}</span><span class="subtle">${esc(sub)}</span></div>`;
}

/* ---------- inventaire ---------- */
async function inventory(view) {
  await loadBase();
  renderInventory(view);
}
function filteredVMs() {
  const q = S.q.trim().toLowerCase();
  return (S.inv.hosts.filter((h) => !S.host || h.name === S.host)).flatMap((h) => h.vms).filter((v) => {
    if (S.os && v.os_family !== S.os) return false;
    if (S.ready === 'ready' && isBlocked(v)) return false;
    if (S.ready === 'blocked' && !isBlocked(v)) return false;
    if (!q) return true;
    return [v.name, v.guest_os, v.host, ...ips(v)].join(' ').toLowerCase().includes(q);
  });
}
function renderInventory(view) {
  setHeader('Inventaire', `Source · ${esc(S.inv.source)}`, `<span class="subtle inline">Mis à jour ${fmtTime(S.inv.updated)}</span><button class="btn" data-act="refresh-inv">${icon('refresh')}Rafraîchir</button>`);
  const vms = filteredVMs();
  const all = allVMs();
  const badHosts = S.inv.hosts.filter((h) => h.error);
  view.innerHTML = `
  ${badHosts.length ? `<div class="callout warn">${icon('alert')}<p>${badHosts.length} hôte(s) illisible(s) : ${badHosts.map((h) => `<strong>${esc(h.name)}</strong> (${esc(h.error)})`).join(', ')}. Les autres hôtes sont affichés normalement.</p></div>` : ''}
  <div class="split">
    <section class="card side" aria-label="Hôtes">
      <div class="hosts">
        <div class="group">${esc(S.inv.source)}</div>
        <button class="host ${!S.host ? 'active' : ''}" data-host=""><span>Tous les hôtes</span><span class="count">${all.length}</span></button>
        ${S.inv.hosts.map((h) => `<button class="host ${S.host === h.name ? 'active' : ''}" data-host="${esc(h.name)}" ${h.error ? `title="${esc(h.error)}"` : ''}><span>${esc(h.name)}</span>${h.error ? '<span class="pill bad plain">Erreur</span>' : `<span class="count">${h.vms.length}</span>`}</button>`).join('')}
      </div>
    </section>
    <section class="card fill" aria-label="Machines virtuelles">
      <div class="toolbar">
        <label class="search"><span class="sr">Rechercher</span>${icon('search')}<input class="input" id="q" type="search" placeholder="Nom, IP, OS…" value="${esc(S.q)}"></label>
        <label><span class="sr">Système</span><select class="input" id="f-os"><option value="">Tous les OS</option><option value="linux" ${S.os === 'linux' ? 'selected' : ''}>Linux</option><option value="windows" ${S.os === 'windows' ? 'selected' : ''}>Windows</option><option value="other" ${S.os === 'other' ? 'selected' : ''}>Autre</option></select></label>
        <div class="seg" role="group" aria-label="Préparation">
          <button data-ready="" class="${!S.ready ? 'on' : ''}">Toutes</button><button data-ready="ready" class="${S.ready === 'ready' ? 'on' : ''}">Prêtes</button><button data-ready="blocked" class="${S.ready === 'blocked' ? 'on' : ''}">À corriger</button>
        </div>
      </div>
      <div class="table-wrap"><table>
        <thead><tr><th><input type="checkbox" id="sel-all" aria-label="Tout sélectionner"></th><th>VM</th><th>Hôte</th><th>Adresses IP</th><th>vCPU · RAM</th><th>Disques</th><th>État</th><th>Préparation</th><th></th></tr></thead>
        <tbody>${vms.length ? vms.map(vmRow).join('') : `<tr><td colspan="9"><div class="empty">${icon('search')}<span>Aucune VM ne correspond.</span></div></td></tr>`}</tbody>
      </table></div>
    </section>
  </div>`;
  const selAll = $('#sel-all');
  const selectable = vms.filter((v) => !isBlocked(v));
  selAll.checked = selectable.length > 0 && selectable.every((v) => S.sel.has(v.id));
  selAll.indeterminate = !selAll.checked && selectable.some((v) => S.sel.has(v.id));
  updateSelbar();
}
function vmRow(v) {
  const blocked = isBlocked(v);
  const ipList = ips(v);
  return `<tr class="row ${S.sel.has(v.id) ? 'sel' : ''}" data-vm="${esc(v.id)}">
    <td><input type="checkbox" data-pick="${esc(v.id)}" ${S.sel.has(v.id) ? 'checked' : ''} ${blocked ? 'disabled title="À corriger avant migration"' : ''} aria-label="Sélectionner ${esc(v.name)}"></td>
    <td><span class="name">${esc(v.name)}</span><br><span class="subtle">${esc(prettyOS(v.guest_os))}</span></td>
    <td>${esc(v.host)}</td>
    <td class="mono">${ipList.length ? ipList.map(esc).join('<br>') : '<span class="subtle">—</span>'}</td>
    <td class="num">${v.cpu} · ${ram(v.memory_mb)}</td>
    <td class="num">${(v.disks || []).length > 1 ? (v.disks.length + ' · ') : ''}${gb(totalGB(v))}</td>
    <td><span class="power ${v.power_state === 'POWERED_ON' ? 'on' : ''}">${v.power_state === 'POWERED_ON' ? 'Allumée' : 'Éteinte'}</span></td>
    <td>${readiness(v)}</td>
    <td><button class="btn ghost sm" data-open="${esc(v.id)}" aria-label="Détails de ${esc(v.name)}">${icon('chevron')}</button></td>
  </tr>`;
}
function updateSelbar() {
  let bar = $('#selbar');
  const onInv = location.hash.startsWith('#/inventory');
  if (!onInv || !S.sel.size) { if (bar) bar.remove(); return; }
  if (!bar) { bar = document.createElement('div'); bar.id = 'selbar'; bar.className = 'selbar'; document.body.appendChild(bar); }
  const vms = [...S.sel].map(vmById).filter(Boolean);
  bar.innerHTML = `<span><strong>${vms.length} VM sélectionnée${vms.length > 1 ? 's' : ''}</strong> <span class="muted">· ${gb(vms.reduce((a, v) => a + totalGB(v), 0))} à copier</span></span>
    <span class="inline"><button class="btn sm ghost" data-act="clear-sel">Vider</button><button class="btn sm primary" data-act="new-wave">${icon('layers')}Créer une vague</button></span>`;
}

/* ---------- tiroir VM ---------- */
function openVM(id) {
  const v = vmById(id);
  if (!v) return;
  const needIP = (v.issues || []).some((i) => i.code === 'no_ip') || (v.nics || []).some((n) => n.manual);
  $('#drawer-root').innerHTML = `<div class="scrim" data-act="close-drawer"></div>
  <aside class="drawer" role="dialog" aria-modal="true" aria-labelledby="dr-t">
    <div class="drawer-h"><div><h2 id="dr-t">${esc(v.name)}</h2><span class="subtle">${esc(prettyOS(v.guest_os))} · ${esc(v.host)}</span></div><button class="btn ghost sm" data-act="close-drawer" aria-label="Fermer">${icon('x')}</button></div>
    <div class="drawer-b">
      ${readiness(v)}
      <dl class="kv">
        <dt>État</dt><dd><span class="power ${v.power_state === 'POWERED_ON' ? 'on' : ''}">${v.power_state === 'POWERED_ON' ? 'Allumée' : 'Éteinte'}</span></dd>
        <dt>Ressources</dt><dd>${v.cpu} vCPU · ${ram(v.memory_mb)} · ${esc((v.firmware || 'bios').toUpperCase())}</dd>
        <dt>VMware Tools</dt><dd>${v.tools_running ? 'Actif' : '<span class="pill warn plain">Absent</span>'}</dd>
        <dt>Identifiant</dt><dd class="mono">${esc(v.id)}</dd>
      </dl>
      <div><h3>Disques</h3><div class="table-wrap"><table><tbody>${(v.disks || []).map((d) => `<tr><td class="mono wrap">${esc(d.path)}</td><td class="num">${gb(d.size_gb)}</td></tr>`).join('')}</tbody></table></div></div>
      <div><h3>Cartes réseau</h3><p class="subtle">MAC conservées sur Proxmox. ${needIP ? 'Facultatif : saisissez les IP pour qu’elles soient réappliquées. Sans IP, le réseau de la copie est laissé tel quel.' : 'Configuration relevée via VMware Tools.'}</p>
      <form id="ip-form" class="items">${(v.nics || []).map((n, i) => nicBlock(n, i, needIP)).join('')}</form></div>
    </div>
    ${needIP ? `<div class="drawer-f"><button class="btn" data-act="close-drawer">Annuler</button><button class="btn primary" data-act="save-ip" data-id="${esc(v.id)}">${icon('save')}Enregistrer les IP</button></div>` : ''}
  </aside>`;
}
function nicBlock(n, i, edit) {
  const ip = (n.ips || []).map((x) => `${x.address}/${x.prefix}`).join(', ');
  return `<div class="nic" data-mac="${esc(n.mac)}">
    <div class="nic-h"><strong>${esc(n.label || 'Carte ' + (i + 1))}</strong><span class="mono subtle">${esc(n.mac)}</span></div>
    <span class="subtle">Port group : ${esc(n.port_group)}${n.manual ? ' · saisi à la main' : ''}</span>
    ${edit ? `<div class="form-grid">
      <label class="field">IP / préfixe<input class="input mono" name="ip" placeholder="10.10.20.40/24" value="${esc(ip)}"></label>
      <label class="field">Passerelle<input class="input mono" name="gw" placeholder="10.10.20.1" value="${esc(n.gateway)}"></label>
      <label class="field">DNS<input class="input mono" name="dns" placeholder="10.10.10.5" value="${esc((n.dns || []).join(', '))}"></label>
    </div>` : `<dl class="kv"><dt>IP</dt><dd class="mono">${esc(ip || '—')}</dd><dt>Passerelle</dt><dd class="mono">${esc(n.gateway || '—')}</dd><dt>DNS</dt><dd class="mono">${esc((n.dns || []).join(', ') || '—')}</dd></dl>`}
  </div>`;
}
async function saveIP(id) {
  const nics = $$('#ip-form .nic').map((el) => ({
    mac: el.dataset.mac,
    ips: $('[name=ip]', el).value.split(',').map((s) => s.trim()).filter(Boolean).map((s) => { const [a, p] = s.split('/'); return { address: a, prefix: +(p || 24) }; }),
    gateway: $('[name=gw]', el).value.trim(),
    dns: $('[name=dns]', el).value.split(',').map((s) => s.trim()).filter(Boolean),
  }));
  try {
    await api('PUT', `/api/vms/${encodeURIComponent(id)}/network`, nics);
    toast('Configuration IP enregistrée');
    await loadBase();
    closeDrawer();
    renderInventory($('#view'));
  } catch (e) { fail(e); }
}
function closeDrawer() { $('#drawer-root').innerHTML = ''; }

/* ---------- nouvelle vague ---------- */
async function newWave() {
  const vms = [...S.sel].map(vmById).filter(Boolean);
  if (!vms.length) return;
  S.target = await api('GET', '/api/target').catch((e) => { fail(e); return null; });
  if (!S.target) return;
  const nodes = S.target.nodes.filter((n) => n.online);
  const defNode = (v) => S.maps.hosts[v.host] || (nodes[0] && nodes[0].name) || '';
  const defStorage = (v) => S.maps.datastores[(v.disks[0] || {}).datastore] || '';
  const mc = mapsComplete();
  $('#modal-root').innerHTML = `<div class="scrim" data-act="close-modal"></div>
  <div class="modal" role="dialog" aria-modal="true" aria-labelledby="nw-t">
    <div class="modal-h"><div><h2 id="nw-t">Nouvelle vague</h2><span class="subtle">${vms.length} VM · ${gb(vms.reduce((a, v) => a + totalGB(v), 0))} · numéros Proxmox libres attribués automatiquement</span></div><button class="btn ghost sm" data-act="close-modal" aria-label="Fermer">${icon('x')}</button></div>
    <div class="modal-b">
      <label class="field">Nom de la vague<input class="input" id="nw-name" placeholder="Ex. Vague 1 – serveurs web"></label>
      <fieldset class="choices"><legend class="sr">Mode</legend>
        <label class="choice on"><input type="radio" name="mode" value="test" checked><div><strong>Mode test</strong><span>Source éteinte pendant la copie puis rallumée. Copie créée réseau débranché, à démarrer pour vérifier.</span></div></label>
        <label class="choice"><input type="radio" name="mode" value="cutover"><div><strong>Mode bascule</strong><span>Source éteinte et conservée intacte. Copie démarrée sur Proxmox avec le réseau.</span></div></label>
      </fieldset>
      ${mc.missing ? `<div class="callout warn">${icon('alert')}<p>${mc.missing} correspondance(s) manquante(s). <a href="#/mappings">Compléter les correspondances</a> avant de créer la vague.</p></div>` : ''}
      <div class="card"><div class="table-wrap"><table>
        <thead><tr><th>VM</th><th>Disques</th><th>Nœud cible</th><th>Stockage cible</th></tr></thead>
        <tbody>${vms.map((v) => `<tr data-item="${esc(v.id)}"><td><span class="name">${esc(v.name)}</span><br><span class="subtle">${esc(osLabel(v))} · ${esc(v.host)}</span></td><td class="num">${gb(totalGB(v))}</td>
          <td><select class="input sm" name="node" aria-label="Nœud pour ${esc(v.name)}">${nodes.map((n) => `<option ${n.name === defNode(v) ? 'selected' : ''}>${esc(n.name)}</option>`).join('')}</select></td>
          <td><select class="input sm" name="storage" aria-label="Stockage pour ${esc(v.name)}"><option value="">— choisir —</option>${storagesOf(defNode(v)).map((s) => `<option value="${esc(s.storage)}" ${s.storage === defStorage(v) ? 'selected' : ''}>${esc(s.storage)} (${gb(Math.round(s.avail / 1e9))} libres)</option>`).join('')}</select></td></tr>`).join('')}</tbody>
      </table></div></div>
      <div class="form-grid">
        <label class="field">Migrations en parallèle<select class="input" id="nw-par"><option>1</option><option>2</option><option>3</option><option>4</option></select></label>
        <label class="check"><input type="checkbox" id="nw-force"> Autoriser l’extinction forcée si l’arrêt propre échoue</label>
      </div>
    </div>
    <div class="modal-f"><button class="btn" data-act="close-modal">Annuler</button><button class="btn primary" data-act="create-wave">${icon('layers')}Créer la vague</button></div>
  </div>`;
}
const storagesOf = (node) => ((S.target.nodes.find((n) => n.name === node) || {}).storages || []);
async function createWave() {
  const body = {
    name: $('#nw-name').value, mode: $('input[name=mode]:checked').value,
    force_off: $('#nw-force').checked, parallelism: +$('#nw-par').value,
    items: $$('[data-item]').map((tr) => ({ vm_id: tr.dataset.item, node: $('[name=node]', tr).value, storage: $('[name=storage]', tr).value })),
  };
  try {
    const w = await api('POST', '/api/waves', body);
    S.sel.clear();
    closeModal();
    toast('Vague créée');
    location.hash = '#/wave/' + w.id;
  } catch (e) { fail(e); }
}
function closeModal() { $('#modal-root').innerHTML = ''; }

/* ---------- correspondances ---------- */
async function mappings(view) {
  setHeader('Correspondances', 'Où chaque élément VMware atterrit sur Proxmox', `<button class="btn primary" data-act="save-maps">${icon('save')}Enregistrer</button>`);
  await loadBase();
  S.target = await api('GET', '/api/target');
  const m = S.maps;
  const pg = {}, hosts = {}, ds = {};
  allVMs().forEach((v) => {
    (v.nics || []).forEach((n) => { pg[n.port_group] = (pg[n.port_group] || 0) + 1; });
    hosts[v.host] = (hosts[v.host] || 0) + 1;
    (v.disks || []).forEach((d) => { ds[d.datastore] = (ds[d.datastore] || 0) + d.size_gb; });
  });
  const nodes = S.target.nodes;
  const bridges = [...new Set(nodes.flatMap((n) => n.bridges || []))];
  const storages = [...new Map(nodes.flatMap((n) => n.storages || []).map((s) => [s.storage, s])).values()];
  const mc = mapsComplete();
  const sel = (name, key, opts, cur) => `<select class="input sm" data-map="${name}" data-key="${esc(key)}"><option value="">— non associé —</option>${opts.map((o) => `<option ${o === cur ? 'selected' : ''}>${esc(o)}</option>`).join('')}</select>`;
  const state = (ok) => (ok ? '<span class="pill ok">Associé</span>' : '<span class="pill warn">À faire</span>');
  view.innerHTML = `
  ${mc.missing ? `<div class="callout warn">${icon('alert')}<p>${mc.missing} élément(s) sur ${mc.total} restent à associer. Une vague ne peut pas être créée tant qu’un réseau utilisé n’a pas de bridge.</p></div>` : `<div class="callout">${icon('check')}<p>Toutes les correspondances sont définies.</p></div>`}
  <section class="card">
    <div class="card-h"><div><h2>Réseaux</h2><p class="subtle">Port group VMware → bridge Proxmox et tag VLAN</p></div></div>
    <div class="table-wrap"><table><thead><tr><th>Port group</th><th>Cartes</th><th>Bridge Proxmox</th><th>Tag VLAN</th><th></th></tr></thead><tbody>
      ${Object.keys(pg).sort().map((p) => { const t = m.networks[p] || {}; return `<tr><td class="name">${esc(p)}</td><td class="num">${pg[p]}</td><td>${sel('net', p, bridges, t.bridge)}</td><td><input class="input sm mono" type="number" min="0" max="4094" data-vlan="${esc(p)}" value="${t.vlan || ''}" placeholder="aucun" aria-label="VLAN ${esc(p)}"></td><td>${state(t.bridge)}</td></tr>`; }).join('')}
    </tbody></table></div>
  </section>
  <div class="grid g2">
    <section class="card">
      <div class="card-h"><div><h2>Hôtes ESXi</h2><p class="subtle">Nœud Proxmox proposé par défaut</p></div></div>
      <div class="table-wrap"><table><thead><tr><th>Hôte</th><th>VM</th><th>Nœud</th><th></th></tr></thead><tbody>
        ${Object.keys(hosts).sort().map((h) => `<tr><td class="name">${esc(h)}</td><td class="num">${hosts[h]}</td><td>${sel('host', h, nodes.map((n) => n.name), m.hosts[h])}</td><td>${state(m.hosts[h])}</td></tr>`).join('')}
      </tbody></table></div>
    </section>
    <section class="card">
      <div class="card-h"><div><h2>Datastores</h2><p class="subtle">Stockage Proxmox des disques copiés</p></div></div>
      <div class="table-wrap"><table><thead><tr><th>Datastore</th><th>Volume</th><th>Stockage</th><th></th></tr></thead><tbody>
        ${Object.keys(ds).sort().map((d) => `<tr><td class="name">${esc(d)}</td><td class="num">${gb(ds[d])}</td><td>${sel('ds', d, storages.map((s) => s.storage), m.datastores[d])}</td><td>${state(m.datastores[d])}</td></tr>`).join('')}
      </tbody></table></div>
    </section>
  </div>`;
}
async function saveMaps() {
  const m = { networks: {}, hosts: {}, datastores: {} };
  $$('[data-map]').forEach((el) => {
    const k = el.dataset.key;
    if (!el.value) return;
    if (el.dataset.map === 'net') m.networks[k] = { bridge: el.value, vlan: +($(`[data-vlan="${CSS.escape(k)}"]`).value || 0) };
    if (el.dataset.map === 'host') m.hosts[k] = el.value;
    if (el.dataset.map === 'ds') m.datastores[k] = el.value;
  });
  try { S.maps = await api('PUT', '/api/mappings', m); toast('Correspondances enregistrées'); mappings($('#view')); } catch (e) { fail(e); }
}

/* ---------- vagues ---------- */
async function waves(view) {
  setHeader('Vagues', 'Migrations planifiées et passées', `<a class="btn primary" href="#/inventory">${icon('plus')}Nouvelle vague</a>`);
  S.waves = await api('GET', '/api/waves');
  view.innerHTML = `<section class="card">${S.waves.length ? `<div class="table-wrap"><table>
    <thead><tr><th>Vague</th><th>Mode</th><th>VM</th><th>Volume</th><th>Progression</th><th>Statut</th><th>Créée</th></tr></thead>
    <tbody>${S.waves.map((w) => `<tr class="row" data-href="#/wave/${esc(w.id)}"><td class="name">${esc(w.name)}</td><td>${modePill(w.mode)}</td><td class="num">${w.done}/${w.total}${w.failed ? ` <span class="pill bad plain">${w.failed} échec</span>` : ''}</td><td class="num">${gb(w.size_gb)}</td><td class="w160">${bar(w.progress, w.status === 'done' ? 'ok' : w.status === 'failed' ? 'bad' : '')}</td><td>${statusPill(w.status, { pending: 'Prête à lancer' })}</td><td class="subtle">${fmtTime(w.created)}</td></tr>`).join('')}</tbody>
  </table></div>` : `<div class="empty">${icon('layers')}<strong>Aucune vague</strong><span>Sélectionnez des VM dans l’inventaire pour créer votre première vague.</span><a class="btn primary" href="#/inventory">Ouvrir l’inventaire</a></div>`}</section>`;
}

async function waveDetail(view, id) {
  let focus = 0;
  const draw = async () => {
    const d = await api('GET', '/api/waves/' + encodeURIComponent(id));
    const w = d.wave, s = d.summary;
    const running = w.status === 'running';
    setHeader(w.name, `<a href="#/waves">Vagues</a> / ${esc(w.name)}`,
      running ? `<button class="btn danger" data-act="cancel-wave" data-id="${esc(w.id)}">${icon('stop')}Annuler</button>`
        : `<button class="btn primary" data-act="start-wave" data-id="${esc(w.id)}">${icon('play')}${w.status === 'pending' ? 'Lancer la vague' : 'Relancer les VM non terminées'}</button>`);
    if (focus >= d.items.length) focus = 0;
    const it = d.items[focus];
    view.innerHTML = `
    <section class="card card-b">
      <div class="item-h"><div class="t">${modePill(w.mode)} ${statusPill(w.status, { pending: 'Prête à lancer' })}<span class="subtle">${s.total} VM · ${gb(s.size_gb)} · ${w.parallelism} en parallèle${w.started ? ' · lancée ' + fmtTime(w.started) : ''}</span></div><strong class="num">${s.progress} %</strong></div>
      <div class="mt">${bar(s.progress, w.status === 'done' ? 'ok' : w.status === 'failed' ? 'bad' : '')}</div>
      <p class="subtle mt-s">${w.mode === 'test' ? 'Les VM sources sont rallumées après la copie, même en cas d’échec. Les copies sont créées réseau débranché.' : 'Les VM sources restent éteintes et intactes : rallumez-les dans vCenter pour revenir en arrière.'}</p>
    </section>
    <div class="split">
      <section class="items fill" aria-label="VM de la vague">${d.items.map((x, i) => itemCard(w, x, i, i === focus)).join('')}</section>
      <section class="side wide">
        <div class="logs-h"><h2>Journal · ${esc(it.vm.name)}</h2><span class="subtle">${(it.logs || []).length} ligne(s)</span></div>
        <div class="logs" id="logs">${(it.logs || []).map((l) => `<div class="l ${esc(l.level)}"><span class="ts">${hhmmss(l.at)}</span><span>${esc(l.msg)}</span></div>`).join('') || '<span class="ts">Pas encore de journal.</span>'}</div>
      </section>
    </div>`;
    applyBars(view);
    const lg = $('#logs'); if (lg) lg.scrollTop = lg.scrollHeight;
    $$('[data-focus]', view).forEach((el) => el.addEventListener('click', (e) => { if (e.target.closest('button')) return; focus = +el.dataset.focus; draw(); }));
    return running;
  };
  const running = await draw();
  S.timer = setInterval(async () => { try { const r = await draw(); if (!r && S.timer) { clearInterval(S.timer); S.timer = null; } } catch { /* réseau */ } }, 1500);
  if (!running) { clearInterval(S.timer); S.timer = null; }
  S.redraw = draw;
}
function itemCard(w, it, i, focus) {
  const steps = (it.steps || []).map((st) => `<span class="stp ${esc(st.status)}" title="${esc(st.detail || '')}"><span class="b">${st.status === 'done' ? icon('check') : st.status === 'failed' ? icon('x') : ''}</span>${esc(st.label)}${st.status === 'running' && st.progress ? ` · ${st.progress} %` : ''}</span>`).join('');
  const canBoot = w.mode === 'test' && it.status === 'done';
  return `<article class="card item ${focus ? 'focus' : ''}" data-focus="${i}">
    <div class="item-h"><div class="t"><strong>${esc(it.vm.name)}</strong><span class="arrow">${icon('arrow')}</span><span class="mono">VM ${it.vmid} sur ${esc(it.target_node)}</span><span class="subtle">${esc(it.storage)} · ${gb(totalGB(it.vm))}</span></div>${statusPill(it.status, { done: w.mode === 'test' ? 'Prête à tester' : 'Migrée' })}</div>
    <div class="steps">${steps}</div>
    ${it.status === 'running' ? bar(it.progress, 'thin') : ''}
    ${it.error ? `<div class="err">${esc(it.error)}</div>` : ''}
    ${canBoot ? `<div class="inline"><button class="btn sm primary" data-act="boot" data-id="${esc(w.id)}" data-idx="${i}">${icon('power')}Démarrer la copie (réseau débranché)</button><span class="subtle">Vérifiez le démarrage et les IP dans la console Proxmox.</span></div>` : ''}
  </article>`;
}

/* ---------- paramètres ---------- */
async function settings(view) {
  setHeader('Paramètres', 'Connexions et accès', `<button class="btn" data-act="check">${icon('refresh')}Tester les connexions</button><button class="btn primary" data-act="save-settings">${icon('save')}Enregistrer</button>`);
  const c = await api('GET', '/api/settings');
  const hosts = Object.entries(c.esxi_hosts || {});
  view.innerHTML = `
  ${c.demo ? `<div class="callout warn">${icon('info')}<p>Mode démo : ces paramètres sont enregistrés mais l’application reste branchée sur l’infrastructure simulée. Relancez sans <span class="mono">-demo</span> pour utiliser vos serveurs.</p></div>` : ''}
  <div id="check-res"></div>
  <div class="grid g2">
    <section class="card"><div class="card-h"><div><h2>vCenter</h2><p class="subtle">Inventaire et extinction/rallumage des VM</p></div></div>
      <div class="card-b form-grid">
        <label class="field">URL<input class="input" id="vc-url" value="${esc(c.vcenter.url)}" placeholder="https://vcenter.local"></label>
        <label class="field">Utilisateur<input class="input" id="vc-user" value="${esc(c.vcenter.user)}" placeholder="administrator@vsphere.local" autocomplete="off"></label>
        <label class="field">Mot de passe<input class="input" id="vc-pw" type="password" value="${esc(c.vcenter.password)}" autocomplete="new-password"></label>
        <label class="check"><input type="checkbox" id="vc-insecure" ${c.vcenter.insecure ? 'checked' : ''}> Certificat auto-signé</label>
      </div></section>
    <section class="card"><div class="card-h"><div><h2>Proxmox VE</h2><p class="subtle">Jeton API et accès SSH pour la préparation hors ligne</p></div></div>
      <div class="card-b form-grid">
        <label class="field">URL<input class="input" id="px-url" value="${esc(c.proxmox.url)}" placeholder="https://pve3:8006"></label>
        <label class="field">ID du jeton<input class="input mono" id="px-tid" value="${esc(c.proxmox.token_id)}" placeholder="root@pam!migratev2p"></label>
        <label class="field">Secret du jeton<input class="input mono" id="px-sec" type="password" value="${esc(c.proxmox.secret)}" autocomplete="new-password"></label>
        <label class="field">Utilisateur SSH<input class="input" id="px-ssh" value="${esc(c.proxmox.ssh_user || 'root')}"></label>
        <label class="check"><input type="checkbox" id="px-insecure" ${c.proxmox.insecure ? 'checked' : ''}> Certificat auto-signé</label>
      </div></section>
  </div>
  <section class="card"><div class="card-h"><div><h2>Hôtes ESXi</h2><p class="subtle">Accès root direct utilisé pour la copie (bien plus rapide que via vCenter)</p></div><button class="btn sm" data-act="add-host">${icon('plus')}Ajouter un hôte</button></div>
    <div class="table-wrap"><table><thead><tr><th>Hôte (nom vu dans vCenter)</th><th>Utilisateur</th><th>Mot de passe</th><th></th></tr></thead><tbody id="esxi-rows">
      ${(hosts.length ? hosts : [['', { user: 'root', password: '' }]]).map(([h, cr]) => hostRow(h, cr)).join('')}
    </tbody></table></div></section>`;
}
function hostRow(h, cr) {
  return `<tr class="esxi"><td><input class="input sm" name="h" value="${esc(h)}" placeholder="esxi-01.lab.local" aria-label="Hôte"></td><td><input class="input sm" name="u" value="${esc(cr.user || 'root')}" aria-label="Utilisateur"></td><td><input class="input sm" type="password" name="p" value="${esc(cr.password || '')}" autocomplete="new-password" aria-label="Mot de passe"></td><td><button class="btn ghost sm" data-act="del-host" aria-label="Retirer">${icon('trash')}</button></td></tr>`;
}
async function saveSettings() {
  const esxi = {};
  $$('#esxi-rows tr.esxi').forEach((tr) => { const h = $('[name=h]', tr).value.trim(); if (h) esxi[h] = { user: $('[name=u]', tr).value.trim(), password: $('[name=p]', tr).value }; });
  const body = {
    vcenter: { url: $('#vc-url').value.trim(), user: $('#vc-user').value.trim(), password: $('#vc-pw').value, insecure: $('#vc-insecure').checked },
    proxmox: { url: $('#px-url').value.trim(), token_id: $('#px-tid').value.trim(), secret: $('#px-sec').value, insecure: $('#px-insecure').checked, ssh_user: $('#px-ssh').value.trim() },
    esxi_hosts: esxi,
  };
  try { await api('PUT', '/api/settings', body); toast('Paramètres enregistrés'); S.inv = null; S.target = null; loadStatus(); } catch (e) { fail(e); }
}
async function checkConn() {
  const box = $('#check-res');
  box.innerHTML = '<div class="card card-b"><div class="skeleton"></div></div>';
  try {
    const r = await api('POST', '/api/settings/check', {});
    box.innerHTML = `<div class="grid g2">${Object.entries(r).map(([k, v]) => `<div class="callout ${v.ok ? '' : 'warn'}">${icon(v.ok ? 'check' : 'alert')}<p><strong>${k === 'vcenter' ? 'vCenter' : 'Proxmox'} :</strong> ${esc(v.message)}</p></div>`).join('')}</div>`;
  } catch (e) { box.innerHTML = ''; fail(e); }
}

/* ---------- statut global ---------- */
async function loadStatus() {
  try {
    S.status = await api('GET', '/api/status');
    $('#version').textContent = 'MigrateV2P ' + S.status.version + (S.status.demo ? ' · démo' : '');
    $('#demo-banner').hidden = !S.status.demo;
    const src = $('#conn-source'), tgt = $('#conn-target');
    $('.conn-val', src).textContent = S.status.source;
    const t = await api('GET', '/api/target').catch(() => null);
    S.target = t || S.target;
    $('.conn-val', tgt).textContent = t ? t.nodes.map((n) => n.name).join(', ') : 'injoignable';
    tgt.className = 'conn ' + (t ? 'ok' : 'bad');
    const inv = await api('GET', '/api/inventory').catch(() => null);
    src.className = 'conn ' + (inv ? 'ok' : 'bad');
  } catch { /* hors ligne */ }
}

/* ---------- événements ---------- */
document.addEventListener('click', async (e) => {
  const a = e.target.closest('[data-act]');
  const act = a && a.dataset.act;
  if (act) {
    e.preventDefault();
    switch (act) {
      case 'retry': return route();
      case 'refresh-inv': a.disabled = true; a.textContent = 'Lecture…'; try { await loadBase(true); renderInventory($('#view')); toast('Inventaire rafraîchi'); } catch (err) { fail(err); if (S.inv) renderInventory($('#view')); } return;
      case 'clear-sel': S.sel.clear(); return renderInventory($('#view'));
      case 'new-wave': return newWave();
      case 'create-wave': return createWave();
      case 'close-modal': return closeModal();
      case 'close-drawer': return closeDrawer();
      case 'save-ip': return saveIP(a.dataset.id);
      case 'save-maps': return saveMaps();
      case 'save-settings': return saveSettings();
      case 'check': return checkConn();
      case 'add-host': $('#esxi-rows').insertAdjacentHTML('beforeend', hostRow('', { user: 'root' })); return;
      case 'del-host': a.closest('tr').remove(); return;
      case 'start-wave': try { await api('POST', `/api/waves/${a.dataset.id}/start`, {}); toast('Vague lancée'); route(); } catch (err) { fail(err); } return;
      case 'cancel-wave': if (!confirmAction('Annuler la vague ? La VM en cours est interrompue et, en mode test, sa source est rallumée.')) return; try { await api('POST', `/api/waves/${a.dataset.id}/cancel`, {}); toast('Annulation demandée'); } catch (err) { fail(err); } return;
      case 'boot': try { a.disabled = true; await api('POST', `/api/waves/${a.dataset.id}/items/${a.dataset.idx}/boot`, {}); toast('Copie démarrée (réseau débranché)'); } catch (err) { fail(err); } finally { a.disabled = false; } return;
      default: return;
    }
  }
  const hb = e.target.closest('[data-host]');
  if (hb) { S.host = hb.dataset.host; return renderInventory($('#view')); }
  const rb = e.target.closest('[data-ready]');
  if (rb) { S.ready = rb.dataset.ready; return renderInventory($('#view')); }
  const open = e.target.closest('[data-open]');
  if (open) return openVM(open.dataset.open);
  if (e.target.matches('[data-pick], #sel-all')) return;
  const row = e.target.closest('tr[data-vm]');
  if (row) return openVM(row.dataset.vm);
  const link = e.target.closest('tr[data-href]');
  if (link) location.hash = link.dataset.href;
});
function confirmAction(msg) { return window.confirm(msg); }

document.addEventListener('change', (e) => {
  const t = e.target;
  if (t.matches('[data-pick]')) { t.checked ? S.sel.add(t.dataset.pick) : S.sel.delete(t.dataset.pick); t.closest('tr').classList.toggle('sel', t.checked); updateSelbar(); renderSelAll(); }
  else if (t.id === 'sel-all') { filteredVMs().filter((v) => !isBlocked(v)).forEach((v) => (t.checked ? S.sel.add(v.id) : S.sel.delete(v.id))); renderInventory($('#view')); }
  else if (t.id === 'f-os') { S.os = t.value; renderInventory($('#view')); }
  else if (t.name === 'mode') { $$('.choice').forEach((c) => c.classList.toggle('on', $('input', c).checked)); }
  else if (t.matches('[data-map]')) {
    const cell = t.closest('tr').lastElementChild;
    cell.innerHTML = t.value ? '<span class="pill info">Modifié</span>' : '<span class="pill warn">À faire</span>';
  }
  else if (t.name === 'node') {
    const tr = t.closest('tr'); const sel = $('[name=storage]', tr);
    sel.innerHTML = '<option value="">— choisir —</option>' + storagesOf(t.value).map((s) => `<option value="${esc(s.storage)}">${esc(s.storage)} (${gb(Math.round(s.avail / 1e9))} libres)</option>`).join('');
  }
});
function renderSelAll() {
  const el = $('#sel-all'); if (!el) return;
  const vs = filteredVMs().filter((v) => !isBlocked(v));
  el.checked = vs.length > 0 && vs.every((v) => S.sel.has(v.id));
  el.indeterminate = !el.checked && vs.some((v) => S.sel.has(v.id));
}
let qTimer;
document.addEventListener('input', (e) => {
  if (e.target.id === 'q') {
    clearTimeout(qTimer);
    qTimer = setTimeout(() => { S.q = e.target.value; const pos = e.target.selectionStart; renderInventory($('#view')); const q = $('#q'); q.focus(); q.setSelectionRange(pos, pos); }, 150);
  }
});
document.addEventListener('keydown', (e) => { if (e.key === 'Escape') { closeDrawer(); closeModal(); } });

$$('[data-icon]').forEach((el) => { el.innerHTML = icon(el.dataset.icon); });
window.addEventListener('hashchange', route);
loadStatus();
route();
