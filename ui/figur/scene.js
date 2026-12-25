// scene.js - everything that is not part of skinview3d: item models, floating wings, light effects, sparks, animated textures. Used by the page and by the picture scripts.
// three.js classes are taken from the running viewer, so only one copy of the library is loaded.
const makeKit = v => {
  const m = v.playerObject.skin.head.innerLayer, Box = m.geometry.constructor;
  return { Mesh: m.constructor, Group: v.playerWrapper.constructor, Box, Geo: Object.getPrototypeOf(Box), Attr: m.geometry.attributes.position.constructor, Mat: m.material.constructor, Tex: m.material.map.constructor, Vec: m.position.constructor, Light: v.cameraLight.constructor };
};
const loadPic = src => new Promise((ok, no) => { const i = new Image(); i.onload = () => ok(i); i.onerror = no; i.src = src; });
const loadTex = (K, src) => loadPic(src).then(i => { const t = new K.Tex(i); t.magFilter = 1003; t.minFilter = 1003; t.generateMipmaps = false; t.needsUpdate = true; return t; });
const matOf = (K, map) => new K.Mat({ map, transparent: true, alphaTest: .5, side: 2 });

// pixels of a picture (or of one square frame of a strip). See-through pixels take over the colour of their neighbours, so nothing gets a dark edge when it is drawn small.
function pixels(img, y0 = 0, h = img.height) {
  const w = img.width, c = document.createElement('canvas'); c.width = w; c.height = h; const g = c.getContext('2d', { willReadFrequently: true }); g.drawImage(img, 0, -y0);
  const d = g.getImageData(0, 0, w, h).data, full = new Uint8Array(w * h); for (let i = 0; i < full.length; i++) full[i] = d[i * 4 + 3] > 127 ? 1 : 0;
  const near = [-1, 1, -w, w];
  for (let round = 1; round < 3; round++) for (let y = 0, i = 0; y < h; y++) for (let x = 0; x < w; x++, i++) {
    if (full[i]) continue; let r = 0, q = 0, b = 0, n = 0;
    for (let k = 0; k < 4; k++) { const j = i + near[k]; if (k === 0 && !x || k === 1 && x === w - 1 || j < 0 || j >= full.length || !full[j] || full[j] > round) continue; r += d[j * 4]; q += d[j * 4 + 1]; b += d[j * 4 + 2]; n++; }
    if (n) { d[i * 4] = r / n; d[i * 4 + 1] = q / n; d[i * 4 + 2] = b / n; full[i] = round + 1; }
  }
  return { data: new Uint8Array(d.buffer), width: w, height: h };
}
// large pixels stay sharp from close up, from far away they are smoothed instead of flickering
const softTex = (K, image) => { const t = new K.Tex(); t.image = image; t.isDataTexture = true; t.magFilter = 1003; t.minFilter = 1006; t.generateMipmaps = false; t.needsUpdate = true; return t; };

// Animation of an item texture as in the game (.mcmeta): frames below each other, "frames" = numbers or { index, time }, times in game ticks (50 ms).
// draw(a, b, k) paints frame a, mixed with k parts of frame b. at(t) paints only when something has changed and says so.
function film(count, a, draw) {
  a ||= {}; const F = (a.frames || [...Array(count).keys()]).map(q => typeof q === 'object' ? [q.index, q.time || a.frametime || 1] : [q, a.frametime || 1]), all = F.reduce((s, q) => s + q[1], 0); let last = '';
  return { all, wait: F[0][1], at(t) {
    t = (t % all + all) % all; let i = 0; while (t >= F[i][1]) t -= F[i++][1];
    const p = F[i][0], q = F[(i + 1) % F.length][0], k = a.interpolate && p !== q ? Math.floor(t / F[i][1] * 6) / 6 : 0, key = k ? p + '>' + q + k : '' + p; if (key === last) return false; last = key; draw(p, q, k); return true;
  } };
}
const frames = i => Math.max(1, Math.round(i.height / i.width));
function filmTex(K, img, a) { // texture for the 3D models that plays the strip: returns { tex, film }
  const n = frames(img), F = [...Array(n).keys()].map(i => pixels(img, i * img.width, img.width)), now = new Uint8Array(F[0].data), tex = softTex(K, { data: now, width: img.width, height: img.width });
  const roh = F.map(f => new Uint8Array(f.data));
  return { tex, faerbe: um => { roh.forEach((r, i) => um(r, F[i].data)); now.set(F[0].data); tex.needsUpdate = true; }, film: film(n, a, (p, q, k) => { const A = F[p].data, B = F[q].data; if (k) for (let i = 0; i < now.length; i++) now[i] = A[i] + (B[i] - A[i]) * k; else now.set(A); tex.needsUpdate = true; }) };
}
function filmIcon(canvas, img, a) { // the same for a flat picture on the page
  const s = canvas.width = canvas.height = img.width, g = canvas.getContext('2d'), put = (i, k) => { g.globalAlpha = k; g.drawImage(img, 0, i * s, s, s, 0, 0, s, s); };
  const f = film(frames(img), a, (p, q, k) => { g.clearRect(0, 0, s, s); put(p, 1); if (k) put(q, k); }); f.at(0); return f;
}

const CORNERS = { // corners top-left, bottom-left, bottom-right, top-right as seen from outside
    north: (a, b) => [[b[0], b[1], a[2]], [b[0], a[1], a[2]], [a[0], a[1], a[2]], [a[0], b[1], a[2]]], south: (a, b) => [[a[0], b[1], b[2]], [a[0], a[1], b[2]], [b[0], a[1], b[2]], [b[0], b[1], b[2]]],
    west: (a, b) => [[a[0], b[1], a[2]], [a[0], a[1], a[2]], [a[0], a[1], b[2]], [a[0], b[1], b[2]]], east: (a, b) => [[b[0], b[1], b[2]], [b[0], a[1], b[2]], [b[0], a[1], a[2]], [b[0], b[1], a[2]]],
    up: (a, b) => [[a[0], b[1], a[2]], [a[0], b[1], b[2]], [b[0], b[1], b[2]], [b[0], b[1], a[2]]], down: (a, b) => [[a[0], a[1], b[2]], [a[0], a[1], a[2]], [b[0], a[1], a[2]], [b[0], a[1], b[2]]] };
// Minecraft element model (0..16 units, uv 0..16) -> group with one mesh per texture. mats = { textureKey: material }
function itemModel(K, model, mats) {
  const g = new K.Group(), by = {}, R = Math.PI / 180, AX = { x: [1, 2], y: [2, 0], z: [0, 1] };
  for (const e of model.elements) {
    const r = e.rotation, c = r ? Math.cos(r.angle * R) : 1, n = r ? Math.sin(r.angle * R) : 0, k = r && r.rescale ? 1 / Math.abs(c) : 1, [i, j] = r ? AX[r.axis] : [0, 1];
    for (const [d, f] of Object.entries(e.faces)) {
      const s = by[f.texture] ||= { P: [], U: [] }, t = f.uv, q = CORNERS[d](e.from, e.to).map(p => { if (!r) return p; const o = r.origin, a = (p[i] - o[i]) * k, b = (p[j] - o[j]) * k; p = [...p]; p[i] = o[i] + a * c - b * n; p[j] = o[j] + a * n + b * c; return p; });
      let u = [[t[0], t[1]], [t[0], t[3]], [t[2], t[3]], [t[2], t[1]]]; for (let k = (f.rotation || 0) / 90; k > 0; k--) u = [u[1], u[2], u[3], u[0]];
      for (const i of [0, 1, 2, 0, 2, 3]) { s.P.push(...q[i]); s.U.push(u[i][0] / 16, 1 - u[i][1] / 16); }
    }
  }
  for (const [key, s] of Object.entries(by)) g.add(new K.Mesh(shape(K, s.P, s.U), mats[key.slice(1)]));
  return g;
}
const shape = (K, P, U, N = []) => { const geo = new K.Geo(); geo.setAttribute('position', new K.Attr(new Float32Array(P), 3)); geo.setAttribute('uv', new K.Attr(new Float32Array(U), 2)); if (N.length) geo.setAttribute('normal', new K.Attr(new Float32Array(N), 3)); else geo.computeVertexNormals(); return geo; };
const reach = (g, m) => { let a = 1e9, b = -1e9, s = 0; g.traverse(o => { const p = o.geometry?.attributes.position; if (p) for (let i = 0; i < p.count; i++) { const y = p.getY(i) - m; a = Math.min(a, y); b = Math.max(b, y); s = Math.max(s, Math.hypot(p.getX(i) - m, p.getZ(i) - m)); } }); return [a, b, s]; }; // lowest, highest and widest point of an item model around its middle m
const display = (K, inner, t, left) => { // translate * rotate XYZ * scale, then the model is centred on (8, 8, 8)
  const R = Math.PI / 180, g = new K.Group(), c = new K.Group(), i = left ? -1 : 1, q = { rotation: [0, 0, 0], translation: [0, 0, 0], scale: [1, 1, 1], ...t };
  g.position.set(i * q.translation[0], q.translation[1], q.translation[2]); g.rotation.set(q.rotation[0] * R, i * q.rotation[1] * R, i * q.rotation[2] * R, 'XYZ'); g.scale.set(...q.scale);
  c.position.set(-8, -8, -8); c.add(inner); g.add(c); return g;
};
function inHand(K, arm, inner, t, left) { // same chain of transforms as the game uses for an item in the hand
  const a = new K.Group(), b = new K.Group(), c = new K.Group(), d = new K.Group();
  a.rotation.x = Math.PI; b.rotation.x = -Math.PI / 2; c.rotation.y = Math.PI; d.position.set(left ? -1 : 1, 2, -10);
  arm.add(a); a.add(b); b.add(c); c.add(d); d.add(display(K, inner, t, left)); return a;
}
// flat pixel picture (rows of letters, one colour per letter) -> item with thickness, like the game shows tools in the hand
function pixelItem(K, rows, colors) {
  const at = (x, y) => (rows[y] || '')[x] || ' ', c = document.createElement('canvas'), n = c.width = c.height = rows.length, g = c.getContext('2d'), s = 16 / n, el = [];
  rows.forEach((r, y) => [...r].forEach((q, x) => {
    if (q === ' ') return; g.fillStyle = colors[q]; g.fillRect(x, y, 1, 1); const f = { uv: [x + .5, y + .5, x + .5, y + .5].map(k => k * s), texture: '#p' }, faces = { north: f, south: f };
    if (at(x - 1, y) === ' ') faces.west = f; if (at(x + 1, y) === ' ') faces.east = f; if (at(x, y - 1) === ' ') faces.up = f; if (at(x, y + 1) === ' ') faces.down = f; el.push({ from: [x * s, 16 - (y + 1) * s, 7.5], to: [(x + 1) * s, 16 - y * s, 8.5], faces });
  }));
  const t = new K.Tex(c); t.magFilter = t.minFilter = 1003; t.generateMipmaps = false; t.needsUpdate = true; return itemModel(K, { elements: el }, { p: new K.Mat({ map: t }) });
}

// the wings come straight out of the Figura avatar (model.bbmodel): one group per part, all cubes of a group in one mesh. Same names, pivots and turns as in the game. mat = material or function(group name) -> material
function avatarPart(K, bb, name, mat) {
  const el = Object.fromEntries(bb.elements.map(e => [e.uuid, e])), R = Math.PI / 180, find = l => { for (const g of l) if (g.children) { if (g.name === name) return g; const q = find(g.children); if (q) return q; } };
  const walk = (g, po) => {
    const n = new K.Group(), O = g.origin, P = [], U = []; n.name = g.name; n.position.set(O[0] - po[0], O[1] - po[1], O[2] - po[2]); n.rotation.set(...g.rotation.map(a => a * R), 'ZYX');
    n.userData = { o: O, base: n.position.toArray(), rot: g.rotation, sub: {} };
    for (const c of g.children) {
      if (c.children) { const k = walk(c, O); n.add(k); n.userData.sub[c.name] = k; continue; }
      const e = el[c], z = (e.rotation ? e.rotation[2] : 0) * R, co = Math.cos(z), si = Math.sin(z), o = e.origin;
      for (const [d, f] of Object.entries(e.faces)) {
        if (f.texture === null) continue; const q = CORNERS[d](e.from, e.to).map(p => { const x = p[0] - o[0], y = p[1] - o[1]; return [x * co - y * si + o[0] - O[0], x * si + y * co + o[1] - O[1], p[2] - O[2]]; }), t = f.uv, u = [[t[0], t[1]], [t[0], t[3]], [t[2], t[3]], [t[2], t[1]]];
        for (const i of [0, 1, 2, 0, 2, 3]) { P.push(...q[i]); U.push(u[i][0] / 64, 1 - u[i][1] / 64); }
      }
    }
    if (P.length) { const m = new K.Mesh(shape(K, P, U), typeof mat === 'function' ? mat(g.name) : mat); m.frustumCulled = false; n.add(m); n.userData.mesh = m; }
    return n;
  };
  const top = find(bb.outliner); return top ? walk(top, [0, 0, 0]) : null;
}
// the same from the bone list of a wing design (modell.json, see bau.py)
function modellTeil(K, knochen, mat) {
  const R = Math.PI / 180, l = []; let top = null;
  for (const b of knochen) {
    const n = new K.Group(), po = b.p >= 0 ? knochen[b.p].o : [0, 0, 0], P = [], U = [], N = []; n.name = b.n.split('/').pop(); if (n.name === 'fluegel') { top = n; po[0] === 0 && n.position.set(...b.o); } else n.position.set(b.o[0] - po[0], b.o[1] - po[1], b.o[2] - po[2]);
    n.rotation.set(...b.r.map(a => a * R), 'ZYX'); n.userData = { o: b.o, base: n.position.toArray(), rot: b.r, sub: {} };
    for (const q of b.q) for (const i of [0, 3, 1, 1, 3, 2]) { P.push(q[i * 3], q[i * 3 + 1], q[i * 3 + 2]); U.push(q[12 + i * 2], 1 - q[13 + i * 2]); if (q.length > 23) N.push(q[20 + i * 3], q[21 + i * 3], q[22 + i * 3]); } // gleiche Diagonale wie im Spiel
    if (P.length) { const m = new K.Mesh(shape(K, P, U, N), typeof mat === 'function' ? mat(n.name) : mat); m.frustumCulled = false; n.add(m); n.userData.mesh = m; }
    l.push(n); if (b.p >= 0) { l[b.p].add(n); l[b.p].userData.sub[n.name] = n; }
  }
  top.removeFromParent(); return top;
}
// moves the wings like the avatar script does: beat, fan of blades, chains that lag behind. hooks = [[blade, along, down], ...]
// umhang = second pose of every part for "cape on" (daten.json): [x, y, z, turn, size]. cape (0..1) blends between both poses
function crystalWings(K, bb, mat, hooks, umhang = {}) {
  const R = Math.PI / 180, own = {}, blade = n => /^k\d+$/.test(n) ? own[n] ||= mat.clone() : mat; // every blade pair has its own material, so each one can shine on its own
  const fl = bb.knochen ? modellTeil(K, bb.knochen, blade) : avatarPart(K, bb, 'fluegel', blade), stil = bb.stil || {}, S = fl.userData.sub, root = new K.Group(); root.rotation.y = Math.PI; root.position.y = -18; root.add(fl); // the avatar looks to -z and stands on y = 0, body middle = 18
  const pair = [['links', -1], ['rechts', 1]].map(([n, s]) => {
    const t = S[n], m = t.userData.o, k = []; for (let i = 1; t.userData.sub['k' + i]; i++) { const p = t.userData.sub['k' + i], q = p.userData; const c = umhang[`${n}/k${i}`] || [...q.o, q.rot[2], 1]; k.push({ p, o: q.o.map((v, j) => v - m[j]), dc: q.o.map((v, j) => c[j] - v), cz: c[3] - q.rot[2], cs: c[4] - 1, oz: q.rot[2], ry: q.rot[1], rz: q.rot[2], w: i - 1, by: q.rot[1], bz: q.rot[2] }); }
    for (const b of k) b.w /= Math.max(1, k.length - 1); // 0 = top blade, 1 = bottom blade, however many there are
    const ch = hooks.map((h, i) => { const p = S[`kette${i + 1}_${s < 0 ? 'l' : 'r'}`], g = []; let q = p.userData.sub.g1; while (q) { g.push({ p: q, x: 0, z: 0, vx: 0, vz: 0, ax: 0, az: 0 }); q = q.userData.sub['g' + (g.length + 1)]; } return { p, k: k[h[0] - 1], d: h[1] * s, h: h[2], o: p.userData.o, g, ph: (i + 1) * 1.7 + s }; });
    const c = umhang[n] || [...m, 0, 1]; return { t, s, m, dc: m.map((v, j) => c[j] - v), cs: c[4] - 1, ry: t.userData.rot[1], k, ch };
  });
  const shine = pair[0].k.map((b, i) => [own['k' + (i + 1)], b.w]).filter(m => m[0]);
  const move = (n, x, y, z) => { const b = n.userData.base; n.position.set(b[0] + x, b[1] + y, b[2] + z); }, lim = (x, a, b) => Math.max(a, Math.min(b, x));
  const now = [0, 4, .075, 0, 0, 0], old = [...now]; let clock = 0, was = 0, rest = 0;
  return {
    root, glow: 0, cape: 0, chains: on => pair.forEach(f => f.ch.forEach(c => { c.p.visible = on; })),
    // g = how strongly wings shine by themselves, ticks = running time in game ticks: every 96 ticks a band of light runs from the top blade to the bottom one. band = its strength, this.glow (0..1) = glowing while fighting
    light(g, ticks, band = 1) {
      mat.emissiveIntensity = g; const at = ticks % 96 / 24 - .3;
      for (const [m, w] of shine) { const d = Math.abs(w - at); m.emissiveIntensity = g * Math.min(4, 1 + this.glow * 1.8 + (d < .24 ? (1 - d / .24) * 1.5 * band : 0)); }
    },
    spot(out, rnd = Math.random) { // a random place on a random blade, in world coordinates (for the sparks)
      const f = pair[rnd() < .5 ? 0 : 1], voll = f.k.filter(k => k.p.userData.mesh), b = voll[rnd() * voll.length | 0].p, geo = b.userData.mesh.geometry; if (!geo.boundingBox) geo.computeBoundingBox(); const q = geo.boundingBox, l = f.s > 0 ? q.max.x : q.min.x;
      return b.localToWorld(out.set(l * (.3 + .7 * rnd()), (rnd() - .5) * 2.4, .4));
    },
    step(dt, goal, wind) { // goal = [backwards, beat, tempo, roll, fan, tilt], wind = how far the chains are blown back (degrees)
      rest += Math.min(dt, .1) * 20;
      while (rest >= 1) {
        rest--; for (let i = 0; i < 6; i++) { old[i] = now[i]; now[i] += ((goal[i] || 0) - now[i]) * .18; } was = clock; clock += now[2] * (stil.tempo ?? 1);
        for (const f of pair) for (const c of f.ch) {
          let zx = wind + Math.sin(clock * .9 + c.ph) * 3, zz = Math.sin(clock * .7 + c.ph * 2) * 2.5, px = 0, pz = 0;
          c.g.forEach((g, i) => {
            g.ax = g.x; g.az = g.z; const a = i ? .26 : .17, b = i ? .60 : .72, L = i ? 35 : 90; g.vx = (g.vx + (zx - g.x) * a) * b; g.vz = (g.vz + (zz - g.z) * a) * b; g.x = lim(g.x + g.vx, px - L, px + L); g.z = lim(g.z + g.vz, pz - L, pz + L); px = g.x; pz = g.z; zx = g.ax; zz = g.az;
          });
        }
      }
      this.pose(rest);
    },
    pose(d) {
      const l = i => old[i] + (now[i] - old[i]) * d, back = l(0), beat = l(1) * (stil.schlag ?? 1), roll = l(3), fan = l(4) + this.glow * .08, tilt = l(5) * R, t = was + (clock - was) * d, up = Math.sin(t * .5) * .5, u = this.cape, a = Math.sin(t), st = Math.sin(tilt), ct = Math.cos(tilt);
      if (S.halter) { const q = Math.max(.001, 1 - u); S.halter.visible = u < .99; S.halter.scale.set(q, q, q); } if (S.schliesse) { const q = Math.max(.001, u); S.schliesse.visible = u > .01; S.schliesse.scale.set(q, q, q); }
      for (const f of pair) {
        const gs = 1 + f.cs * u, s = f.s, wy = f.ry - s * (back + a * beat), wz = s * (roll + a * beat * .3); move(f.t, f.dc[0] * u, up + f.dc[1] * u, f.dc[2] * u); f.t.scale.set(gs, gs, gs); f.t.rotation.set(tilt, wy * R, wz * R, 'ZYX');
        for (const k of f.k) { k.rz = k.oz + k.cz * u; k.gs = 1 + k.cs * u; move(k.p, k.dc[0] * u, k.dc[1] * u, k.dc[2] * u); k.p.scale.set(k.gs, k.gs, k.gs); k.by = k.ry - s * Math.sin(t - .6 - k.w * .9) * beat * (.55 - k.w * .3); k.bz = k.rz + (k.rz + s * 20) * fan + s * Math.sin(t * .5 - k.w * 2.2) * 1.3; k.p.rotation.set(0, k.by * R, k.bz * R, 'ZYX'); }
        const sy = Math.sin(wy * R), cy = Math.cos(wy * R), sz = Math.sin(wz * R), cz = Math.cos(wz * R);
        for (const c of f.ch) {
          const by = c.k.by * R, bz = c.k.bz * R; const q = c.k.gs; let x = c.d * q * Math.cos(by), y = c.h * q, z = -c.d * q * Math.sin(by); [x, y] = [x * Math.cos(bz) - y * Math.sin(bz) + c.k.o[0] + c.k.dc[0] * u, x * Math.sin(bz) + y * Math.cos(bz) + c.k.o[1] + c.k.dc[1] * u]; z += c.k.o[2] + c.k.dc[2] * u; x *= gs; y *= gs; z *= gs;
          [y, z] = [y * ct - z * st, y * st + z * ct]; [x, z] = [x * cy + z * sy, z * cy - x * sy]; [x, y] = [x * cz - y * sz, x * sz + y * cz]; move(c.p, x + f.m[0] + f.dc[0] * u - c.o[0], y + f.m[1] + f.dc[1] * u + up - c.o[1], z + f.m[2] + f.dc[2] * u - c.o[2]);
          let px = 0, pz = 0; for (const g of c.g) { const gx = g.ax + (g.x - g.ax) * d, gz = g.az + (g.z - g.az) * d; g.p.rotation.set((px - gx) * R, 0, (gz - pz) * R, 'ZYX'); px = gx; pz = gz; }
        }
      }
    }
  };
}
// The cape as soft cloth: rows of springs, each follows the one above it (same calculation as in the mod). Picture = normal cape layout (64 x 32 or larger)
function cloth(K, mat) {
  const N = 12, S = 8, T = .45, R = Math.PI / 180, V = (N * S * 2 + N * 2 + S * 2) * 4, P = new K.Attr(new Float32Array(V * 3), 3), Q = new K.Attr(new Float32Array(V * 3), 3), U = [], I = [];
  const uv = (a, b, c, d) => U.push(a / 64, 1 - b / 32, c / 64, 1 - b / 32, c / 64, 1 - d / 32, a / 64, 1 - d / 32), v = r => 1 + r / N * 16;
  for (let r = 0; r < N; r++) for (let c = 0; c < S; c++) { uv(1 + c / S * 10, v(r), 1 + (c + 1) / S * 10, v(r + 1)); uv(22 - (c + 1) / S * 10, v(r), 22 - c / S * 10, v(r + 1)); }
  for (let r = 0; r < N; r++) { uv(0, v(r), 1, v(r + 1)); uv(11, v(r), 12, v(r + 1)); } for (let c = 0; c < S; c++) { uv(1 + c / S * 10, 0, 1 + (c + 1) / S * 10, 1); uv(11 + c / S * 10, 0, 11 + (c + 1) / S * 10, 1); }
  for (let i = 0; i < V; i += 4) I.push(i, i + 3, i + 2, i, i + 2, i + 1);
  const geo = new K.Geo(); geo.setAttribute('position', P); geo.setAttribute('normal', Q); geo.setAttribute('uv', new K.Attr(new Float32Array(U), 2)); geo.setIndex(I);
  const mesh = new K.Mesh(geo, mat), root = new K.Group(); mesh.frustumCulled = false; root.rotation.y = Math.PI; root.position.y = -18; root.add(mesh);
  const w = Array.from({ length: N }, () => ({ x: 6, v: 0 })), O = [], H = []; for (let r = 0; r <= N; r++) { O.push([]); H.push([]); for (let c = 0; c <= S; c++) { O[r].push([0, 0, 0]); H[r].push([0, 0, 0]); } } let zeit = 0, lauf = 0, wind = .1, rest = 0, o = 0;
  const vor = (g, r, c, s) => { const a = g[r][Math.max(0, c - 1)], b = g[r][Math.min(S, c + 1)], e = g[Math.max(0, r - 1)][c], d = g[Math.min(N, r + 1)][c], x = b[0] - a[0], y = b[1] - a[1], z = b[2] - a[2], X = e[0] - d[0], Y = e[1] - d[1], Z = e[2] - d[2], n = [y * Z - z * Y, z * X - x * Z, x * Y - y * X], l = s / Math.hypot(...n); return n.map(q => q * l); };
  const setz = (p, n) => { P.array.set(p, o); Q.array.set(n, o); o += 3; };
  return {
    root, // angle = how far it is blown back (degrees), air = strength of the waves, on = 0..1 rolled in / out, tight = wings are on
    step(dt, angle, air, on = 1, tight = 0) {
      rest += Math.min(dt, .1); const h = 1 / 120; while (rest >= h) {
        rest -= h; zeit += h; wind += (air - wind) * h * 5; lauf += h * (1.7 + wind * 6);
        for (let i = 0; i < N; i++) { const t = i / (N - 1), m = 1.2 + 13 * wind, W = 6.2832 * (i ? 4.6 : 2.4), D = i ? .62 : .75, q = w[i], ziel = i ? w[i - 1].x * (.992 - .012 * (1 - wind)) + Math.sin(lauf - t * 5.2) * m * t - Math.sin(lauf - (t - 1 / (N - 1)) * 5.2) * m * (t - 1 / (N - 1)) + .15 : angle + Math.sin(zeit * 1.2) * 1.2; q.v += (W * W * (Math.max(1.5, ziel) - q.x) - 2 * D * W * q.v) * h; q.x += q.v * h; }
      }
      root.visible = on > .01; if (!root.visible) return; const L = 16 * on / N; let y = 24, t = 2.05;
      for (let r = 0; r <= N; r++) {
        let a = Math.max(0, w[Math.min(r, N - 1)].x); if (r < 4) a *= 1 - tight * (.55 - .14 * r); const C = Math.cos(a * R), Z = Math.sin(a * R), k = r / N;
        for (let c = 0; c <= S; c++) { const u = c / S - .5, b = Math.sin(u * 7.5 + zeit * 2.1 + k * 2) * (.1 + .42 * wind) * k - u * u * 2.2 * k * (.5 + wind), x = u * 10 * (1 + .24 * k * k); O[r][c] = [x, y + Z * (b + T), t + C * (b + T) + T * .2]; H[r][c] = [x, y + Z * b, t + C * b]; } y -= L * C; t += L * Z;
      }
      o = 0; const eck = (g, r, c, s) => setz(g[r][c], vor(g, r, c, s));
      for (let r = 0; r < N; r++) for (let c = 0; c < S; c++) { eck(O, r, c, 1); eck(O, r, c + 1, 1); eck(O, r + 1, c + 1, 1); eck(O, r + 1, c, 1); eck(H, r, c + 1, -1); eck(H, r, c, -1); eck(H, r + 1, c, -1); eck(H, r + 1, c + 1, -1); }
      for (let r = 0; r < N; r++) { for (const p of [H[r][0], O[r][0], O[r + 1][0], H[r + 1][0]]) setz(p, [-1, 0, 0]); for (const p of [O[r][S], H[r][S], H[r + 1][S], O[r + 1][S]]) setz(p, [1, 0, 0]); }
      for (let c = 0; c < S; c++) { for (const p of [H[0][c], H[0][c + 1], O[0][c + 1], O[0][c]]) setz(p, [0, 1, 0]); for (const p of [O[N][c], O[N][c + 1], H[N][c + 1], H[N][c]]) setz(p, [0, -1, 0]); }
      P.needsUpdate = Q.needsUpdate = true;
    }
  };
}
// eyes of the avatar: the irises always glimmer a little and glow while fighting, together with a soft light around them. null when the avatar has none
function glowEyes(K, bb, map) {
  const m = {}, part = avatarPart(K, bb, 'augen', n => m[n] = new K.Mat({ map, color: 0, emissive: 0xffffff, emissiveMap: map, transparent: true, depthWrite: false, opacity: 0 })); if (!part) return null;
  const root = new K.Group(); root.rotation.y = Math.PI; root.position.y = -24; part.position.set(...part.userData.o); root.add(part); // belongs into the head, its joint is at 24
  return { root, light(on, glow) { root.visible = on > 0; if (m.kern) m.kern.opacity = Math.min(1, .3 + glow * .7); if (m.schein) { m.schein.opacity = Math.min(1, glow); m.schein.visible = glow > .02; } } };
}
// a handful of small violet crystal sparks in one mesh. add(place) lets one fly, step(dt, camera) moves them and turns them to the camera
function sparks(K, max = 16) {
  const S = ['   a   ', '   b   ', '  bcb  ', 'abcdcba', '  bcb  ', '   b   ', '   a   '], c = document.createElement('canvas'); c.width = c.height = 7; const g = c.getContext('2d');
  const male = f => { const n = parseInt(f.slice(1), 16), ton = (dunkel, weiss) => `rgb(${[n >> 16, n >> 8 & 255, n & 255].map(v => Math.round(v * dunkel * (1 - weiss) + 255 * weiss)).join()})`, C = { a: ton(.75, 0), b: ton(1, 0), c: ton(1, .55), d: '#fff' }; S.forEach((r, y) => [...r].forEach((q, x) => { if (q !== ' ') { g.fillStyle = C[q]; g.fillRect(x, y, 1, 1); } })); }; male('#b283ff');
  const map = new K.Tex(c); map.magFilter = map.minFilter = 1003; map.generateMipmaps = false; map.needsUpdate = true;
  const P = new K.Attr(new Float32Array(max * 12), 3), geo = new K.Geo(), U = [], I = [], N = [], all = []; for (let i = 0; i < max; i++) { U.push(0, 1, 0, 0, 1, 0, 1, 1); I.push(i * 4, i * 4 + 1, i * 4 + 2, i * 4, i * 4 + 2, i * 4 + 3); for (let k = 0; k < 4; k++) N.push(0, 0, 1); all.push({ on: false, p: [0, 0, 0], v: [0, 0, 0], t: 0, life: 1, s: 1 }); }
  geo.setAttribute('position', P); geo.setAttribute('uv', new K.Attr(new Float32Array(U), 2)); geo.setAttribute('normal', new K.Attr(new Float32Array(N), 3)); geo.setIndex(I);
  const mesh = new K.Mesh(geo, new K.Mat({ map, color: 0, emissive: 0xffffff, emissiveMap: map, alphaTest: .5, side: 2 })); mesh.frustumCulled = false; let busy = true;
  return {
    mesh, farbe(f) { if (/^#[0-9a-f]{6}$/i.test(f || '')) { male(f); map.needsUpdate = true; } }, // jede Flügelart hat ihre eigenen Funken
    add(p, size = 1) { const q = all.find(q => !q.on); if (!q) return; const r = () => Math.random() - .5; q.on = true; q.t = 0; q.life = 1.1 + Math.random() * .6; q.s = size * (.55 + Math.random() * .4); q.p = [p.x, p.y, p.z]; q.v = [r() * 1.6, -1.6 + r(), r() * 1.6]; busy = true; },
    step(dt, cam) {
      if (!busy) return; busy = false; const e = cam.matrixWorld.elements; let o = 0;
      for (const q of all) {
        let s = 0; if (q.on) { q.t += dt; if (q.t > q.life) q.on = false; else { busy = true; const k = q.t / q.life; s = q.s * Math.min(1, k * 7) * (1 - k * k); for (let i = 0; i < 3; i++) q.p[i] += q.v[i] * dt; } }
        for (const [a, b] of [[-s, s], [-s, -s], [s, -s], [s, s]]) for (let i = 0; i < 3; i++) P.array[o++] = q.p[i] + e[i] * a + e[4 + i] * b;
      }
      P.needsUpdate = true; mesh.visible = busy;
    }
  };
}

export { makeKit, loadPic, loadTex, pixels, softTex, filmTex, itemModel, reach, inHand, avatarPart, crystalWings, cloth, glowEyes, sparks };
