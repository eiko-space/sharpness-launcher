// Farbe (#rrggbb) -> [grad, satt, tiefe] für drehe() in figur.js. Damit sehen Teile und Vorlagen so aus wie in der Vorschau.
export function ausHex(hex) {
  const [r, g, b] = [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16) / 255), hi = Math.max(r, g, b), lo = Math.min(r, g, b), c = hi - lo, L = (hi + lo) / 2;
  const h = !c ? 0 : 60 * (hi === r ? ((g - b) / c + 6) % 6 : hi === g ? (b - r) / c + 2 : (r - g) / c + 4), S = !c ? 0 : c / (1 - Math.abs(2 * L - 1));
  const klemm = (v, a, z) => Math.min(z, Math.max(a, v));
  return [h - 262, Math.min(1.35, S / .66), klemm(Math.log(klemm(L, .08, .92)) / Math.log(.58), .35, 2.6)];
}
