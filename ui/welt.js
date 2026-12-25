// Panorama und Pixel-Partikel vom Thema. Steht still, wenn das Fenster weg ist oder das Spiel läuft.
import { $, G, themaVon } from './kern.js';
const c = $('#luft'), g = c.getContext('2d'), ruhig = matchMedia('(prefers-reduced-motion: reduce)'), Q = 3; let teile = [], art = '', farbe = [], laeuft = false, da = '', zuletzt = 0;
const MUSTER = { // kleine Pixelbilder, 1 und 2 sind Farben
  schnee: ['1', '11|11', '010|111|010'], funken: ['1', '010|121|010', '1|2|1'], glut: ['1', '2', '12'], sterne: ['1', '010|121|010', '00100|00200|12221|00200|00100'], blasen: ['0110|1001|1001|0110', '010|101|010'],
  bluete: ['110|121|011', '12|21'], herz: ['1010|1111|0110', '01010|12111|01110|00100'], fledermaus: ['1000001|1101011|0111110|0010100', '0100010|1111111|1011101|0001000']
}, FALL = { schnee: [.0, .35], bluete: [.25, .4], fledermaus: [.7, 0], herz: [0, -.25], blasen: [0, -.3], glut: [.1, -.5], funken: [0, -.12], sterne: [0, 0] };
function neuesTeil(ueberall) { const m = MUSTER[art], i = Math.floor(Math.random() ** 1.7 * m.length), [, vy] = FALL[art]; return { b: m[i].split('|'), x: Math.random() * c.width, y: ueberall ? Math.random() * c.height : vy > 0 ? -5 : vy < 0 ? c.height + 5 : Math.random() * c.height, t: Math.random() * 9, v: .5 + Math.random(), a: .35 + Math.random() * .55 }; }
// Das Bild vom Thema. Es folgt der Maus ein kleines Stück und schwebt ganz ruhig.
let ladung = 0, winkel = 0, zx = 0, zy = 0, mx = 0, my = 0; addEventListener('pointermove', e => { zx = e.clientX / innerWidth - .5; zy = e.clientY / innerHeight - .5; });
function bilderLaden(id) {
  const nr = ++ladung, i = new Image(); i.alt = ''; i.onload = () => { if (nr !== ladung) return; const w = $('#welt'), alt = [...w.children]; w.append(i); ruecken(); setTimeout(() => alt.forEach(x => x.remove()), 650); }; i.src = `/themen/${id}/hintergrund.jpg`;
}
function ruecken() { const i = $('#welt').lastElementChild; if (i) i.style.transform = `scale(1.07) translate(${(-mx * 3.2 + Math.sin(winkel * .7) * .8).toFixed(3)}%,${(-my * 3 + Math.sin(winkel) * .7).toFixed(3)}%)`; }
function mal(t) {
  if (!laeuft) return; requestAnimationFrame(mal); if (t - zuletzt < 32) return; const d = Math.min(3, (t - zuletzt) / 33); zuletzt = t; g.clearRect(0, 0, c.width, c.height); winkel += .006 * d; mx += (zx - mx) * .1 * d; my += (zy - my) * .1 * d; ruecken(); const [vx, vy] = FALL[art];
  teile.forEach((p, i) => { p.t += .03 * d; p.x += (vx * p.v + Math.sin(p.t + i) * .18) * d; p.y += (vy * p.v + (art === 'fledermaus' ? Math.sin(p.t * 3) * .35 : 0)) * d;
    if (p.y > c.height + 6 || p.y < -8) teile[i] = p = neuesTeil(false); if (p.x > c.width + 8) p.x = -8; if (p.x < -9) p.x = c.width + 7;
    const flug = art === 'fledermaus' ? MUSTER.fledermaus[Math.floor(p.t * 8) % 2].split('|') : p.b; g.globalAlpha = p.a * (art === 'sterne' || art === 'funken' ? .4 + .6 * Math.abs(Math.sin(p.t * 1.4 + i)) : 1);
    flug.forEach((z, y) => { for (let x = 0; x < z.length; x++) if (z[x] !== '0') { g.fillStyle = farbe[z[x] - 1]; g.fillRect(Math.round(p.x) + x, Math.round(p.y) + y, 1, 1); } }); });
}
function passe() { c.width = Math.ceil(innerWidth / Q); c.height = Math.ceil(innerHeight / Q); teile = Array.from({ length: art === 'fledermaus' ? 16 : 54 }, () => neuesTeil(true)); }
addEventListener('resize', () => { if (art) passe(); });
export function takt() { const soll = !document.hidden && !G.z?.laeuft && !ruhig.matches && !!art && G.z?.einstellungen.lebendig !== false; if (soll && !laeuft) { laeuft = true; requestAnimationFrame(mal); } else if (!soll) { laeuft = false; g.clearRect(0, 0, c.width, c.height); } }
// Knöpfe in der Farbe vom Thema: helle Schrift, solange sie gut lesbar ist, sonst dunkle
const licht = c => c.reduce((s, x, i) => { x /= 255; return s + [.2126, .7152, .0722][i] * (x <= .04045 ? x / 12.92 : ((x + .055) / 1.055) ** 2.4); }, 0);
function knopfFarbe(r, f) { let c = [1, 3, 5].map(i => parseInt(f.akzent.slice(i, i + 2), 16)); const weiss = 1.05 / (licht(c) + .05) > 2.6; while (weiss && 1.05 / (licht(c) + .05) < 4.7) c = c.map(x => x * .97); r.setProperty('--voll', `rgb(${c.map(Math.round)})`); r.setProperty('--aufakzent', weiss ? '#fff' : f.tief); }
export function welt(id) {
  const t = themaVon(id); if (!t) return takt(); if (da !== t.id) {
    da = t.id; const f = t.farben, r = document.documentElement.style; for (const k of Object.keys(f)) r.setProperty('--' + k, f[k]); knopfFarbe(r, f);
    bilderLaden(t.id);
    art = MUSTER[t.partikel] ? t.partikel : 'funken'; farbe = art === 'fledermaus' ? [f.tief, f.akzent] : art === 'schnee' ? ['#fff', f.spitze] : [f.spitze, f.akzent2]; passe();
  } takt();
}
document.addEventListener('visibilitychange', takt);
// Welche Zeit im Jahr ist gerade?
export function saison(d = new Date()) {
  const t = (d.getMonth() + 1) * 100 + d.getDate(), j = d.getFullYear(), a = j % 19, b = Math.floor(j / 100), k = j % 100, h = (19 * a + b - Math.floor(b / 4) - Math.floor((b - Math.floor((b + 8) / 25) + 1) / 3) + 15) % 30, l = (32 + 2 * (b % 4) + 2 * Math.floor(k / 4) - h - k % 4) % 7, m = Math.floor((a + 11 * h + 22 * l) / 451), o = new Date(j, Math.floor((h + l - 7 * m + 114) / 31) - 1, (h + l - 7 * m + 114) % 31 + 1), tage = (new Date(j, d.getMonth(), d.getDate()) - o) / 864e5;
  const id = t >= 1201 && t <= 1227 ? 'weihnachten' : t >= 1228 || t <= 106 ? 'silvester' : t <= 207 ? 'frost' : t <= 216 ? 'valentin' : tage >= -14 && tage <= 1.5 ? 'ostern' : t >= 601 && t <= 831 ? 'sommer' : t >= 1010 && t <= 1102 ? 'halloween' : 'sharpness';
  return G.z.themen.some(x => x.id === id) ? id : 'sharpness';
}
