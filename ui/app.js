import { $, G, el, seite, token, ruf, mach, neu, oeffne, knopf, melde, textur, themaVon, formVon } from './kern.js'; import { symbol } from './symbole.js';
import { welt, takt, saison } from './welt.js'; import { buehne, gesten, anziehen, halt, weiter, probe } from './figurbuehne.js';
import { packs, packTab, themaAn } from './packs.js'; import { mods, modTab, hat } from './mods.js'; import { skin, set, skinKopf, skinDatei } from './skin.js'; import { optionen, optKat } from './optionen.js';
const SPRUECHE = ['Sharpness V!', 'Totem parat?', 'Crit incoming!', 'Erst denken, dann Kristall!', 'Frisch geschliffen!', 'W-Tap nicht vergessen!', 'gg wp', 'Lila steht dir!']; let spruch = '', spruchFuer = '', sprueche = [], staende = {};
const zufall = l => l[Math.floor(Math.random() * l.length)];
export function einrichten() {
  const z = G.z, d = $('#dialog'), da = new Set(z.empfohlen.filter(m => m.basis).map(m => m.slug)), n = z.normal, u = { optionen: n.optionen, server: n.server, packs: false };
  const haken = (t, s, an, f) => el('label.haken', {}, el('input', { type: 'checkbox', checked: an, onchange: e => f(e.target.checked) }), el('span', {}, t, el('small', {}, s)));
  d.replaceChildren(...[el('h2', {}, 'Welche Mods sollen rein?'), el('div.haeufen', {}, z.empfohlen.map(m => haken(m.name, m.wozu, m.basis, x => x ? da.add(m.slug) : da.delete(m.slug)))), (n.optionen || n.server || n.packs) && el('h2', {}, 'Aus deinem normalen Minecraft kopieren'),
    n.optionen && haken('Einstellungen und Tasten', 'Sensi, FOV, Tastenbelegung', true, x => u.optionen = x), n.server && haken('Serverliste', 'Alle gespeicherten Server', true, x => u.server = x), n.packs && haken('Texture Packs', 'Alle ZIP-Packs, kann kurz dauern', false, x => u.packs = x),
    el('div.reihe', { style: 'margin-top:20px' }, knopf('Einrichten', async () => { d.close(); if (Object.values(u).some(Boolean) && !await mach('uebernehmen', { was: u })) return; await mach('einrichten', { liste: z.empfohlen.map(m => m.slug).filter(s => da.has(s)) }); }, 'voll'), knopf('Abbrechen', () => d.close()))].filter(Boolean)); d.showModal();
}
const spielen = (server) => !G.z.einstellungen.fertig ? einrichten() : !G.z.einstellungen.start && !G.z.konto?.direkt ? startwahl(server) : mach('spielen', server ? { text: server } : {});
// Einmal gefragt: direkt ins Spiel über Prism Launcher oder wie bisher über den Minecraft Launcher
function startwahl(server) {
  const d = $('#dialog'), nimm = async art => { d.close(); if (await mach('java', { art })) { G.z.einstellungen.start = art; spielen(server); } };
  d.replaceChildren(el('h2', {}, 'Direkt ins Spiel?'), el('p', {}, 'Mit Prism Launcher startet Minecraft sofort, ohne den Minecraft Launcher. Prism ist kostenlos, offen und getrennt von Sharpness.'),
    el('ol.schritte', { style: 'margin:14px 0' }, ['Sharpness lädt Prism einmal herunter, 42 MB.', 'Du meldest dich im Prism-Fenster einmal mit Microsoft an. Dein Passwort sieht nur Microsoft.', 'Ab dann reicht ein Klick auf Spielen.'].map(x => el('li', {}, x))),
    el('p.leise', {}, 'Du brauchst ein gekauftes Minecraft. Deine Welten, Mods und Packs bleiben gleich.'),
    el('div.reihe', { style: 'margin-top:20px' }, knopf('Direkt starten', () => nimm('prism'), 'voll'), knopf('Lieber Minecraft Launcher', () => nimm('mc')))); d.showModal();
}
const zeigSpruch = t => { spruch = t; const s = $('.spruch'); if (s) { s.textContent = t; s.style.setProperty('--lang', t.length); } }; // lange Sprüche werden kleiner
const logo = () => el('div.titel', {}, el('img', { src: textur('gui/title/minecraft'), alt: 'Sharpness' }), el('button.spruch', { type: 'button', 'aria-label': 'Neuer Spruch', style: `--lang:${spruch.length}`, onclick: () => zeigSpruch(zufall(sprueche.length ? sprueche : SPRUECHE)) }, spruch));
function tor() {
  const z = G.z, direkt = z.einstellungen.appId, warte = async () => { for (let i = 0; i < 150 && !G.z.konto; i++) { await new Promise(r => setTimeout(r, 2000)); try { G.z = await ruf('zustand'); } catch { return; } } if (G.z.konto) { melde('Hi ' + G.z.konto.name + '!'); zeig(); } };
  const fehlt = !z.launcher && !direkt, satz = fehlt ? 'Dir fehlt noch der offizielle Minecraft Launcher. Installier ihn, dann geht es hier weiter.' : direkt ? 'Dein Browser geht auf und du meldest dich bei Microsoft an. Dein Passwort sieht nur Microsoft.' : 'Der Minecraft Launcher geht auf. Meld dich dort mit deinem Microsoft-Konto an, danach erkennt dich der Sharpness Launcher von selbst.';
  const k = el('button.gross-knopf', { type: 'button', disabled: G.arbeit.laeuft, onclick: async () => { if (fehlt) return oeffne('minecraft'); if (await mach('anmelden', {}) && !direkt) { k.disabled = true; k.lastChild.textContent = 'Warte auf dich'; warte(); } } }, !fehlt && el('span.ms', {}, el('i'), el('i'), el('i'), el('i')), el('span', {}, fehlt ? 'Minecraft holen' : 'Anmelden'));
  return el('div.tor', {}, el('div', {}, logo(), k, el('p', {}, satz), el('div.reihe', { style: 'justify-content:center' }, !direkt && knopf('Ohne Minecraft Launcher spielen', async () => { if (await mach('java', { art: 'prism' })) neu(); }, 'klein'), knopf('Nochmal prüfen', neu, 'klein'))));
}
// Zusammen spielen: Essential macht die Verbindung, Sharpness zeigt sich gegenseitig Flügel und Cape.
function mitFreunden() {
  const d = $('#dialog'), da = hat('essential'), satz = (t, ...l) => [el('h2', { style: 'margin-top:18px' }, t), el('ol.schritte', {}, l.map(x => el('li', {}, x)))];
  d.replaceChildren(el('h2', {}, 'Mit Freunden spielen'), el('p', {}, 'Deine Welt, deine Freunde, kein Server nötig. Jeder braucht ein gekauftes Minecraft und die Version ' + G.z.mc + '.'),
    ...satz('Einmal am Anfang', da ? 'Essential ist schon drin.' : 'Unten auf „Essential einbauen“ klicken.', 'Im Spiel auf „Freunde“ klicken. Essential fragt nach Alter (ab 13, mit Erlaubnis der Eltern) und Regeln.', 'Dort den Minecraft-Namen vom Freund eingeben und Anfrage schicken.'),
    ...satz('Zusammen zocken', 'Welt öffnen, Esc drücken, „Freunde einladen“ klicken.', 'Der Freund nimmt an und ist drin.'),
    el('p', { style: 'margin-top:14px' }, 'Hat er auch Sharpness, seht ihr gegenseitig eure Flügel und Capes.'),
    el('div.reihe', { style: 'margin-top:20px' }, da ? knopf('Alles klar', () => d.close(), 'voll') : [knopf('Essential einbauen', () => { d.close(); mach('einrichten', { liste: ['essential'] }); }, 'voll', { disabled: G.arbeit.laeuft || G.z.laeuft }), knopf('Schließen', () => d.close())]));
  d.showModal();
}
const karte = (k, was, name, b) => el('button', { type: 'button', 'aria-label': `${was}: ${name}`, onclick: () => geh(k) }, el('span.bild', {}, b), el('small', {}, was), el('b', {}, name));
function start() {
  const z = G.z, e = z.einstellungen, s = saison(), st = themaVon(s), laeuft = z.laeuft;
  const server = z.server.slice(0, 3).map(v => { const x = staende[v.adresse], p = el('i.punkt' + (x ? x.da ? '.da' : '.weg' : '')), t = el('small', {}, x ? x.text : 'Wird geprüft'), b = el('button', { type: 'button', 'aria-label': v.name, title: z.konto.direkt || e.start === 'prism' ? 'Direkt auf den Server' : 'Spiel starten', onclick: () => spielen(v.adresse) }, p, el('span', {}, el('b', {}, v.name), t));
    if (!x || Date.now() - x.zeit > 6e4) ruf('server-stand', { text: v.adresse }).then(r => ({ da: r.an, text: r.an ? `${r.spieler.toLocaleString('de')} online` : 'Nicht erreichbar' })).catch(() => ({ da: false, text: 'Nicht erreichbar' })).then(r => { staende[v.adresse] = { ...r, zeit: Date.now() }; p.className = 'punkt ' + (r.da ? 'da' : 'weg'); t.textContent = r.text; }); return b; });
  return el('div.start', {}, el('div.links', {}, logo(), el('button.gross-knopf.spielen', { type: 'button', disabled: G.arbeit.laeuft || laeuft, onclick: () => spielen() }, el('img', { src: textur('item/netherite_sword'), alt: '' }), laeuft ? 'Läuft' : e.fertig ? 'Spielen' : 'Einrichten'),
    e.fertig && el('div.look', {}, karte('packs', 'Thema', themaVon(e.thema).name, el('img.voll', { src: `/themen/${themaVon(e.thema).id}/bild.png`, alt: '' })), karte('set', 'Flügel', formVon(z.set.fluegelform)[1], el('img', { src: `/fluegel/${formVon(z.set.fluegelform)[0]}/vorschau.webp`, alt: '' })), karte('skin', 'Skin', (e.skin || 'Sharpness').replace(/^Mein |_Skin|( \(schmal\)|_breit|_schmal)?\.png$|_breit|_schmal/g, ''), skinKopf()), karte('mods', 'Mods', z.mods.filter(m => m.an).length + ' an', symbol('mods'))),
    el('div.schnell', {}, server, e.fertig && el('button', { type: 'button', onclick: mitFreunden }, el('span', {}, el('b', {}, 'Mit Freunden spielen'), el('small', {}, hat('essential') ? 'So geht das Einladen' : 'Einmal einrichten'))), z.zeit.gesamt > 0 && el('div', {}, el('span', {}, el('b', {}, z.zeit.gesamt < 3600 ? Math.round(z.zeit.gesamt / 60) + ' Minuten' : Math.round(z.zeit.gesamt / 3600) + ' Stunden'), el('small', {}, 'Spielzeit, Sharpness ' + ['', 'I', 'II', 'III', 'IV', 'V'][z.zeit.rang]))), s !== e.thema && s !== 'sharpness' && el('button', { type: 'button', onclick: () => themaAn(s) }, el('span', {}, el('b', {}, `${st.name} anziehen`), el('small', {}, 'Passt gerade zur Jahreszeit'))),
      z.absturz && el('button', { type: 'button', onclick: () => oeffne('absturz') }, el('span', {}, el('b', {}, 'Letztes Mal abgestürzt'), el('small', {}, 'Bericht öffnen'))))), el('div.rechts', {}, buehne(), gesten()));
}
const seiten = { start: ['Start', start], packs: ['Packs', packs], mods: ['Mods', mods], skin: ['Skin', skin], set: ['Flügel', set], einstellungen: ['Optionen', optionen] };
const geh = k => { if (G.wo === 'skin' && k !== 'skin') probe(null); G.wo = k; neu(); };
function zeig() {
  const z = G.z, e = z.einstellungen; halt(); if (spruchFuer !== e.thema) { spruchFuer = e.thema; sprueche = []; spruch = zufall(SPRUECHE); ruf('sprueche', { name: e.thema }).then(l => { sprueche = l; if (l.length) { zeigSpruch(zufall(l)); } }).catch(() => 0); }
  welt(e.thema); document.body.classList.toggle('daheim', !z.konto || G.wo === 'start');
  $('#kopf').replaceChildren(el('img.logo', { src: textur('gui/title/minecraft'), alt: '' }), el('span.platz'), z.konto ? el('button.konto', { type: 'button', onclick: () => { optKat('start'); geh('einstellungen'); } }, skinKopf(), el('span', {}, z.konto.name)) : '');
  $('#leiste').replaceChildren(...z.konto ? [el('div.slots', {}, Object.entries(seiten).map(([k, [t]], n) => el('button.slot', { type: 'button', 'aria-label': t, title: `Taste ${n + 1}`, 'aria-current': k === G.wo ? 'page' : null, onclick: () => geh(k) }, symbol(k), el('span', {}, t)))), knopf(z.laeuft ? 'Läuft' : 'Spielen', () => spielen(), 'voll', { disabled: G.arbeit.laeuft || z.laeuft })] : []);
  const f = document.activeElement, marke = seite.contains(f) && f.getAttribute('aria-label'), stelle = marke && f.selectionStart, alt = $('.fenster'), ort = alt?.dataset.ort, rolle = alt?.querySelector('.inhalt').scrollTop;
  seite.replaceChildren(z.konto ? seiten[G.wo][1]() : tor());
  if (marke) { const n = [...seite.querySelectorAll('[aria-label]')].find(x => x.getAttribute('aria-label') === marke && x.tagName === f.tagName); n?.focus({ preventScroll: true }); if (stelle != null && n?.type !== 'range') try { n.setSelectionRange(stelle, stelle); } catch { } } const jetzt = $('.fenster'); if (jetzt && zeig.wo !== G.wo) jetzt.classList.add('auf'); zeig.wo = G.wo; if (jetzt && jetzt.dataset.ort === ort) jetzt.querySelector('.inhalt').scrollTop = rolle; // Neuzeichnen darf beim Tippen nicht stören
  if (z.konto && e.fertig && !zeig.auto) { zeig.auto = true; const s = saison(); if (e.autoThema && e.saison !== s && e.thema !== s) themaAn(s, true); else if (e.autoMod && Date.now() / 1000 - e.letzte > 86400) ruf('mods-aktualisieren', {}).catch(() => 0); }
}
G.zeig = zeig;
export async function rein(l) {
  for (const f of l) { if (/\.png$/i.test(f.name)) { await skinDatei(f); continue; } const art = /\.jar$/i.test(f.name) ? 'mod' : 'pack';
    try { const a = await fetch(`/api/rein?art=${art}&n=${encodeURIComponent(f.name)}`, { method: 'POST', headers: { 'X-Token': token }, body: f }), j = await a.json(); if (!a.ok) throw new Error(j.fehler); melde(`${f.name} ist drin`); G.wo = art === 'mod' ? 'mods' : 'packs'; modTab('meine'); packTab('meine'); } catch (e) { melde(`${f.name}: ${e.message}`, true); } } neu();
}
addEventListener('keydown', e => { if (e.ctrlKey || e.altKey || e.metaKey || $('#dialog').open || !G.z?.konto || /^(INPUT|SELECT|TEXTAREA)$/.test(document.activeElement?.tagName)) return; const k = Object.keys(seiten)[+e.key - 1]; if (k) geh(k); });
document.addEventListener('visibilitychange', () => document.hidden ? halt() : weiter());
const strom = new EventSource('/api/ereignisse?t=' + token);
strom.onmessage = async m => {
  const alt = G.arbeit, a = G.arbeit = JSON.parse(m.data), b = $('#arbeit'), z = G.z; b.hidden = !a.laeuft;
  if (a.laeuft) { b.style.setProperty('--w', (a.von ? 100 * a.teil / a.von : 0) + '%'); b.replaceChildren(el('div', { style: 'display:flex;justify-content:space-between;align-items:center' }, a.schritt || 'Geht los', ['anmelden', 'spielen'].includes(a.was) && el('button.knopf.klein', { type: 'button', onclick: () => mach('abbrechen', {}) }, 'Abbrechen')), el('i')); }
  if (alt.spiel !== a.spiel && alt.nr !== undefined && !a.laeuft && alt.nr === a.nr && !alt.laeuft) { if (a.absturz) melde('Minecraft ist abgestürzt. Den Bericht findest du auf der Startseite.', true); await neu(); }
  if (a.update && a.update !== alt.update) melde(`Version ${a.update} ist da. Sie gilt ab dem nächsten Start.`);
  if (z && a.laeuft !== alt.laeuft && a.nr) for (const s of document.querySelectorAll('.spielen,#leiste .voll')) s.disabled = a.laeuft || z.laeuft;
  if (!a.laeuft && a.nr && alt.nr !== undefined && (alt.laeuft || alt.nr !== a.nr)) {
    if (a.fehler) melde(a.fehler, true); else { if (a.was !== 'spielen' || !a.hinweis.length) melde({ einrichten: 'Alles fertig. Du kannst spielen.', laden: 'Ist drin', aktualisieren: 'Alles ist aktuell', spielen: 'Viel Spaß!', farbe: 'Neue Farbe ist drin', thema: 'Neues Thema ist an', mischen: 'Dein Pack ist fertig und an', sichern: 'Welt ist gesichert', anmelden: G.z?.einstellungen.appId ? 'Du bist drin' : 'Meld dich jetzt im Minecraft Launcher an' }[a.was] || 'Fertig'); a.hinweis.forEach(h => melde(h, true)); } await neu();
  }
};
let tief = 0; addEventListener('dragenter', e => { e.preventDefault(); tief++; $('#abwurf').hidden = false; }); addEventListener('dragover', e => e.preventDefault()); addEventListener('dragleave', () => { if (--tief <= 0) { tief = 0; $('#abwurf').hidden = true; } }); addEventListener('drop', e => { e.preventDefault(); tief = 0; $('#abwurf').hidden = true; if (e.dataTransfer.files.length) rein([...e.dataTransfer.files]); });
neu();
