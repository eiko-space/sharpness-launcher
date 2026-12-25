// Die 3D-Figur: eine Leinwand, die von Seite zu Seite mitwandert
import { el, G, farben } from './kern.js';
let figur = null, laedt = null, hinten = false, letzterSkin = '', letzterUmhang; const leinwand = el('canvas', { 'aria-label': 'Deine Figur, mit der Maus drehen' }); let eigener = null;
export const skinURL = (n, t) => `/api/skinbild?n=${encodeURIComponent(n)}&t=${t}`;
import { token, capeFaerbt } from './kern.js';
export const istSchmal = n => /schmal|\(schmal\)/.test(n || '');
export async function anziehen() {
  if (!figur || !G.z) return; const s = G.z.set, e = G.z.einstellungen, skin = e.skin || 'Sharpness_Skin_breit.png';
  figur.zieh({ ...s, rang: G.z.zeit.rang }); const f = e.farbe || 'violett';
  if (figur.farbe !== f) { figur.farbe = f; figur.zieh({ farbe: farben[f].slice(1) }); letzterSkin = ''; }
  figur.fluegel(s.fluegelform || 'kristall').catch(() => 0);
  if (!eigener && e.setHash && letzterSkin !== skin) { letzterSkin = skin; figur.skinBild(skinURL(skin, token), istSchmal(skin)).catch(() => 0); }
  const u = e.umhang || ''; if (letzterUmhang !== u + f) { letzterUmhang = u + f; figur.cape(u ? `/umhang/${u}.png` : '', capeFaerbt.includes(u)).catch(() => 0); }
}
// probe zeigt einen Skin an, der noch nicht gespeichert ist
export function probe(c, schmal) { eigener = c && { c, schmal }; if (!c) { letzterSkin = ""; return anziehen(); } figur?.skinBild(c, schmal).catch(() => 0); }
export function buehne(pose = 'steh', rueck = false) {
  const d = el('div.figur', {}, leinwand), flach = () => d.replaceChildren(el('img', { src: 'held.webp', alt: '', style: 'height:100%;width:100%;object-fit:contain' }));
  if (!G.z.einstellungen.figur) { flach(); return d; }
  requestAnimationFrame(async () => { try { laedt ||= import('./figur/figur.js').then(m => m.baueFigur(leinwand)); figur = await laedt; await anziehen(); if (!d.isConnected) return; figur.bewege(pose); figur.dreh(hinten = rueck); if (!document.hidden) figur.start(); if (eigener) await figur.skinBild(eigener.c, eigener.schmal); } catch (e) { console.warn(e); flach(); } });
  return d;
}
export function gesten() {
  if (!G.z.einstellungen.figur) return null; const l = [['steh', 'Stehen'], ['lauf', 'Laufen'], ['hit', 'Schlagen'], ['gleit', 'Fliegen']].map(([m, t]) => el('button', { type: 'button', 'aria-pressed': String(m === 'steh'), onclick: e => { figur?.bewege(m); for (const b of l) b.setAttribute('aria-pressed', String(b === e.currentTarget)); if (m === 'hit') setTimeout(() => figur?.art === 'steh' && l.forEach((b, i) => b.setAttribute('aria-pressed', String(i === 0))), 2800); } }, t));
  return el('div.gesten', {}, l, el('button.dreh', { type: 'button', 'aria-label': 'Umdrehen', title: 'Umdrehen', onclick: () => figur?.dreh(hinten = !hinten) }));
}
export const halt = () => figur?.stopp(), weiter = () => leinwand.isConnected && figur?.start();
