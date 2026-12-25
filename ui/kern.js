// Gemeinsames für alle Seiten
export const token = location.hash.slice(1) || sessionStorage.t || ''; sessionStorage.t = token; history.replaceState(null, '', '/');
export const $ = s => document.querySelector(s), G = { z: null, wo: 'start', arbeit: { laeuft: false }, zeig() { } };
export const seite = $('#seite');
// el baut Elemente; Texte aus Mods und dem Internet landen nie als HTML in der Seite.
export function el(t, a = {}, ...k) {
  const [n, ...c] = t.split('.'), e = document.createElement(n || 'div'); if (c.length) e.className = c.join(' ');
  for (const [x, v] of Object.entries(a)) { if (v == null || v === false) continue; if (x.startsWith('on')) e.addEventListener(x.slice(2), v); else if (x === 'style') e.style.cssText = v; else if (x in e && x !== 'list') e[x] = v; else e.setAttribute(x, v === true ? '' : v); }
  e.append(...k.flat(9).filter(x => x != null && x !== false)); return e;
}
export function melde(t, schlecht) { const w = $('#meldungen'); while (w.children.length > 1) w.firstChild.remove(); const m = el(schlecht ? 'div.schlecht' : 'div', {}, t); w.append(m); setTimeout(() => m.remove(), schlecht ? 9000 : 3500); }
export async function ruf(was, daten) {
  let a; try { a = await fetch('/api/' + was, { method: daten === undefined ? 'GET' : 'POST', headers: { 'X-Token': token }, body: daten === undefined ? undefined : JSON.stringify(daten) }); } catch { throw new Error('Der Launcher ist zu. Mach dieses Fenster zu und starte ihn neu.'); }
  const j = await a.json().catch(() => ({ fehler: 'Der Launcher antwortet nicht richtig. Starte ihn neu.' })); if (!a.ok) throw new Error(j.fehler); return j;
}
export async function mach(was, daten, gut) { try { const r = await ruf(was, daten); if (gut) melde(gut); return r || true; } catch (e) { melde(e.message, true); return null; } }
export async function neu() { try { G.z = await ruf('zustand'); } catch (e) { melde(e.message, true); return; } G.zeig(); }
export async function dann(was, daten, gut) { const r = await mach(was, daten, gut); await neu(); return r; }
export const oeffne = ziel => mach('oeffnen', { ziel });
export const knopf = (t, f, k = '', a = {}) => el('button.knopf' + (k && '.' + k), { type: 'button', onclick: f, ...a }, t);
export const schalter = (an, name, f) => el('input.schalter', { type: 'checkbox', role: 'switch', checked: an, 'aria-label': name, onchange: e => f(e.target.checked, e.target) });
export const bild = u => u ? el('img', { src: u, alt: '', loading: u.startsWith('data:') ? 'eager' : 'lazy' }) : el('div.leer');
export const spaeter = (f, ms = 350) => { let t; return (...a) => { clearTimeout(t); t = setTimeout(() => f(...a), ms); }; };
export const zeile = (t, s, ...r) => el('div.zeile', {}, el('div', {}, t, s && el('small', {}, s)), ...r);
export function regler(name, info, wert, min, max, step, fmt, f) { const o = el('output', {}, fmt(wert)); return zeile(name, info, el('div.regler', {}, el('input', { type: 'range', min, max, step, value: wert, 'aria-label': name, style: `--w:${100 * (wert - min) / (max - min)}%`, oninput: e => { o.textContent = fmt(+e.target.value); e.target.style.setProperty('--w', 100 * (e.target.value - min) / (max - min) + '%'); }, onchange: e => f(+e.target.value) }), o)); }
export const kiste = (t, ...k) => el('section.kiste', {}, t && el('h2', {}, t), k);
// Jede Seite ist gleich gebaut: links Titel, Bereiche und Knöpfe, in der Mitte der Inhalt, bei Skin und Flügeln rechts die Figur.
// m = { bereiche: [[id, Name, Zahl]], jetzt, geh, knoepfe, hinweis, figur, oben }
export const blatt = (t, m, ...k) => el('div.fenster' + (m.figur ? '.mitfigur' : ''), { 'data-ort': G.wo + '/' + (m.jetzt || '') }, el('aside.menue', {}, el('h1', {}, t), m.oben, m.bereiche && el('nav', { 'aria-label': t }, m.bereiche.map(([id, n, z]) => el('button', { type: 'button', 'aria-current': id === m.jetzt ? 'true' : null, onclick: () => m.geh(id) }, n, z != null && el('i', { 'aria-hidden': 'true' }, String(z))))), el('span.platz'), m.hinweis && el('p.leise', {}, m.hinweis), m.knoepfe && el('div.knoepfe', {}, m.knoepfe)), el('div.inhalt', { tabIndex: -1 }, k), m.figur && el('div.vitrine', {}, m.figur));
export function frage(t, s, ja, f) { const d = $('#dialog'); d.replaceChildren(el('h2', {}, t), el('p', {}, s), el('div.reihe', { style: 'margin-top:20px' }, knopf(ja, () => { d.close(); f(); }, 'voll'), knopf('Abbrechen', () => d.close()))); d.showModal(); }
export const textur = (n, thema) => `/api/textur?thema=${thema || G.z.einstellungen.thema || 'sharpness'}&n=${n}&t=${token}`;
export const themaVon = id => G.z.themen.find(t => t.id === id) || G.z.themen[0];
export const zahl = n => Intl.NumberFormat('de', { notation: 'compact' }).format(n);
export function dateiKnopf(t, accept, f) { const i = el('input', { type: 'file', accept, multiple: accept !== '.png', hidden: true, 'aria-label': t, onchange: e => { f([...e.target.files]); e.target.value = ''; } }); return [i, knopf(t, () => i.click())]; }

// Klingenfarben: dieselben Werte wie in farbe.go
export const farben = { violett: ['Violett', 0, 1], eis: ['Eis', -55, 1], blut: ['Blut', 94, 1.05, 1.45], gift: ['Gift', -115, .9], gold: ['Gold', 143, 1], rosa: ['Rosa', 58, 1], chrom: ['Chrom', 0, 0], kuerbis: ['Kürbis', 121, 1.1, 1.25] };
// Flügel-Designs: Farbe -> [Ordner, Name, Satz]
export const capeZu = { frost: 'schneeflocke', daemon: 'blutdrache', natter: 'giftklinge', engel: 'sonnenklinge', falter: 'rosenherz', mecha: 'klinge', phoenix: 'kuerbis' }, capeFaerbt = ['schwert', 'drache', 'dornenherz', 'mond'];
export const formen = { violett: ['kristall', 'Kristallklingen', 'Das Original mit Stachelketten'], eis: ['frost', 'Frostsplitter', 'Eis mit schwebenden Splittern'], blut: ['daemon', 'Dämon', 'Flughaut mit Knochenschweif'], gift: ['natter', 'Giftlibelle', 'Adernetz mit Gifttropfen'], gold: ['engel', 'Seraph', 'Weiche Federn mit Goldband'], rosa: ['falter', 'Blütenfalter', 'Schmetterling mit Blütenranken'], chrom: ['mecha', 'Mecha', 'Klingen, Triebwerk, Greifklaue'], kuerbis: ['phoenix', 'Phönix', 'Federn aus Feuer und Glut'] };
export const formVon = id => Object.values(formen).find(f => f[0] === id) || formen.violett;
export const farbTon = k => { const [, g, s] = farben[k] || farben.violett; return `hsl(${259 + g} ${s ? 88 : 5}% ${k === 'blut' ? 50 : k === 'kuerbis' ? 56 : 66}%)`; };
export const farbReihe = (jetzt, f) => el('div.farben', { role: 'group', 'aria-label': 'Farbe' }, Object.entries(farben).map(([k, [n]]) => el('button', { type: 'button', title: n, 'aria-label': n, 'aria-pressed': String(k === jetzt), style: `--f:${farbTon(k)}`, onclick: () => k !== jetzt && f(k) })));
