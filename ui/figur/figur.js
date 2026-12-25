// Die lebende Figur: zeigt genau das, was in den Schaltern steht. Außerhalb der Startseite steht sie still und kostet nichts.
import { makeKit, loadPic, loadTex, pixels, softTex, filmTex, itemModel, inHand, crystalWings, cloth, glowEyes, sparks } from './scene.js';
const PI = Math.PI, ruhig = matchMedia('(prefers-reduced-motion: reduce)');
const ZIEL = { steh: [[0, 3, .06, 0, 0], 0, 6, .1], lauf: [[5, 4, .09, 0, -.05], 14, 27, .3], hit: [[2, 5, .1, 0, 0], 4, 9, .16], gleit: [[-12, 4, .08, -4, .1, 48], 0, 4, .34] };

// Farbton drehen (Grad) und Sättigung ändern; nur Lila-Töne, Chrom und Haut bleiben
export function drehe(von, nach, grad, satt, tiefe = 1) {
  for (let i = 0; i < von.length; i += 4) {
    const r = von[i] / 255, g = von[i + 1] / 255, b = von[i + 2] / 255, hi = Math.max(r, g, b), lo = Math.min(r, g, b), c = hi - lo; nach[i + 3] = von[i + 3];
    let h = !c ? 0 : hi === r ? ((g - b) / c + 6) % 6 : hi === g ? (b - r) / c + 2 : (r - g) / c + 4; h *= 60;
    if (h < 225 || h > 325 || !c) { nach[i] = von[i]; nach[i + 1] = von[i + 1]; nach[i + 2] = von[i + 2]; continue; }
    const l0 = (hi + lo) / 2, l = tiefe === 1 ? l0 : Math.pow(l0, tiefe), sa = Math.min(1, c / (1 - Math.abs(2 * l0 - 1) + 1e-6) * satt), C = (1 - Math.abs(2 * l - 1)) * sa, q = ((h + grad) % 360 + 360) % 360 / 60, x = C * (1 - Math.abs(q % 2 - 1)), m = l - C / 2;
    const [R, G, B] = q < 1 ? [C, x, 0] : q < 2 ? [x, C, 0] : q < 3 ? [0, C, x] : q < 4 ? [0, x, C] : q < 5 ? [x, 0, C] : [C, 0, x];
    nach[i] = Math.round((R + m) * 255); nach[i + 1] = Math.round((G + m) * 255); nach[i + 2] = Math.round((B + m) * 255);
  }
}
export async function baueFigur(canvas) {
  const D = await (await fetch('/figur/daten.json')).json(), S = window.skinview3d, pic = k => D.pool[k];
  const v = new S.SkinViewer({ canvas, width: 600, height: 700, enableControls: true }); v.renderPaused = true; v.pixelRatio = Math.min(devicePixelRatio, 2);
  if (v.composer?.renderTarget1) v.composer.renderTarget1.samples = v.composer.renderTarget2.samples = 4; v.background = null; v.controls.enablePan = false; v.controls.minDistance = 40; v.controls.maxDistance = 130; v.fov = 38;
  await v.loadSkin(pic(D.skins['Sharpness_Skin_breit.png']), { model: 'default' });
  const K = makeKit(v), P = v.playerObject, T = {}, filme = [], bunt = [], licht = v.cameraLight;
  licht.decay = licht.distance = 0; licht.position.set(-4500, 7500, 8000); licht.intensity = .5 * PI; v.globalLight.intensity = .78 * PI; v.globalLight.color.set(0xfff0fa);
  await Promise.all(Object.entries(D.tex).map(async ([k, q]) => { const t = filmTex(K, await loadPic(pic(q.k)), q.a); t.film.at(0); bunt.push(t); if (q.a) filme.push(t.film); const gross = t.tex.image.width >= 128; if (gross) { t.tex.magFilter = 1006; t.tex.minFilter = 1008; t.tex.generateMipmaps = true; t.tex.anisotropy = 8; } T[k] = new K.Mat({ map: t.tex, side: 2, alphaTest: gross ? .35 : .5, alphaToCoverage: gross }); })); // große Bilder (Schild, Totem) werden geglättet
  const put = m => itemModel(K, m, Object.fromEntries(Object.entries(m.textures).map(([k, t]) => [k, T[t.replace('minecraft:', '')]])));
  const schild = inHand(K, P.skin.leftArm, put(D.shield), D.shield.display.thirdperson_lefthand, true);
  const totem = inHand(K, P.skin.rightArm, put(D.totem), { rotation: [0, 180, 0], translation: [0, 3.5, 1.5], scale: [.45, .45, .45] });
  const tex = n => D.bb.textures.find(t => t.name === n + '.png'), capeBild = pixels(await loadPic(pic(D.capeSheet)));
  const glatt = i => { const t = softTex(K, i); t.magFilter = 1006; t.minFilter = 1008; t.generateMipmaps = true; t.anisotropy = 8; return t; }; // Flügel: weich vergrößert und verkleinert, damit nichts flimmert
  const tuchTex = i => i.width >= 512 ? glatt(i) : softTex(K, i), mc = tuchTex(capeBild); // Capes aus echtem Stoff weich, kleine Pixel-Capes bleiben knackig
  const glanz = (map, o) => new K.Mat({ map, emissive: 0xffffff, emissiveMap: map, emissiveIntensity: 0, ...o });
  const leer = { root: new K.Group(), step() {}, light() {}, chains() {}, spot: o => o }; let fl = leer, stilNr = 0; const stile = new Map();
  const cm = glanz(mc, { alphaTest: .1, side: 0 }), tuch = cloth(K, cm); P.backEquipment = null; P.skin.body.add(tuch.root); let capeNr = 0, skinNr = 0, eigenSkin = null, umhang = 1;
  const augen = glowEyes(K, D.bb, await loadTex(K, tex('auge_neu').source)); if (augen) P.skin.head.add(augen.root);
  const funken = sparks(K); v.scene.add(funken.mesh);

  // dreht den Farbton in der Karte selbst, genau wie der Launcher es für das Spiel macht (farbe.go)
  const originale = new Map(); const merk = t => { if (t?.image?.data && !originale.has(t)) originale.set(t, new Uint8Array(t.image.data)); };
  merk(cm.map);
  let farbe = [0, 1, 1];
  const ladeSkin = async () => { if (eigenSkin) return; const nr = ++skinNr; // der Skin wird auch umgefärbt, passend zur Datei auf der Skin-Seite
    const n = skin || 'Sharpness_Skin_breit.png', i = await loadPic(pic(D.skins[n])), c = document.createElement('canvas'); c.width = i.width; c.height = i.height; const g = c.getContext('2d'); g.drawImage(i, 0, 0);
    if (farbe[0] || farbe[1] !== 1) { const d = g.getImageData(0, 0, c.width, c.height); drehe(new Uint8Array(d.data), d.data, ...farbe); g.putImageData(d, 0, 0); } if (nr === skinNr) v.loadSkin(c, { model: /schmal/.test(n) ? 'slim' : 'default' }); };
  const faerbe = (...f) => { farbe = f; ladeSkin(); for (const t of bunt) t.faerbe((a, b) => drehe(a, b, ...f)); for (const [t, roh] of originale) { drehe(roh, t.image.data, ...f); t.needsUpdate = true; } };
  let an = {}, art = 'steh', skin = '', los = false, zuletzt = 0, ticks = 0, glut = 0, naechster = .8, bisHit = 0, breite = 0, klapp = 1, rang = 1;
  v.camera.position.set(-26, 7, 92); v.controls.target.set(0, 3, 0); v.controls.update();
  const bewege = m => { art = m; const A = { lauf: S.WalkingAnimation, gleit: S.FlyingAnimation, hit: S.HitAnimation, steh: S.IdleAnimation }[m], a = new A(); a.speed = { lauf: .7, gleit: 1.4, hit: .8, steh: .7 }[m];
    a.addAnimation(p => { const l = p.skin.leftArm.rotation, q = p.skin.rightArm.rotation; if (m === 'steh' || m === 'hit') l.x = an.schild ? -.3 : 0; if (m === 'steh') q.x = an.totem ? -.6 : 0; }); P.resetJoints(); v.animation = a; };
  bewege('steh');
  const mal = jetzt => {
    if (!los) return; requestAnimationFrame(mal); const dt = Math.min(.1, (jetzt - zuletzt) / 1000); if (dt < .012) return; zuletzt = jetzt; ticks += dt * 20;
    if (bisHit && jetzt > bisHit) { bisHit = 0; bewege('steh'); }
    klapp += ((an.fluegel ? 1 : 0) - klapp) * Math.min(1, dt * 7); fl.root.visible = klapp > .03; const k = Math.max(.001, klapp) * (an.groesse || 1); fl.root.scale.set(k, k, k); fl.root.position.y = -18 * k;
    P.backEquipment = null; umhang += ((an.cape ? 1 : 0) - umhang) * Math.min(1, dt * 7); if (Math.abs(umhang - (an.cape ? 1 : 0)) < .002) umhang = an.cape ? 1 : 0; fl.cape = umhang; fl.chains(!!an.ketten); schild.visible = !!an.schild; totem.visible = !!an.totem;
    glut += ((art === 'hit' ? 1 : 0) - glut) * dt * 3; const [z, w, cw, cl] = ZIEL[art], b = ruhig.matches ? 0 : an.bewegung ?? 1; fl.glow = glut; fl.step(dt, [z[0], z[1] * b, z[2], z[3], z[4] + (1 - klapp) * -.5, z[5] || 0], w * (an.schwung ?? 1));
    tuch.step(dt, cw * (.6 + .4 * b), cl * b, umhang, klapp);
    fl.light(an.leuchten ? (.2 + rang * .05) * (fl.staerke || 1) * (fl.ruhe?.licht === 'flacker' ? .8 + .2 * Math.sin(ticks * .9) * Math.sin(ticks * .37) : fl.ruhe?.licht === 'puls' ? .75 + .25 * Math.sin(ticks * .12) : 1) : 0, ticks, ruhig.matches ? 0 : .8 + rang * .25); cm.emissiveIntensity = an.leuchten ? .12 : 0; augen?.light(an.augen ? 1 : 0, glut);
    if (an.funken && fl.root.visible && !ruhig.matches && (naechster -= dt) < 0) { naechster = (1.6 - rang * .22) * (.6 + Math.random()); fl.root.updateWorldMatrix(true, true); funken.add(fl.spot(new K.Vec())); }
    funken.step(dt, v.camera); if (!ruhig.matches) for (const f of filme) f.at(ticks + f.wait);
    if (v.animation) v.animation.update(P, dt); v.controls.update(); v.render(); // eigener Takt, damit nichts doppelt gemalt wird
  };
  const passe = () => { const r = canvas.parentElement?.getBoundingClientRect(); if (!r?.width) return; breite = r.width; v.setSize(r.width, r.height); v.camera.fov = Math.max(34, Math.min(62, 34 * Math.max(1, 1.02 * r.height / r.width))); v.camera.updateProjectionMatrix(); };
  const seh = new ResizeObserver(passe);
  return {
    zieh(neu) { an = { ...an, ...neu }; if (neu.skin && neu.skin !== skin) { skin = neu.skin; ladeSkin(); } if (neu.rang) rang = neu.rang; if (neu.farbe) faerbe(...neu.farbe); },
    bewege(m) { bisHit = m === 'hit' ? performance.now() + 2600 : 0; bewege(m); }, get art() { return art; },
    // anderes Flügel-Design: Ordner mit modell.json, klingen und klingen_licht; '' oder 'kristall' = das eingebaute, das sich umfärben lässt
    async fluegel(id, ordner = '/fluegel/' + id, art = 'webp') {
      const nr = ++stilNr; id ||= 'kristall';
      try {
        if (!stile.has(id)) {
          const [m, k, l] = await Promise.all([fetch(ordner + '/modell.json').then(r => { if (!r.ok) throw 0; return r.json(); }), loadPic(`${ordner}/klingen.${art}`), loadPic(`${ordner}/klingen_licht.${art}`)]);
          const map = glatt(pixels(k)), le = pixels(l); for (let i = 0; i < le.data.length; i += 4) for (let j = 0; j < 3; j++) le.data[i + j] = le.data[i + j] * le.data[i + 3] / 255; // Leuchtkarte: Farbe mal Stärke
          const c = {}; for (const b of m.knochen) if (b.c) c[b.n.replace('Body/fluegel/', '')] = b.c; const emissiveMap = glatt(le); if (id === 'kristall') for (const t of [map, emissiveMap]) { merk(t); drehe(originale.get(t), t.image.data, ...farbe); } // nur Kristall nimmt jede Farbe an
          stile.set(id, crystalWings(K, m, new K.Mat({ map, emissive: 0xffffff, emissiveMap, emissiveIntensity: 0, side: 0, ...(m.stil?.neu ? {} : { alphaTest: .35, alphaToCoverage: true }) }), m.haken || [], c)); stile.get(id).staerke = m.stil?.leuchten ?? 3; stile.get(id).ruhe = m.stil || {};
        }
        if (nr !== stilNr) return false; const neu = stile.get(id); if (neu !== fl) { P.skin.body.remove(fl.root); fl = neu; fl.cape = umhang; funken.farbe(fl.ruhe?.funken); P.skin.body.add(fl.root); klapp = Math.min(klapp, .35); } return true;
      } catch { return false; }
    },
    // anderes Cape: Bild im normalen Cape-Format (64 x 32 oder größer), auch als canvas; null = wieder das eigene. Meldet true, wenn es passt
    async cape(bild, faerbt = false) {
      const nr = ++capeNr; if (!bild) { cm.map = cm.emissiveMap = mc; cm.needsUpdate = true; return true; }
      try {
        const i = typeof bild === 'string' ? await loadPic(bild) : bild; if (nr !== capeNr) return false; if (!i.width || i.width !== i.height * 2 || i.width % 64) return false;
        const t = tuchTex(pixels(i)), alt = cm.map; if (faerbt) { merk(t); drehe(originale.get(t), t.image.data, ...farbe); } cm.map = cm.emissiveMap = t; cm.needsUpdate = true; if (alt !== mc) { originale.delete(alt); alt.dispose(); } return true; // violette Capes nehmen die Farbe an, die anderen haben ihre eigene
      } catch { return false; }
    },
    // beliebiger Skin (Adresse, Bild oder canvas), schmal = dünne Arme; null = wieder der Skin aus zieh()
    async skinBild(bild, schmal) {
      if (!bild) { eigenSkin = null; await ladeSkin(); return true; } const nr = ++skinNr;
      try { const i = typeof bild === 'string' ? await loadPic(bild) : bild; if (nr !== skinNr) return false; if (i.width < 64 || i.width !== i.height && i.width !== i.height * 2) return false; eigenSkin = i; v.loadSkin(i, { model: schmal ? 'slim' : 'default' }); return true; } catch { return false; }
    },
    koerper(an) { for (const t of [P.skin.head, P.skin.body, P.skin.leftArm, P.skin.rightArm, P.skin.leftLeg, P.skin.rightLeg]) for (const l of [t.innerLayer, t.outerLayer]) l.visible = an; }, // aus = nur Flügel und Cape, für Vorschaubilder
    blick(x, y, z) { v.camera.position.set(x, y, z); v.controls.update(); },
    dreh(hinten) { const p = v.camera.position, d = 96; p.set(hinten ? 24 : -26, 7, hinten ? -d * .95 : d * .95); v.controls.update(); },
    start() { seh.disconnect(); if (canvas.parentElement) seh.observe(canvas.parentElement); passe(); if (los) return; los = true; zuletzt = performance.now(); requestAnimationFrame(mal); },
    stopp() { los = false; seh.disconnect(); }
  };
}
