// Die Symbole der Leiste: 16 x 16 Pixel, von Hand gesetzt (t/pixel.py). Sie sind violett und werden hier auf die Farbe vom Thema gedreht.
import { el, G, themaVon } from './kern.js'; import { drehe } from './figur/figur.js'; import { ausHex } from './skin/faerben.js';
const roh = {}, fertig = new Map(); const lade = k => roh[k] ||= new Promise((ja, nein) => { const i = new Image(); i.onload = () => ja(i); i.onerror = nein; i.src = `/symbole/${k}.png`; });
export function symbol(k) {
  const c = el('canvas.symbol', { width: 16, height: 16, 'aria-hidden': 'true' }), farbe = themaVon(G.z.einstellungen.thema).farben.akzent, id = k + farbe, g = c.getContext('2d'); if (fertig.has(id)) { g.putImageData(fertig.get(id), 0, 0); return c; }
  lade(k).then(i => { g.drawImage(i, 0, 0); const d = g.getImageData(0, 0, 16, 16), [grad, satt] = ausHex(farbe); if (Math.abs(grad) > 8) drehe(new Uint8Array(d.data), d.data, grad, satt); fertig.set(id, d); g.putImageData(d, 0, 0); }).catch(() => 0); return c;
}
