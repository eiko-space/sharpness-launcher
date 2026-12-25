// Themen, Werkstatt und Texture Packs
import { el, G, mach, dann, melde, neu, oeffne, knopf, schalter, bild, kiste, blatt, frage, textur, themaVon, dateiKnopf } from './kern.js';
import { suche } from './mods.js'; import { rein } from './app.js';
let tab = 'themen', bank = null, name = ''; export const packTab = t => tab = t;
const PROBE = { schwerter: 'item/netherite_sword', werkzeuge: 'item/netherite_axe', ruestung: 'item/netherite_helmet', totem_kristall: 'item/totem_of_undying', bloecke: 'block/obsidian', tnt: 'block/tnt_side', kisten: 'block/shulker_box', herzen: 'gui/sprites/hud/heart/full', leiste: 'gui/sprites/hud/hotbar_selection', menue: 'gui/title/minecraft', himmel: null, sonstiges: 'item/experience_bottle' };
const vorschau = (teil, thema) => PROBE[teil] ? el('img', { src: textur(PROBE[teil], thema), alt: '', onerror: e => e.target.replaceWith(el('img', { src: `/themen/${thema}/hintergrund.jpg`, alt: '' })) }) : el('img', { src: `/themen/${thema}/hintergrund.jpg`, alt: '' });
export const packName = n => n === G.z.farbpack ? 'Deine Klingenfarbe' : n.replace(/\.zip$/i, '').replace(/^Eigenes /, '');
export function packs() {
  const z = G.z, e = z.einstellungen, geh = t => { tab = t; G.zeig(); };
  const kopf = (...k) => blatt('Packs', { bereiche: [['themen', 'Themen', z.themen.length], ['werkstatt', 'Selbst mischen'], ['meine', 'Meine Packs', z.packs.length], ['suche', 'Mehr Packs'], ['shader', 'Shader']], jetzt: tab, geh, knoepfe: [dateiKnopf('Pack-Datei einbauen', '.zip', rein), knopf('Ordner öffnen', () => oeffne('packs'))] }, k);
  if (tab === 'themen') return kopf(el('p.vorspann', {}, 'Ein Klick zieht alles um: Texturen, Flügel, Cape und den Launcher.'), el('div.themen', {}, z.themen.map(t => el('button.thema', { type: 'button', 'aria-pressed': String(t.id === e.thema), 'aria-label': t.name, style: `--t:${t.farben.tief};--s2:${t.farben.spitze}`, onclick: () => t.id !== e.thema && themaAn(t.id) }, el('img', { src: `/themen/${t.id}/bild.png`, alt: '', onerror: x => { x.target.onerror = null; x.target.src = `/themen/${t.id}/hintergrund.jpg`; } }), t.id === e.thema && el('em', {}, 'An'), el('div', {}, el('h2', {}, t.name), el('p', {}, t.satz))))),
    el('div', { style: 'height:14px' }), kiste('', el('div.zeile', {}, el('div', {}, 'Thema wechselt mit der Jahreszeit', el('small', {}, 'Halloween im Oktober, Weihnachten im Dezember, danach von selbst weiter')), schalter(e.autoThema, 'Thema wechselt mit der Jahreszeit', v => { e.autoThema = v; mach('java', { autoThema: v }).then(neu); }))));
  if (tab === 'werkstatt') return kopf(werkstatt());
  if (tab === 'suche') return kopf(suche('resourcepack', new Set()));
  if (tab === 'shader') return kopf(el('p.leise', { style: 'margin-bottom:12px' }, 'Shader brauchen die Mod Iris und einen guten PC. Iris kommt beim ersten Shader von selbst dazu.'), z.shader.length > 0 && el('ul.liste', { style: 'margin-bottom:18px' }, z.shader.map(s => el('li', {}, el('div.leer'), el('b', {}, packName(s.datei)), schalter(s.an, s.datei, x => dann('shader-an', { datei: x ? s.datei : '' }))))), suche('shader', new Set()));
  const an = z.packs.filter(p => p.an).map(p => p.datei), setz = l => dann('pack-reihe', { liste: l });
  return kopf(el('div.reihe', { style: 'margin-bottom:12px' }, el('p.leise', { style: 'flex:1' }, 'Das oberste Pack gewinnt.'), z.normal.packs && knopf('Aus normalem Minecraft kopieren', async () => { const r = await dann('uebernehmen', { was: { packs: true } }); if (r) melde(r.anzahl ? `${r.anzahl} Packs kopiert` : 'Keine neuen Packs gefunden'); })),
    z.packs.length ? el('ul.liste', {}, z.packs.map(p => { const i = an.indexOf(p.datei), tausch = d => { const l = [...an];[l[i], l[i + d]] = [l[i + d], l[i]]; setz(l); };
      return el('li' + (p.an ? '' : '.aus'), {}, bild(p.bild), el('div', {}, el('b', {}, packName(p.datei)), el('p', {}, p.text.split('\n').pop())), el('div.reihe', {},
        p.an && an.length > 1 && [knopf('Hoch', () => tausch(-1), 'klein', { 'aria-label': p.datei + ' nach oben', disabled: i === 0 }), knopf('Runter', () => tausch(1), 'klein', { 'aria-label': p.datei + ' nach unten', disabled: i === an.length - 1 })],
        p.datei !== z.farbpack && knopf('Entfernen', () => frage(`${packName(p.datei)} entfernen?`, 'Das Pack kommt in den Papierkorb vom Launcher.', 'Entfernen', () => dann('pack-weg', { datei: p.datei }, 'Pack ist raus')), 'klein'),
        schalter(p.an, p.datei, x => x ? dann('pack-an', { datei: p.datei }) : setz(an.filter(n => n !== p.datei))))); })) : el('p', {}, 'Noch keine Packs. Zieh eine .zip in dieses Fenster.'));
}
export const themaAn = (id, auto) => mach('thema', { name: id, an: !!auto });
function werkstatt() {
  const z = G.z; bank ||= { haupt: z.einstellungen.thema || 'sharpness', wahl: {} }; const von = t => bank.wahl[t] || bank.haupt, neuMalen = () => alt.replaceWith(alt = bau()); let alt;
  function bau() {
    const feld = el('input', { type: 'text', maxLength: 30, placeholder: 'Name von deinem Pack', 'aria-label': 'Name von deinem Pack', value: name, oninput: x => name = x.target.value });
    return el('div.werkbank', {}, el('section.kiste', {}, el('div.teil', {}, el('b', {}, 'Alles auf einmal'), wahl(null, bank.haupt)), z.teile.filter(t => t.id !== 'sonstiges').map(t => el('div.teil', {}, el('span', {}, t.name), wahl(t.id, von(t.id))))),
      el('aside.kiste.schau', {}, el('h2', {}, 'Dein Mix'), el('p.leise', {}, 'Wähl links für jedes Teil, aus welchem Thema es kommt.'), el('div.item', {}, z.teile.filter(t => t.id !== 'sonstiges').map(t => el('span', { title: t.name }, vorschau(t.id, von(t.id))))), feld, el('div.reihe', {}, knopf('Bauen und anziehen', () => mach('mischen', { name, art: bank.haupt, werte: bank.wahl }), 'voll'), knopf('Zufall', () => { const r = () => z.themen[Math.floor(Math.random() * z.themen.length)].id; bank = { haupt: r(), wahl: Object.fromEntries(z.teile.map(t => [t.id, r()])) }; neuMalen(); })),
        z.mischungen.length > 0 && [el('h3', { style: 'margin:18px 0 8px' }, 'Schon gebaut'), el('div.reihe', {}, z.mischungen.map(m => knopf(m.name, () => { bank = { haupt: m.haupt, wahl: { ...m.wahl } }; name = m.name; neuMalen(); }, 'klein')))]));
  }
  const wahl = (teil, jetzt) => el('div.wahlen', {}, z.themen.map(t => el('button', { type: 'button', title: t.name, 'aria-label': (teil || 'Alles') + ' ' + t.name, 'aria-pressed': String(t.id === jetzt), style: `--t:${t.farben.tief};--s2:${t.farben.spitze}`, onclick: () => { if (teil) bank.wahl[teil] = t.id; else bank = { haupt: t.id, wahl: {} }; neuMalen(); } }, vorschau(teil || 'schwerter', t.id))));
  return alt = bau();
}
