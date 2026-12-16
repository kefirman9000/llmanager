"use strict";
// ===== Sound board (Chat page): grunts, laughs, yells, moans… for games and videos =====
// Sounds come from a built-in voice synthesizer (instant, works offline, no voice needed)
// or from a Mynah / Windows voice saying the sound. Then effects (pitch, gravel, robot,
// echo, reverb…) are applied. Takes can be saved as WAV files or as whole sound packs.
// The same effects can be put on a character's voice in chat, and replies can use
// [grunt] [yell] [scream]… tags that the board plays (Chat options → Game sounds).

const SFX = (() => {
  const SR = 44100;
  let actx = null;
  function audioCtx() {
    if (!actx) actx = new AudioContext();
    if (actx.state === "suspended") actx.resume().catch(() => {});
    return actx;
  }
  const clamp = (x, a, b) => Math.max(a, Math.min(b, x));
  function rng(seed) {
    let a = seed >>> 0 || 1;
    return () => { a = (a + 0x6d2b79f5) | 0; let t = Math.imul(a ^ (a >>> 15), 1 | a); t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t; return ((t ^ (t >>> 14)) >>> 0) / 4294967296; };
  }

  // ---------- the sounds ----------
  const SOUNDS = [
    ["grunt", "Grunt", "😤", "Action"], ["effort", "Strain", "🏋️", "Action"], ["hup", "Jump", "🦘", "Action"], ["hurt", "Hurt", "🤕", "Action"], ["death", "Death", "💀", "Action"],
    ["yell", "Yell", "📢", "Yells"], ["battle", "Battle cry", "⚔️", "Yells"], ["scream", "Scream", "😱", "Yells"], ["roar", "Roar", "🦁", "Yells"], ["growl", "Growl", "🐺", "Yells"],
    ["laugh", "Laugh", "😄", "Laughs"], ["evil", "Evil laugh", "😈", "Laughs"], ["chuckle", "Chuckle", "🙂", "Laughs"], ["giggle", "Giggle", "🤭", "Laughs"],
    ["groan", "Groan", "😩", "Moans & breaths"], ["moan", "Moan", "😫", "Moans & breaths"], ["sigh", "Sigh", "😮‍💨", "Moans & breaths"], ["gasp", "Gasp", "😮", "Moans & breaths"],
    ["pant", "Pant", "🥵", "Moans & breaths"], ["cough", "Cough", "😷", "Moans & breaths"], ["sneeze", "Sneeze", "🤧", "Moans & breaths"], ["sniff", "Sniff", "👃", "Moans & breaths"],
    ["throat", "Clear throat", "🗣", "Moans & breaths"], ["hmm", "Hmm", "🤔", "Moans & breaths"], ["hmph", "Hmph", "😒", "Moans & breaths"], ["shush", "Shush", "🤫", "Moans & breaths"],
    ["sob", "Sob", "😭", "Sad"], ["whimper", "Whimper", "🥺", "Sad"],
  ].map(([id, label, emoji, group]) => ({ id, label, emoji, group }));
  const KEYS = "1234567890qwertyuiopasdfghjklzxcvbnm";
  SOUNDS.forEach((s, i) => (s.key = KEYS[i] || ""));
  const byId = Object.fromEntries(SOUNDS.map((s) => [s.id, s]));
  // Chat tags -> sounds. The first nine are Mynah Chatterbox Turbo's own tags.
  const TAGS = {
    laugh: "laugh", chuckle: "chuckle", sigh: "sigh", gasp: "gasp", cough: "cough", groan: "groan", sniff: "sniff", shush: "shush", "clear throat": "throat",
    grunt: "grunt", effort: "effort", hurt: "hurt", yell: "yell", "battle cry": "battle", scream: "scream", growl: "growl", roar: "roar", moan: "moan",
    pant: "pant", sob: "sob", whimper: "whimper", giggle: "giggle", "evil laugh": "evil", hmph: "hmph", sneeze: "sneeze",
  };
  const TURBO = { laugh: "laugh", chuckle: "chuckle", sigh: "sigh", gasp: "gasp", cough: "cough", groan: "groan", sniff: "sniff", shush: "shush", throat: "clear throat" };
  // What a speaking voice says for each sound.
  const SAY = {
    grunt: ["Hngh!", "Hmph!", "Uhh!"], effort: ["Hnnnnngh!", "Hrrrrnngh!"], hup: ["Hup!", "Hah!"], hurt: ["Agh!", "Ow!", "Ugh!"], death: ["Aaaarrgh…", "Nooooo…"],
    yell: ["Hey!", "Aaah!"], battle: ["Raaaaaaah!", "Aaaaaargh!"], scream: ["Aaaaaaaaah!"], roar: ["Rraaaaaawr!"], growl: ["Grrrrrrr…"],
    laugh: ["Ha ha ha ha!", "Hahaha!"], evil: ["Mwahahaha!", "Mwa ha ha ha haaa!"], chuckle: ["Heh heh.", "Heh."], giggle: ["Hee hee hee!", "Tee hee!"],
    groan: ["Uhhhhh…", "Ughhhh…"], moan: ["Mmmmhhh…", "Ohhhh…"], sigh: ["Haaah…", "Hhhh…"], gasp: ["Hah!", "Huh!"], pant: ["Hah… hah… hah…"],
    cough: ["Cough cough!"], sneeze: ["Ah… ah… achoo!"], sniff: ["Sniff."], throat: ["Ahem."], hmm: ["Hmmmm…"], hmph: ["Hmph."], shush: ["Shhhhh!"],
    sob: ["Huh… huh… ohhh…"], whimper: ["Mmmnnh… nnh…"],
  };

  // ---------- built-in voice synthesizer ----------
  // A glottal pulse (with jitter, shimmer and period doubling for roughness) plus
  // breath noise, through four formant resonators that move between vowels.
  const VOW = {
    a: [[730, 1090, 2440, 3400], [1, 0.55, 0.3, 0.18]], ae: [[660, 1720, 2410, 3300], [1, 0.5, 0.3, 0.18]],
    e: [[530, 1840, 2480, 3500], [1, 0.45, 0.3, 0.18]], i: [[290, 2290, 3010, 3600], [1, 0.3, 0.25, 0.15]],
    o: [[570, 840, 2410, 3300], [1, 0.6, 0.2, 0.12]], u: [[310, 870, 2240, 3300], [1, 0.45, 0.15, 0.1]],
    uh: [[640, 1190, 2390, 3400], [1, 0.5, 0.28, 0.16]], er: [[490, 1350, 1690, 3300], [1, 0.5, 0.35, 0.15]],
    m: [[280, 1300, 2300, 3300], [1, 0.12, 0.06, 0.04]], sh: [[2400, 3300, 4500, 6000], [0.4, 1, 0.8, 0.5]],
  };
  const BW = [90, 110, 160, 220];
  function val(p, t) {
    if (typeof p !== "object") return p;
    if (t <= p[0][0]) return p[0][1];
    for (let k = 1; k < p.length; k++) if (t <= p[k][0]) { const [t0, v0] = p[k - 1], [t1, v1] = p[k]; return v0 + (v1 - v0) * ((t - t0) / (t1 - t0 || 1)); }
    return p[p.length - 1][1];
  }
  function vowelAt(v, t) {
    if (typeof v === "string") return VOW[v] || VOW.uh;
    let k = 1;
    while (k < v.length - 1 && t > v[k][0]) k++;
    const [t0, a] = v[k - 1], [t1, b] = v[k];
    const x = clamp((t - t0) / (t1 - t0 || 1), 0, 1), A = VOW[a] || VOW.uh, B = VOW[b] || VOW.uh;
    return [A[0].map((f, i) => f + (B[0][i] - f) * x), A[1].map((g, i) => g + (B[1][i] - g) * x)];
  }
  function rosen(p) { return p < 0.4 ? 0.5 * (1 - Math.cos((Math.PI * p) / 0.4)) : p < 0.56 ? Math.cos((Math.PI / 2) * ((p - 0.4) / 0.16)) : 0; }
  function synth(segs, v, seed) {
    const r = rng(seed);
    const total = segs.reduce((s, g) => s + g.dur + (g.gap || 0), 0) + 0.12;
    const out = new Float32Array(Math.ceil(total * SR));
    const res = [0, 1, 2, 3].map(() => ({ y1: 0, y2: 0, a0: 0, b1: 0, b2: 0, g: 0 }));
    let phase = 0, prevG = 0, per = 0, jit = 1, shim = 1, idx = 0;
    const filt = (x) => {
      let y = 0;
      for (const q of res) { const o = q.a0 * x + q.b1 * q.y1 + q.b2 * q.y2; q.y2 = q.y1; q.y1 = o; y += o * q.g; }
      return y;
    };
    for (const g of segs) {
      const len = Math.max(1, Math.round(g.dur * SR));
      const att = g.att ?? 0.02, rel = g.rel ?? 0.08;
      for (let i = 0; i < len; i++, idx++) {
        const t = i / len, ts = i / SR;
        if ((i & 31) === 0) {
          const [fs, gs] = vowelAt(g.vowel || "uh", t);
          for (let k = 0; k < 4; k++) {
            const f = Math.min(fs[k] * v.size, SR * 0.45), bw = BW[k] * (1 + v.breath * 0.6) * (g.vowel === "sh" ? 3 : 1);
            const rr = Math.exp((-Math.PI * bw) / SR), q = res[k];
            q.b1 = 2 * rr * Math.cos((2 * Math.PI * f) / SR); q.b2 = -rr * rr; q.a0 = 1 - rr; q.g = gs[k];
          }
        }
        let f0 = v.pitch * val(g.f0 ?? 1, t);
        if (g.vib) f0 *= Math.pow(2, (g.vib.depth / 12) * Math.sin(2 * Math.PI * g.vib.rate * ts));
        const rough = clamp(val(g.rough ?? 0, t) + v.rough, 0, 1);
        f0 = clamp(f0 * jit, 30, 1400);
        phase += f0 / SR;
        if (phase >= 1) {
          phase -= 1; per++;
          jit = 1 + (r() - 0.5) * (0.02 + rough * 0.14);
          shim = 1 - r() * (0.08 + rough * 0.45);
          if (rough > 0.3 && per % 2) shim *= 1 - (rough - 0.3) * 1.1;   // period doubling: a growl
        }
        const gl = rosen(phase), dg = ((gl - prevG) * SR) / f0 / 10;
        prevG = gl;
        const voiced = val(g.voiced ?? 1, t);
        const noise = val(g.noise ?? 0.1, t) + v.breath * 0.35 * voiced;
        const nz = r() * 2 - 1, mod = voiced > 0.3 ? 0.55 + 0.45 * gl : 1;
        let e = Math.min(1, ts / att) * Math.min(1, (g.dur - ts) / rel);
        e = e <= 0 ? 0 : e * e * (3 - 2 * e);
        let amp = val(g.amp ?? 1, t) * e;
        if (g.trem) amp *= 1 - g.trem.depth * 0.5 * (1 + Math.sin(2 * Math.PI * g.trem.rate * ts));
        out[idx] = filt((voiced * dg * shim + noise * nz * 0.35 * mod) * amp);
      }
      const gap = Math.round((g.gap || 0) * SR);
      for (let i = 0; i < gap && idx < out.length; i++, idx++) out[idx] = filt(0);   // let the resonators ring out
    }
    for (; idx < out.length; idx++) out[idx] = filt(0);
    // Take out the low rumble, then fit the level.
    let px = 0, py = 0;
    const c = 1 - (2 * Math.PI * 50) / SR;
    for (let i = 0; i < out.length; i++) { const y = out[i] - px + c * py; px = out[i]; out[i] = py = y; }
    return normalize(out, 0.9);
  }
  // A segment: dur in seconds, plus how pitch (× the voice's), vowel, voicing, noise… move over it.
  const S = (dur, o = {}) => ({ dur, ...o });
  const pick = (r, a) => a[Math.floor(r() * a.length) % a.length];
  // Each recipe: (intensity 0..1, length ×, random) -> segments.
  const RECIPES = {
    grunt: (I, L, r) => [S((0.16 + 0.12 * I) * L * (0.9 + 0.2 * r()), { f0: [[0, 1 + 0.15 * I], [1, 0.75]], vowel: pick(r, ["uh", "o", "uh"]), voiced: [[0, 0], [0.12, 1]], noise: [[0, 0.6], [0.2, 0.12 + 0.1 * I]], rough: 0.3 + 0.4 * I, att: 0.015, rel: 0.1 })],
    effort: (I, L) => [
      S((0.45 + 0.35 * I) * L, { f0: [[0, 0.95], [0.7, 1.1 + 0.2 * I], [1, 0.9]], vowel: [[0, "m"], [0.72, "m"], [0.85, "uh"], [1, "uh"]], noise: [[0, 0.1], [0.8, 0.15], [1, 0.35]], rough: 0.4 + 0.4 * I, vib: { rate: 7, depth: 0.6 }, amp: [[0, 0.4], [0.75, 1], [1, 0.8]], att: 0.05, rel: 0.08 }),
      S(0.18 * L, { voiced: 0.2, noise: 0.8, vowel: "a", amp: 0.5, att: 0.01, rel: 0.12 })],
    hup: (I, L) => [S(0.16 * L, { f0: [[0, 1.1], [1, 1.35 + 0.2 * I]], voiced: [[0, 0], [0.25, 1]], noise: [[0, 0.8], [0.3, 0.1]], rough: 0.15, att: 0.01, rel: 0.06 })],
    hurt: (I, L, r) => [S((0.22 + 0.15 * I) * L, { f0: [[0, 1.5 + 0.6 * I], [0.3, 1.35 + 0.5 * I], [1, 1]], vowel: [[0, pick(r, ["a", "ae"])], [1, "uh"]], voiced: [[0, 0.3], [0.08, 1]], noise: [[0, 0.7], [0.15, 0.2]], rough: 0.35 + 0.3 * I, att: 0.005, rel: 0.12 })],
    death: (I, L) => [
      S((0.9 + 0.6 * I) * L, { f0: [[0, 1.6 + 0.4 * I], [0.25, 1.4 + 0.3 * I], [1, 0.6]], vowel: [[0, "a"], [0.5, "uh"], [1, "o"]], voiced: [[0, 0.5], [0.05, 1], [0.8, 0.7], [1, 0.2]], noise: [[0, 0.4], [0.5, 0.25], [1, 0.6]], rough: [[0, 0.3], [1, 0.8]], vib: { rate: 5, depth: 0.4 }, amp: [[0, 1], [0.6, 0.8], [1, 0.25]], att: 0.01, rel: 0.35 }),
      S(0.35 * L, { voiced: 0, noise: 0.5, vowel: "uh", amp: 0.22, att: 0.05, rel: 0.25 })],
    yell: (I, L, r) => [S((0.4 + 0.3 * I) * L, { f0: [[0, 1.7 + 0.5 * I], [0.2, 1.95 + 0.6 * I], [1, 1.6 + 0.4 * I]], vowel: [[0, pick(r, ["a", "e", "ae"])], [1, "a"]], noise: 0.2, rough: 0.25 + 0.3 * I, vib: { rate: 6, depth: 0.25 }, att: 0.02, rel: 0.12 })],
    battle: (I, L) => [S((1 + 0.6 * I) * L, { f0: [[0, 1.5], [0.3, 1.9 + 0.4 * I], [1, 1.85 + 0.4 * I]], vowel: [[0, "er"], [0.12, "er"], [0.25, "a"], [1, "a"]], noise: 0.25, rough: 0.5 + 0.3 * I, vib: { rate: 5.5, depth: 0.35 }, amp: [[0, 0.8], [0.3, 1], [1, 1]], att: 0.04, rel: 0.2 })],
    scream: (I, L) => [S((0.8 + 0.5 * I) * L, { f0: [[0, 2.6 + 0.8 * I], [0.15, 3.1 + 0.9 * I], [1, 2.7 + 0.6 * I]], vowel: [[0, "a"], [0.3, "ae"], [1, "e"]], noise: 0.3, rough: 0.45 + 0.3 * I, vib: { rate: 7, depth: 0.6 }, att: 0.02, rel: 0.25 })],
    roar: (I, L) => [S((1 + 0.5 * I) * L, { f0: [[0, 0.9], [0.3, 1.05], [1, 0.8]], vowel: [[0, "o"], [0.3, "a"], [1, "a"]], noise: 0.45, rough: 0.85, trem: { rate: 12, depth: 0.3 }, att: 0.08, rel: 0.3 })],
    growl: (I, L) => [S((0.8 + 0.4 * I) * L, { f0: [[0, 0.62], [0.5, 0.68], [1, 0.58]], vowel: [[0, "uh"], [1, "o"]], noise: 0.3, rough: 0.9, trem: { rate: 16, depth: 0.45 }, att: 0.1, rel: 0.2, amp: 0.9 })],
    laugh: (I, L, r) => {
      const n = 4 + Math.round(3 * I) + Math.floor(r() * 2), out = [];
      for (let k = 0; k < n; k++) {
        const p = (1.45 + 0.35 * I - k * 0.06) * (1 + (r() - 0.5) * 0.1), a = 1 - (k / n) * 0.45;
        out.push(S(0.045 * L, { voiced: 0, noise: 0.7, vowel: "a", amp: 0.5 * a, att: 0.01, rel: 0.02 }));
        out.push(S((0.085 + 0.02 * r()) * L, { f0: [[0, p], [1, p * 0.9]], vowel: k % 2 ? "ae" : "a", noise: 0.25, rough: 0.15, amp: a, att: 0.01, rel: 0.04, gap: 0.035 * L }));
      }
      return out;
    },
    evil: (I, L, r) => {
      const out = [S(0.35 * L, { f0: 0.85, vowel: [[0, "m"], [0.4, "m"], [0.55, "a"], [1, "a"]], noise: 0.15, rough: 0.3, att: 0.03, rel: 0.05, gap: 0.04 })];
      const n = 4 + Math.round(2 * I);
      for (let k = 0; k < n; k++) {
        const p = 0.9 + (k / n) * 0.4 + (r() - 0.5) * 0.05;
        out.push(S(0.05 * L, { voiced: 0, noise: 0.7, vowel: "a", amp: 0.5, att: 0.01, rel: 0.02 }));
        out.push(S(0.13 * L, { f0: [[0, p], [1, p * 0.94]], vowel: "a", noise: 0.2, rough: 0.35, att: 0.01, rel: 0.05, gap: 0.05 * L }));
      }
      out.push(S(0.6 * L, { f0: [[0, 1.3], [1, 1]], vowel: "a", noise: 0.25, rough: 0.35, vib: { rate: 5, depth: 0.4 }, att: 0.02, rel: 0.3 }));
      return out;
    },
    chuckle: (I, L, r) => {
      const out = [];
      for (let k = 0; k < 3; k++) {
        out.push(S(0.03 * L, { voiced: 0, noise: 0.6, vowel: "e", amp: 0.4, att: 0.008, rel: 0.015 }));
        out.push(S(0.06 * L, { f0: [[0, 1.15 - k * 0.05], [1, 1.05 - k * 0.05]], vowel: "e", voiced: 0.8, noise: 0.35, amp: 0.6 * (0.6 + 0.4 * I), att: 0.008, rel: 0.03, gap: (0.05 + 0.02 * r()) * L }));
      }
      return out;
    },
    giggle: (I, L, r) => {
      const n = 6 + Math.round(3 * I), out = [];
      for (let k = 0; k < n; k++) out.push(S((0.055 + 0.015 * r()) * L, { f0: [[0, 2.1 - k * 0.04], [1, 1.95 - k * 0.04]], vowel: "i", noise: 0.3, voiced: [[0, 0.2], [0.3, 1]], att: 0.006, rel: 0.025, amp: 0.8, gap: 0.03 * L }));
      return out;
    },
    groan: (I, L) => [S((0.7 + 0.4 * I) * L, { f0: [[0, 1.05], [0.3, 1.12], [1, 0.78]], vowel: [[0, "o"], [0.5, "uh"], [1, "uh"]], noise: 0.25, rough: 0.35 + 0.3 * I, vib: { rate: 4, depth: 0.3 }, amp: [[0, 0.7], [0.3, 1], [1, 0.6]], att: 0.08, rel: 0.3 })],
    moan: (I, L) => [S((1 + 0.5 * I) * L, { f0: [[0, 1], [0.5, 1.08 + 0.1 * I], [1, 0.85]], vowel: [[0, "m"], [0.35, "m"], [0.55, "o"], [1, "uh"]], noise: 0.3, rough: 0.15, att: 0.15, rel: 0.4 })],
    sigh: (I, L) => [S((0.8 + 0.3 * I) * L, { f0: [[0, 1.15], [1, 0.8]], vowel: [[0, "a"], [1, "uh"]], voiced: [[0, 0], [0.15, 0.35], [0.7, 0.25], [1, 0]], noise: [[0, 0.9], [1, 0.6]], att: 0.12, rel: 0.45, amp: 0.8 })],
    gasp: (I, L) => [S((0.32 + 0.15 * I) * L, { f0: 1.8, vowel: [[0, "a"], [1, "o"]], voiced: [[0, 0], [0.7, 0.1], [1, 0.35]], noise: 1, att: 0.2, rel: 0.05 })],
    pant: (I, L, r) => {
      const n = 3 + Math.round(2 * I), out = [];
      for (let k = 0; k < n; k++) {
        out.push(S((0.17 + 0.03 * r()) * L, { f0: 1.2, vowel: "a", voiced: 0.12, noise: 0.9, amp: 0.8, att: 0.03, rel: 0.08, gap: 0.03 * L }));
        out.push(S(0.14 * L, { vowel: "uh", voiced: 0, noise: 0.7, amp: 0.55, att: 0.04, rel: 0.06, gap: 0.05 * L }));
      }
      return out;
    },
    cough: (I, L) => {
      const n = 2 + (I > 0.6 ? 1 : 0), out = [];
      for (let k = 0; k < n; k++) {
        out.push(S(0.03, { voiced: 0, noise: 1, vowel: "a", att: 0.003, rel: 0.01 }));
        out.push(S(0.1 * L, { f0: [[0, 1.2], [1, 0.9]], vowel: "uh", noise: 0.5, rough: 0.6, att: 0.005, rel: 0.06, gap: 0.12 * L }));
      }
      return out;
    },
    sneeze: (I, L) => [
      S(0.25 * L, { f0: [[0, 1.3], [1, 1.5]], vowel: "a", voiced: 0.9, noise: 0.3, amp: [[0, 0.3], [1, 0.55]], att: 0.05, rel: 0.05, gap: 0.05 }),
      S(0.3 * L, { f0: [[0, 1.5], [1, 1.8]], vowel: "a", voiced: 0.9, noise: 0.3, amp: [[0, 0.4], [1, 0.7]], att: 0.05, rel: 0.05, gap: 0.12 }),
      S(0.07, { vowel: "sh", voiced: 0, noise: 1, att: 0.003, rel: 0.03 }),
      S((0.2 + 0.1 * I) * L, { f0: [[0, 1.6], [1, 1.1]], vowel: "u", voiced: 0.8, noise: 0.4, att: 0.005, rel: 0.12 })],
    sniff: (I, L) => [S(0.09 * L, { vowel: "i", voiced: 0, noise: 0.8, amp: 0.5, att: 0.02, rel: 0.03, gap: 0.07 }), S(0.11 * L, { vowel: "i", voiced: 0, noise: 0.8, amp: 0.6, att: 0.02, rel: 0.04 })],
    throat: (I, L) => [S(0.12 * L, { f0: 1, vowel: "uh", noise: 0.5, rough: 0.7, att: 0.01, rel: 0.04, gap: 0.06 }), S(0.18 * L, { f0: [[0, 1.05], [1, 0.95]], vowel: "uh", noise: 0.4, rough: 0.6, att: 0.01, rel: 0.08 })],
    hmm: (I, L) => [S(0.6 * L, { f0: [[0, 1], [0.4, 1.12], [1, 0.95]], vowel: "m", noise: 0.05, att: 0.05, rel: 0.15, amp: 0.8 })],
    hmph: (I, L) => [S(0.16 * L, { f0: [[0, 1.1], [1, 0.9]], vowel: "m", noise: 0.08, att: 0.01, rel: 0.05, amp: 0.8 }), S(0.1 * L, { vowel: "m", voiced: 0, noise: 0.9, amp: 0.6, att: 0.005, rel: 0.06 })],
    shush: (I, L) => [S((0.5 + 0.3 * I) * L, { vowel: "sh", voiced: 0, noise: 1, att: 0.06, rel: 0.2 })],
    sob: (I, L, r) => {
      const n = 3 + Math.round(I), out = [];
      for (let k = 0; k < n; k++) {
        out.push(S(0.12 * L, { vowel: "uh", voiced: 0, noise: 0.6, amp: 0.4, att: 0.03, rel: 0.04, gap: 0.03 }));
        const p = 1.9 + (r() - 0.5) * 0.2;
        out.push(S((0.22 + 0.06 * r()) * L, { f0: [[0, p], [0.5, p * 1.1], [1, p * 0.85]], vowel: [[0, "u"], [1, "uh"]], voiced: 0.9, noise: 0.35, vib: { rate: 9, depth: 0.8 }, rough: 0.3, att: 0.02, rel: 0.1, gap: 0.06 * L }));
      }
      return out;
    },
    whimper: (I, L) => [0, 1].map(() => S(0.4 * L, { f0: [[0, 2.3], [0.4, 2.5], [1, 1.9]], vowel: [[0, "i"], [1, "u"]], noise: 0.35, vib: { rate: 8, depth: 0.7 }, amp: 0.55, att: 0.04, rel: 0.15, gap: 0.12 })),
  };
  // Voices for the synthesizer: pitch in Hz, size (formants; under 1 = a bigger body).
  const VOICES = {
    man: { label: "Man", pitch: 115, size: 1, rough: 0.1, breath: 0.15 }, woman: { label: "Woman", pitch: 210, size: 1.17, rough: 0.05, breath: 0.2 },
    kid: { label: "Kid", pitch: 290, size: 1.3, rough: 0.03, breath: 0.2 }, old: { label: "Old", pitch: 135, size: 0.97, rough: 0.3, breath: 0.3 },
    brute: { label: "Brute", pitch: 88, size: 0.86, rough: 0.35, breath: 0.15 }, creature: { label: "Creature", pitch: 68, size: 0.74, rough: 0.6, breath: 0.3 },
    tiny: { label: "Tiny", pitch: 420, size: 1.45, rough: 0.1, breath: 0.15 },
  };

  // ---------- effects ----------
  const FX0 = { pitch: 0, gravel: 0, robot: 0, warble: 0, echo: 0, reverb: 0, tone: 0, radio: 0, reverse: false, volume: 1 };
  const PRESETS = {
    none: ["None", {}], orc: ["Orc", { pitch: -4, gravel: 0.35, reverb: 0.15, tone: -0.2 }], goblin: ["Goblin", { pitch: 5, gravel: 0.2, tone: 0.25 }],
    giant: ["Giant", { pitch: -9, reverb: 0.35, tone: -0.35 }], monster: ["Monster", { pitch: -6, gravel: 0.7, tone: -0.3, warble: 0.2 }],
    demon: ["Demon", { pitch: -7, gravel: 0.55, reverb: 0.4, robot: 0.15 }], robot: ["Robot", { robot: 0.7, gravel: 0.1, tone: 0.15 }],
    ghost: ["Ghost", { warble: 0.6, reverb: 0.7, echo: 0.3, tone: 0.1, pitch: -1 }], alien: ["Alien", { pitch: 3, robot: 0.4, warble: 0.5 }],
    radio: ["Radio", { radio: 0.85, gravel: 0.2 }], cave: ["Cave", { reverb: 0.85, echo: 0.45 }], chipmunk: ["Chipmunk", { pitch: 9 }],
  };
  const SLIDERS = [
    ["pitch", "Pitch", -12, 12, 0.5, (v) => (v > 0 ? "+" : "") + v + " st"], ["gravel", "Gravel", 0, 1, 0.05], ["robot", "Robot", 0, 1, 0.05],
    ["warble", "Warble", 0, 1, 0.05], ["echo", "Echo", 0, 1, 0.05], ["reverb", "Reverb", 0, 1, 0.05],
    ["tone", "Tone", -1, 1, 0.05, (v) => (v < -0.02 ? "darker" : v > 0.02 ? "thinner" : "normal")], ["radio", "Radio", 0, 1, 0.05], ["volume", "Volume", 0, 1.5, 0.05, (v) => Math.round(v * 100) + "%"],
  ];
  function driveCurve(k) {
    const n = 1024, c = new Float32Array(n), a = 1 + k * 30;
    for (let i = 0; i < n; i++) { const x = (i / (n - 1)) * 2 - 1; c[i] = Math.tanh(a * x) / Math.tanh(a); }
    return c;
  }
  function impulse(c, secs) {
    const len = Math.floor(c.sampleRate * secs), b = c.createBuffer(2, len, c.sampleRate), r = rng(7);
    for (let ch = 0; ch < 2; ch++) { const d = b.getChannelData(ch); for (let i = 0; i < len; i++) d[i] = (r() * 2 - 1) * Math.pow(1 - i / len, 3); }
    return b;
  }
  function tailOf(f) { return Math.min(5, 0.08 + (f.echo > 0.01 ? 1.4 + f.echo * 1.6 : 0) + (f.reverb > 0.01 ? 0.6 + f.reverb * 2.6 : 0)); }
  const fxOn = (f) => Object.keys(FX0).some((k) => k !== "reverse" && k !== "volume" && k !== "pitch" && Math.abs(+f[k] || 0) > 0.01);
  // The effect graph, for a recording (OfflineAudioContext) or live playback.
  function chain(c, input, f) {
    const starts = [];
    let node = input;
    const link = (n) => { node.connect(n); node = n; return n; };
    if (f.gravel > 0.01) {
      const pre = c.createGain(); pre.gain.value = 1 + f.gravel * 4; link(pre);
      const ws = c.createWaveShaper(); ws.curve = driveCurve(f.gravel); ws.oversample = "4x"; link(ws);
      const post = c.createGain(); post.gain.value = 1 / (1 + f.gravel * 2); link(post);
    }
    if (f.robot > 0.01) {
      const dry = c.createGain(), ring = c.createGain(), mix = c.createGain(), osc = c.createOscillator();
      dry.gain.value = 1 - f.robot * 0.85; ring.gain.value = 0; osc.frequency.value = 35 + f.robot * 55; osc.connect(ring.gain); starts.push(osc);
      const comb = c.createDelay(0.05), fb = c.createGain(), wet = c.createGain();
      comb.delayTime.value = 0.0065; fb.gain.value = 0.35 + f.robot * 0.35; wet.gain.value = f.robot * 1.5;
      node.connect(dry); node.connect(ring); ring.connect(comb); comb.connect(fb); fb.connect(comb); comb.connect(wet); ring.connect(wet);
      dry.connect(mix); wet.connect(mix); node = mix;
    }
    if (f.warble > 0.01) {
      const d = c.createDelay(0.05), lfo = c.createOscillator(), lg = c.createGain();
      d.delayTime.value = 0.012; lfo.frequency.value = 4 + f.warble * 3; lg.gain.value = 0.0015 + f.warble * 0.005;
      lfo.connect(lg); lg.connect(d.delayTime); starts.push(lfo); link(d);
    }
    if (f.tone < -0.02) { const lp = c.createBiquadFilter(); lp.type = "lowpass"; lp.frequency.value = 12000 * Math.pow(500 / 12000, -f.tone); link(lp); }
    else if (f.tone > 0.02) { const hp = c.createBiquadFilter(); hp.type = "highpass"; hp.frequency.value = 40 * Math.pow(1500 / 40, f.tone); link(hp); }
    if (f.radio > 0.01) {
      const hp = c.createBiquadFilter(), lp = c.createBiquadFilter(), ws = c.createWaveShaper(), g = c.createGain();
      hp.type = "highpass"; hp.frequency.value = 250 + 650 * f.radio; lp.type = "lowpass"; lp.frequency.value = 4200 - 1400 * f.radio;
      ws.curve = driveCurve(0.15 + f.radio * 0.25); g.gain.value = 1 + f.radio;
      link(hp); link(lp); link(g); link(ws);
    }
    const out = c.createGain(), dry = c.createGain();
    out.gain.value = f.volume; node.connect(dry); dry.connect(out);
    if (f.echo > 0.01) {
      const d = c.createDelay(2), fb = c.createGain(), wet = c.createGain(), lp = c.createBiquadFilter();
      d.delayTime.value = 0.18 + f.echo * 0.25; fb.gain.value = 0.25 + f.echo * 0.4; wet.gain.value = 0.3 + f.echo * 0.4; lp.type = "lowpass"; lp.frequency.value = 3500;
      node.connect(d); d.connect(lp); lp.connect(fb); fb.connect(d); lp.connect(wet); wet.connect(out);
    }
    if (f.reverb > 0.01) {
      const cv = c.createConvolver(), wet = c.createGain();
      cv.buffer = impulse(c, 0.6 + f.reverb * 2.6); wet.gain.value = f.reverb * 0.9; dry.gain.value = 1 - f.reverb * 0.45;
      node.connect(cv); cv.connect(wet); wet.connect(out);
    }
    return { out, starts };
  }
  function normalize(d, peak) {
    let m = 0;
    for (let i = 0; i < d.length; i++) { const a = Math.abs(d[i]); if (a > m) m = a; }
    if (m > 1e-6) { const g = peak / m; for (let i = 0; i < d.length; i++) d[i] *= g; }
    return d;
  }
  // Cut silence at the start and end (voices leave some), with tiny fades.
  function trim(d, keepStart) {
    let m = 0;
    for (let i = 0; i < d.length; i++) m = Math.max(m, Math.abs(d[i]));
    const th = Math.max(m * 0.01, 1e-4);
    let a = 0, b = d.length - 1;
    if (!keepStart) while (a < b && Math.abs(d[a]) < th) a++;
    while (b > a && Math.abs(d[b]) < th) b--;
    a = Math.max(0, a - 220); b = Math.min(d.length - 1, b + 880);
    const out = d.slice(a, b + 1), f = Math.min(128, out.length >> 2);
    for (let i = 0; i < f; i++) { if (!keepStart) out[i] *= i / f; out[out.length - 1 - i] *= i / f; }
    return out;
  }
  // Apply the effects to a sound (Float32Array at 44.1 kHz); extraSemis = random variation.
  async function applyFx(data, fx, extraSemis = 0) {
    const f = { ...FX0, ...(fx || {}) };
    let src = data;
    if (f.reverse) src = data.slice().reverse();
    const rate = Math.pow(2, ((+f.pitch || 0) + extraSemis) / 12);
    const len = Math.ceil((src.length / rate / SR + tailOf(f)) * SR);
    const oc = new OfflineAudioContext(1, len, SR);
    const b = oc.createBuffer(1, src.length, SR); b.copyToChannel(src, 0);
    const s = oc.createBufferSource(); s.buffer = b; s.playbackRate.value = rate;
    const ch = chain(oc, s, f);
    ch.out.connect(oc.destination); ch.starts.forEach((o) => o.start(0)); s.start(0);
    const res = await oc.startRendering();
    const out = trim(res.getChannelData(0).slice(), true);
    return normalize(out, 0.9 * Math.min(1, f.volume));
  }
  // Put the effects on a voice that's playing in chat (an <audio>). Resolves when attached.
  async function attachLive(a, fx) {
    const f = { ...FX0, ...(fx || {}) };
    if (Math.abs(f.pitch) > 0.01) { a.preservesPitch = false; a.playbackRate = (a.playbackRate || 1) * Math.pow(2, f.pitch / 12); }
    if (!fxOn(f) && Math.abs(f.volume - 1) < 0.02) return;
    const c = audioCtx();
    if (c.state !== "running") { try { await Promise.race([c.resume(), new Promise((r) => setTimeout(r, 400))]); } catch {} }
    if (c.state !== "running") return;   // can't route sound through effects yet: play it plain
    const src = c.createMediaElementSource(a), ch = chain(c, src, f);
    ch.out.connect(c.destination); ch.starts.forEach((o) => o.start());
    const stop = () => setTimeout(() => { ch.starts.forEach((o) => { try { o.stop(); } catch {} }); try { ch.out.disconnect(); } catch {} }, tailOf(f) * 1000);
    a.addEventListener("ended", stop, { once: true }); a.addEventListener("pause", stop, { once: true });
  }

  // ---------- sounds from speaking voices ----------
  async function decodeMono(ab) {
    const b = await new OfflineAudioContext(1, 1, SR).decodeAudioData(ab);
    const d = b.getChannelData(0).slice();
    if (b.numberOfChannels > 1) { const e = b.getChannelData(1); for (let i = 0; i < d.length; i++) d[i] = (d[i] + e[i]) / 2; }
    return d;
  }
  const turboOn = () => { const i = voice.info; return !!(i && i.running && i.mynah && i.mynah.tagsWork); };
  function sayText(id, I, r) {
    if (TURBO[id] && turboOn()) return "[" + TURBO[id] + "]";
    return pick(r, SAY[id] || ["Hm."]);
  }
  async function speakWith(sel, text, style) {
    let resp;
    if (sel.startsWith("mynah:")) {
      if (!(await voiceReady(sel))) throw new Error("Mynah's voice isn't ready");
      resp = await fetch("/api/voice/speak", { method: "POST", headers: { "X-AICM-Token": TOKEN, "Content-Type": "application/json" }, body: JSON.stringify({ text, voice: sel.slice(6), style, speed: 1 }) });
    } else if (sel.startsWith("win:")) {
      resp = await fetch("/api/voice/win-wav", { method: "POST", headers: { "X-AICM-Token": TOKEN, "Content-Type": "application/json" }, body: JSON.stringify({ text, voice: sel.slice(4), speed: 1 }) });
    } else throw new Error("Pick a voice");
    if (!resp.ok) { let m = "The voice couldn't make that sound."; try { m = (await resp.json()).error || m; } catch {} throw new Error(m); }
    return trim(await decodeMono(await resp.arrayBuffer()));
  }
  const ttsCache = new Map();   // key -> up to 4 takes, reused so pads answer instantly
  async function ttsTake(sel, id, text, I, force, r) {
    const style = I < 0.35 ? "Calm" : I < 0.7 ? "Expressive" : "Very dramatic";
    text = text || sayText(id, I, r);
    const key = sel + "|" + text + "|" + style;
    const have = ttsCache.get(key) || [];
    if (have.length >= 4 && !force) return have[Math.floor(r() * have.length)];
    const d = await speakWith(sel, text, style);
    have.push(d); if (have.length > 6) have.shift();
    ttsCache.set(key, have);
    return d;
  }

  // ---------- saved state ----------
  const st = Object.assign({
    src: "synth", voice: "man", synth: { ...VOICES.man }, intensity: 0.6, length: 1, variation: 0.35,
    fx: { ...FX0 }, preset: "none", pack: "My game", chatSrc: "voice",
  }, (() => { try { return JSON.parse(localStorage.getItem("sfxState") || "{}"); } catch { return {}; } })());
  st.fx = { ...FX0, ...st.fx };
  const save = () => { try { localStorage.setItem("sfxState", JSON.stringify(st)); } catch {} };
  let custom = (() => { try { return JSON.parse(localStorage.getItem("sfxCustom") || "{}"); } catch { return {}; } })();
  const saveCustom = () => { try { localStorage.setItem("sfxCustom", JSON.stringify(custom)); } catch {} };
  let voiceFx = (() => { try { return JSON.parse(localStorage.getItem("voiceFx") || "{}"); } catch { return {}; } })();
  const saveVoiceFx = () => { try { localStorage.setItem("voiceFx", JSON.stringify(voiceFx)); } catch {} };
  const takes = [];   // this session's takes, newest first

  // One take of a sound, with the board's voice, sliders and effects.
  async function makeTake(id, o = {}) {
    const seed = (Math.random() * 1e9) | 0, r = rng(seed);
    const src = o.src || st.src, fx = o.fx || st.fx, vr = o.variation ?? st.variation;
    const I = clamp((o.intensity ?? st.intensity) + (r() - 0.5) * vr * 0.3, 0, 1), L = o.length ?? st.length;
    let raw;
    if (src === "synth") {
      const v = { ...(o.synth || st.synth) };
      v.pitch *= 1 + (r() - 0.5) * vr * 0.12;
      raw = synth((RECIPES[id] || RECIPES.grunt)(I, L, r), v, seed);
    } else raw = await ttsTake(src, id, o.text, I, o.force, r);
    const semis = (r() * 2 - 1) * vr * 2;
    return applyFx(raw, fx, semis);
  }

  // ---------- playing and saving ----------
  function playData(d, onEnd) {
    const c = audioCtx(), b = c.createBuffer(1, d.length, SR);
    b.copyToChannel(d, 0);
    const s = c.createBufferSource(); s.buffer = b; s.connect(c.destination);
    let done = false;
    const end = () => { if (!done) { done = true; onEnd && onEnd(); } };
    s.onended = end; s.start();
    return { pause() { try { s.stop(); } catch {} end(); } };
  }
  function wav(d) {
    const n = d.length, buf = new ArrayBuffer(44 + n * 2), v = new DataView(buf);
    const w = (o, s) => { for (let i = 0; i < s.length; i++) v.setUint8(o + i, s.charCodeAt(i)); };
    w(0, "RIFF"); v.setUint32(4, 36 + n * 2, true); w(8, "WAVEfmt "); v.setUint32(16, 16, true); v.setUint16(20, 1, true); v.setUint16(22, 1, true);
    v.setUint32(24, SR, true); v.setUint32(28, SR * 2, true); v.setUint16(32, 2, true); v.setUint16(34, 16, true); w(36, "data"); v.setUint32(40, n * 2, true);
    for (let i = 0; i < n; i++) v.setInt16(44 + i * 2, clamp(d[i], -1, 1) * 32767, true);
    return buf;
  }
  async function saveWav(d, name, pack) {
    const q = new URLSearchParams({ name, pack: pack || "" });
    const r = await fetch("/api/sfx/save?" + q, { method: "POST", headers: { "X-AICM-Token": TOKEN, "Content-Type": "audio/wav" }, body: wav(d) });
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(j.error || "Couldn't save the sound");
    return j;
  }
  const slug = (s) => String(s || "").trim().toLowerCase().replace(/[^a-z0-9]+/g, "_").replace(/^_|_$/g, "") || "sound";
  function fxName() { return st.preset && st.preset !== "custom" ? (PRESETS[st.preset] ? PRESETS[st.preset][0] : st.preset) : ""; }
  function srcName(src) {
    src = src || st.src;
    if (src === "synth") return (VOICES[st.voice] || {}).label || "Synth";
    return src.replace(/^\w+:/, "").replace(/^Microsoft\s+/, "").replace(/\s*-\s*.*$/, "");
  }

  // ---------- chat ----------
  function parseFx(s) { if (!s) return null; if (typeof s === "object") return s; try { const o = JSON.parse(s); return o && typeof o === "object" ? o : null; } catch { return null; } }
  const gameSoundsOn = () => { const o = chatOpts(); return !!o.gameSounds && !o.noSounds; };
  // The effect for a piece read in chat: its character's, else the voice's own.
  function fxForItem(it) {
    let id = it.who !== undefined ? idForName(it.who) : undefined;
    if (id === undefined && chat.cur) {
      const cast = castOf();
      id = cast.find((x) => voiceForChar(x) === it.sel);
      if (id === undefined && it.sel === currentVoice()) id = chat.cur.character || "";
    }
    const ch = id ? charById(id) : null;
    const f = (ch && parseFx(ch.fx)) || voiceFx[it.sel] || null;
    return f && f.preset !== "none" ? f : null;
  }
  function synthFor(sel) {
    // A synth voice that roughly matches a speaking voice.
    const n = String(sel || "").toLowerCase();
    if (/zira|hazel|susan|jenny|aria|eva|linda|heera|helena|hortense|elsa|sabina|haruka|huihui|female|woman|girl|her\b/.test(n)) return VOICES.woman;
    if (/kid|child|boy/.test(n)) return VOICES.kid;
    return st.src === "synth" && !sel ? st.synth : VOICES.man;
  }
  // A sound tag in a chat reply ("grunt", "evil laugh"…), ready to play.
  async function chatClip(tag, sel, fx) {
    const id = TAGS[String(tag).toLowerCase()] || "grunt";
    const useVoice = st.chatSrc === "voice" && sel && sel.startsWith("mynah:") && voice.info && voice.info.running;
    const o = { fx: fx || {}, intensity: 0.65, length: 1, variation: 0.3 };
    if (useVoice) { try { return await makeTake(id, { ...o, src: sel }); } catch {} }
    return makeTake(id, { ...o, src: "synth", synth: synthFor(sel) });
  }

  // ---------- the board ----------
  let el = null, lastPlay = null;
  function isOpen() { return !!(el && !el.hidden); }
  function toggle(on) {
    const main = $("#page-chat .chat-main");
    if (!main) return;
    if (!el) { el = document.createElement("div"); el.className = "sfx"; el.id = "sfxPanel"; el.hidden = true; main.appendChild(el); }
    on = on === undefined ? el.hidden : on;
    el.hidden = !on;
    for (const s of ["#chatScroll", ".chat-input"]) { const x = $(s, main); if (x) x.hidden = on; }
    const cb = $("#castBar"); if (cb && on) cb.hidden = true; else if (!on && typeof drawCast === "function") drawCast();
    const b = $("#chatSfxBtn"); if (b) b.classList.toggle("on", on);
    if (on) { stopReading(); draw(); }
  }
  function srcOptions() {
    const my = mynahVoices().map((n) => `<option value="mynah:${esc(n)}">🐦 ${esc(n)}</option>`).join("");
    const win = voice.winVoices.map((v) => `<option value="win:${esc(v.name)}">${esc(v.name.replace(/^Microsoft\s+/, "").replace(/\s*-\s*.*$/, ""))}</option>`).join("");
    return `<option value="synth">🎛 Built-in synth (instant, no voice needed)</option>` + (my ? `<optgroup label="Your voices (Mynah)">${my}</optgroup>` : "") + (win ? `<optgroup label="Windows voices">${win}</optgroup>` : "");
  }
  const rng1 = (k, label, min, max, step, value, fmt) =>
    `<label class="sfx-sl"><span>${label}</span><input type="range" data-k="${k}" min="${min}" max="${max}" step="${step}" value="${value}"><b data-v="${k}">${fmt ? fmt(+value) : Math.round(value * 100) + "%"}</b></label>`;
  function draw() {
    if (!el) return;
    const groups = [...new Set(SOUNDS.map((s) => s.group))];
    const pads = groups.map((g) => `<div class="sfx-group"><div class="sfx-gt">${esc(g)}</div><div class="sfx-pads">${SOUNDS.filter((s) => s.group === g).map((s) =>
      `<button class="sfx-pad" data-snd="${s.id}" title="${esc(s.label)}: click for a new take (key ${s.key.toUpperCase()}). Shift+click: always a fresh take from a speaking voice."><span class="e">${s.emoji}</span><span class="l">${esc(s.label)}</span><kbd>${s.key.toUpperCase()}</kbd></button>`).join("")}</div></div>`).join("");
    const presets = Object.entries(PRESETS).map(([k, [n]]) => `<button class="chip ${st.preset === k ? "on" : ""}" data-preset="${k}">${esc(n)}</button>`).join("") +
      Object.keys(custom).map((n) => `<button class="chip ${st.preset === "custom:" + n ? "on" : ""}" data-preset="custom:${esc(n)}" title="Your effect. Right-click to delete.">★ ${esc(n)}</button>`).join("");
    const voices = Object.entries(VOICES).map(([k, v]) => `<button class="chip ${st.voice === k ? "on" : ""}" data-voice="${k}">${esc(v.label)}</button>`).join("");
    const chars = (chat.chars || []).map((c) => `<option value="char:${esc(c.id)}">${esc(c.emoji || "🎭")} ${esc(c.name)}</option>`).join("");
    const vlist = mynahVoices().map((n) => `<option value="voice:mynah:${esc(n)}">🐦 ${esc(n)} (any chat)</option>`).join("") +
      voice.winVoices.map((v) => `<option value="voice:win:${esc(v.name)}">${esc(v.name.replace(/^Microsoft\s+/, "").replace(/\s*-\s*.*$/, ""))} (any chat)</option>`).join("");
    el.innerHTML = `
      <div class="sfx-head"><b>🎭 Sound board</b><span class="small muted">Grunts, laughs, yells… for your game. Click a pad or press its key.</span><span class="spacer"></span>
        <label class="small muted">Voice <select id="sfxSrc">${srcOptions()}</select></label>
        <button class="btn sm" id="sfxBack">✕ Back to chat</button></div>
      <div class="sfx-body">
        <div class="sfx-left">${pads}
          <div class="sfx-say" ${st.src === "synth" ? "hidden" : ""}><input id="sfxText" placeholder="Or type any sound for this voice to say, e.g. Hrrraaagh!"><button class="btn sm" id="sfxSay">▶ Say it</button></div>
          <canvas id="sfxWave" height="70"></canvas>
          <div class="sfx-takes" id="sfxTakes"></div>
        </div>
        <div class="sfx-right">
          <div class="sfx-box"><div class="sfx-bt">How it's said</div>
            ${rng1("intensity", "Intensity", 0, 1, 0.05, st.intensity, (v) => (v < 0.35 ? "soft" : v < 0.7 ? "medium" : "extreme"))}
            ${rng1("length", "Length", 0.5, 2, 0.05, st.length, (v) => v.toFixed(2) + "×")}
            ${rng1("variation", "Variation", 0, 1, 0.05, st.variation, (v) => (v < 0.05 ? "same every time" : Math.round(v * 100) + "%"))}
          </div>
          <div class="sfx-box" ${st.src === "synth" ? "" : "hidden"}><div class="sfx-bt">Synth voice</div><div class="chips" style="margin-bottom:8px">${voices}</div>
            ${rng1("s.pitch", "Pitch", 50, 500, 1, st.synth.pitch, (v) => Math.round(v) + " Hz")}
            ${rng1("s.size", "Body", 0.65, 1.5, 0.01, st.synth.size, (v) => (v < 0.9 ? "big" : v > 1.2 ? "small" : "normal"))}
            ${rng1("s.rough", "Rough", 0, 1, 0.05, st.synth.rough)}
            ${rng1("s.breath", "Breathy", 0, 1, 0.05, st.synth.breath)}
          </div>
          <div class="sfx-box"><div class="sfx-bt">Effects <span class="spacer"></span><button class="link small" id="sfxSaveFx">★ Save effect</button></div>
            <div class="chips" style="margin-bottom:8px">${presets}</div>
            ${SLIDERS.map(([k, l, a, b, s, f]) => rng1("fx." + k, l, a, b, s, st.fx[k], f)).join("")}
            <label class="row small" style="gap:8px;margin-top:4px"><input type="checkbox" id="sfxRev" ${st.fx.reverse ? "checked" : ""}> Backwards</label>
          </div>
          <div class="sfx-box"><div class="sfx-bt">Save</div>
            <label class="small muted">Pack name (folder and file names)<input id="sfxPack" value="${esc(st.pack)}"></label>
            <div class="row wrap" style="gap:6px;margin-top:8px"><button class="btn sm primary" id="sfxMakePack">📦 Make a sound pack…</button><button class="btn sm" id="sfxOpen">📂 Open folder</button></div>
            <div class="small faint" style="margin-top:6px">WAV files go to Documents\\Game Voice Sounds.</div>
          </div>
          <div class="sfx-box"><div class="sfx-bt">Use in chat</div>
            <div class="small muted">Put this effect on a character's voice (or a voice in every chat) when replies are read aloud.</div>
            <div class="row" style="gap:6px;margin-top:6px"><select id="sfxUseOn" style="flex:1"><option value="">Pick a character or voice…</option>${chars}${vlist}</select><button class="btn sm" id="sfxUse">Use</button></div>
            <label class="row small" style="gap:8px;margin-top:8px"><input type="checkbox" class="sw" id="sfxGame" ${gameSoundsOn() ? "checked" : ""}> Game sounds in replies: [grunt] [yell] [scream]…</label>
            <label class="small muted" style="display:block;margin-top:6px">Chat sounds are made with
              <select id="sfxChatSrc"><option value="voice">the character's own 🐦 voice, when it has one</option><option value="synth">the built-in synth</option></select></label>
          </div>
        </div>
      </div>`;
    $("#sfxSrc", el).value = st.src;
    if ($("#sfxSrc", el).value !== st.src) { st.src = "synth"; $("#sfxSrc", el).value = "synth"; }
    $("#sfxChatSrc", el).value = st.chatSrc;
    wire();
    drawTakes(); drawWave(takes[0] && takes[0].data);
  }
  function setPreset(k) {
    st.preset = k;
    if (k.startsWith("custom:")) st.fx = { ...FX0, ...custom[k.slice(7)] };
    else st.fx = { ...FX0, ...(PRESETS[k] || PRESETS.none)[1] };
    save(); draw();
  }
  function wire() {
    $("#sfxBack", el).onclick = () => toggle(false);
    $("#sfxSrc", el).onchange = (e) => {
      st.src = e.target.value; save();
      if (st.src.startsWith("mynah:")) voiceReady(st.src).then((ok) => ok && warmVoice(st.src));
      draw();
    };
    el.querySelectorAll(".sfx-pad").forEach((b) => (b.onclick = (e) => fire(b.dataset.snd, e.shiftKey)));
    el.querySelectorAll("input[type=range]").forEach((inp) => (inp.oninput = () => {
      const k = inp.dataset.k, v = +inp.value;
      if (k.startsWith("fx.")) { st.fx[k.slice(3)] = v; if (st.preset !== "custom") st.preset = "custom"; el.querySelectorAll("[data-preset]").forEach((c) => c.classList.remove("on")); }
      else if (k.startsWith("s.")) { st.synth[k.slice(2)] = v; st.voice = ""; el.querySelectorAll("[data-voice]").forEach((c) => c.classList.remove("on")); }
      else st[k] = v;
      const sl = SLIDERS.find((x) => "fx." + x[0] === k), lab = $(`[data-v="${k}"]`, el);
      const fmts = { intensity: (x) => (x < 0.35 ? "soft" : x < 0.7 ? "medium" : "extreme"), length: (x) => x.toFixed(2) + "×", variation: (x) => (x < 0.05 ? "same every time" : Math.round(x * 100) + "%"),
        "s.pitch": (x) => Math.round(x) + " Hz", "s.size": (x) => (x < 0.9 ? "big" : x > 1.2 ? "small" : "normal") };
      const f = (sl && sl[5]) || fmts[k];
      if (lab) lab.textContent = f ? f(v) : Math.round(v * 100) + "%";
      save();
    }));
    el.querySelectorAll("[data-preset]").forEach((b) => {
      b.onclick = () => setPreset(b.dataset.preset);
      if (b.dataset.preset.startsWith("custom:")) b.oncontextmenu = async (e) => {
        e.preventDefault();
        const n = b.dataset.preset.slice(7);
        if (await confirmBox(`Delete the effect "${n}"?`, "Characters already using it keep it.", "Delete", true)) { delete custom[n]; saveCustom(); if (st.preset === "custom:" + n) st.preset = "custom"; save(); }
        draw();
      };
    });
    el.querySelectorAll("[data-voice]").forEach((b) => (b.onclick = () => { st.voice = b.dataset.voice; st.synth = { ...VOICES[st.voice] }; save(); draw(); }));
    $("#sfxRev", el).onchange = (e) => { st.fx.reverse = e.target.checked; save(); };
    $("#sfxSaveFx", el).onclick = () => {
      modal(`<h2>Save this effect</h2><p>Give it a name. It shows up with the other effects, and in the character editor.</p><input id="mFxName" placeholder="e.g. Cave troll" style="width:100%" value="${esc(st.preset.startsWith("custom:") ? st.preset.slice(7) : "")}">
        <div class="actions"><button class="btn" data-close>Cancel</button><button class="btn primary" id="mFxOk">Save</button></div>`, (close) => {
        const ok = () => { const n = $("#mFxName").value.trim().slice(0, 40); if (!n) return; custom[n] = { ...st.fx }; saveCustom(); st.preset = "custom:" + n; save(); close(); draw(); toast("Saved the effect " + n); };
        $("#mFxOk").onclick = ok; $("#mFxName").onkeydown = (e) => { if (e.key === "Enter") ok(); }; $("#mFxName").focus();
      });
    };
    $("#sfxPack", el).oninput = (e) => { st.pack = e.target.value; save(); };
    $("#sfxOpen", el).onclick = () => act("sfx-open", { pack: st.pack });
    $("#sfxMakePack", el).onclick = packDialog;
    const say = () => { const t = $("#sfxText", el).value.trim(); if (t) fire("custom", true, t); };
    $("#sfxSay", el).onclick = say; $("#sfxText", el).onkeydown = (e) => { if (e.key === "Enter") say(); };
    $("#sfxUse", el).onclick = useInChat;
    $("#sfxGame", el).onchange = async (e) => { const o = { ...chatOpts(), gameSounds: e.target.checked }; if (e.target.checked) o.noSounds = false; const r = await act("chat-options", { options: o }); if (r && S && S.config) S.config.chatOptions = r; };
    $("#sfxChatSrc", el).onchange = (e) => { st.chatSrc = e.target.value; save(); };
  }
  function currentFx() { const f = { ...st.fx, preset: st.preset.startsWith("custom:") ? st.preset.slice(7) : st.preset === "custom" ? "custom" : st.preset }; return f; }
  async function useInChat() {
    const v = $("#sfxUseOn", el).value;
    if (!v) return toast("Pick a character or a voice first", true);
    const f = currentFx(), none = st.preset === "none" || !(fxOn(f) || Math.abs(f.pitch) > 0.01 || Math.abs(f.volume - 1) > 0.02);
    if (v.startsWith("char:")) {
      const c = charById(v.slice(5));
      if (!c) return;
      const saved = await act("char-save", { character: { ...c, fx: none ? "" : JSON.stringify(f) } });
      if (saved) { await loadChars(); toast(none ? `${c.name} has no voice effect now` : `${c.name} now sounds like this in chat${c.voice || voiceForChar(c.id) ? "" : " (give them a voice to hear it)"}`); }
    } else {
      const sel = v.slice(6);
      if (none) delete voiceFx[sel]; else voiceFx[sel] = f;
      saveVoiceFx(); toast(none ? "That voice has no effect now" : "That voice uses this effect in every chat (characters with their own effect keep theirs)");
    }
  }
  const busy = new Set();
  async function fire(id, force, text) {
    const pad = $(`.sfx-pad[data-snd="${id}"]`, el);
    if (st.src !== "synth" && busy.has(id + (text || ""))) return;
    if (st.src !== "synth") { busy.add(id + (text || "")); pad && pad.classList.add("busy"); }
    try {
      const d = await makeTake(id === "custom" ? "grunt" : id, { force, text });
      if (pad) { pad.classList.add("hit"); setTimeout(() => pad.classList.remove("hit"), 160); }
      lastPlay = playData(d);
      const s = byId[id] || { label: text || "Sound", emoji: "💬", id: "custom" };
      takes.unshift({ id: s.id, label: s.label, emoji: s.emoji, data: d, src: srcName(), fx: fxName(), at: Date.now() });
      if (takes.length > 16) takes.pop();
      drawTakes(); drawWave(d);
    } catch (e) { toast(e.message || String(e), true); }
    finally { busy.delete(id + (text || "")); pad && pad.classList.remove("busy"); }
  }
  const takeName = (t, i) => `${slug(st.pack)}_${slug(t.id === "custom" ? t.label : t.id)}${i ? "_" + String(i).padStart(2, "0") : ""}`;
  function drawTakes() {
    const box = el && $("#sfxTakes", el);
    if (!box) return;
    box.innerHTML = takes.length ? `<div class="sfx-gt">Takes (newest first)</div>` + takes.map((t, i) =>
      `<div class="sfx-take"><button class="btn ghost sm" data-tp="${i}" title="Play">▶</button><span>${t.emoji} ${esc(t.label)} <span class="faint small">${esc(t.src)}${t.fx ? " · " + esc(t.fx) : ""} · ${(t.data.length / SR).toFixed(2)} s</span></span><span class="spacer"></span><button class="btn ghost sm" data-ts="${i}" title="Save as a WAV file">💾 Save</button></div>`).join("")
      : `<div class="small faint" style="padding:10px 2px">Your takes show up here, ready to save as WAV files.</div>`;
    box.querySelectorAll("[data-tp]").forEach((b) => (b.onclick = () => { const t = takes[+b.dataset.tp]; lastPlay = playData(t.data); drawWave(t.data); }));
    box.querySelectorAll("[data-ts]").forEach((b) => (b.onclick = async () => {
      const t = takes[+b.dataset.ts];
      try { const r = await saveWav(t.data, takeName(t), st.pack); toast("Saved " + r.name); } catch (e) { toast(e.message, true); }
    }));
  }
  function drawWave(d) {
    const cv = el && $("#sfxWave", el);
    if (!cv) return;
    cv.width = cv.clientWidth * (window.devicePixelRatio || 1) || 600; cv.height = 70 * (window.devicePixelRatio || 1);
    const g = cv.getContext("2d"), w = cv.width, h = cv.height;
    g.clearRect(0, 0, w, h);
    if (!d) return;
    g.fillStyle = getComputedStyle(document.documentElement).getPropertyValue("--accent") || "#4f5bd5";
    const step = d.length / w;
    for (let x = 0; x < w; x++) {
      let m = 0;
      for (let i = Math.floor(x * step), e = Math.floor((x + 1) * step); i < e; i++) m = Math.max(m, Math.abs(d[i]));
      const y = m * h * 0.48;
      g.fillRect(x, h / 2 - y, 1, Math.max(1, y * 2));
    }
  }
  function packDialog() {
    const groups = [...new Set(SOUNDS.map((s) => s.group))];
    modal(`<h2>📦 Make a sound pack</h2>
      <p>Several takes of each sound you pick, with this voice and these effects, saved as WAV files in <b>Documents\\Game Voice Sounds\\${esc(st.pack || "My game")}</b>.</p>
      <div class="row" style="gap:10px"><label class="small muted">Takes of each sound <input type="number" id="mPackN" min="1" max="12" value="4" style="width:70px"></label>
        <span class="spacer"></span><button class="link small" id="mPackAll">All</button><button class="link small" id="mPackNone">None</button></div>
      <div class="sfx-packlist">${groups.map((g) => `<div><div class="sfx-gt">${esc(g)}</div>${SOUNDS.filter((s) => s.group === g).map((s) => `<label class="row small" style="gap:6px"><input type="checkbox" data-pk="${s.id}" ${s.group === "Action" || s.group === "Yells" ? "checked" : ""}> ${s.emoji} ${esc(s.label)}</label>`).join("")}</div>`).join("")}</div>
      ${st.src === "synth" ? "" : `<p class="small">With a speaking voice each take is made fresh, so this can take a while.</p>`}
      <div class="small" id="mPackProg"></div>
      <div class="actions"><button class="btn" data-close>Close</button><button class="btn primary" id="mPackGo">Make the pack</button></div>`, (close) => {
      $("#modalBox").classList.add("wide-ish");
      const boxes = () => [...$("#modalBox").querySelectorAll("[data-pk]")];
      $("#mPackAll").onclick = () => boxes().forEach((b) => (b.checked = true));
      $("#mPackNone").onclick = () => boxes().forEach((b) => (b.checked = false));
      let running = false, stop = false;
      $("#modalBox").querySelectorAll("[data-close]").forEach((b) => b.addEventListener("click", () => (stop = true)));
      $("#mPackGo").onclick = async () => {
        if (running) { stop = true; return; }
        const ids = boxes().filter((b) => b.checked).map((b) => b.dataset.pk), n = clamp(+$("#mPackN").value || 4, 1, 12);
        if (!ids.length) return toast("Pick at least one sound", true);
        running = true; $("#mPackGo").textContent = "Stop";
        const prog = $("#mPackProg"), total = ids.length * n;
        let done = 0, dir = "";
        try {
          for (const id of ids) for (let k = 1; k <= n; k++) {
            if (stop) throw new Error("stopped");
            prog.textContent = `Making ${byId[id].label} ${k} of ${n}… (${done} of ${total} done)`;
            const d = await makeTake(id, { force: true, variation: Math.max(st.variation, 0.25) });
            const r = await saveWav(d, `${slug(st.pack)}_${id}_${String(k).padStart(2, "0")}`, st.pack);
            dir = r.dir; done++;
          }
          prog.innerHTML = `✓ Saved ${done} sounds. <button class="link small" id="mPackOpen">Open the folder</button>`;
        } catch (e) {
          prog.innerHTML = `${e.message === "stopped" ? "Stopped" : esc(e.message)}: saved ${done} of ${total}. ${done ? '<button class="link small" id="mPackOpen">Open the folder</button>' : ""}`;
        }
        const o = $("#mPackOpen"); if (o) o.onclick = () => act("sfx-open", { pack: st.pack });
        running = false; stop = false; const g = $("#mPackGo"); if (g) g.textContent = "Make the pack";
        void dir;
      };
    });
  }
  // Pads on the keyboard while the board is open.
  document.addEventListener("keydown", (e) => {
    if (!isOpen() || page !== "chat" || e.ctrlKey || e.metaKey || e.altKey || !$("#modal").hidden) return;
    if (e.target.closest && e.target.closest("input, textarea, select, [contenteditable]")) return;
    if (e.key === "Escape") { if (lastPlay) lastPlay.pause(); return; }
    const s = SOUNDS.find((x) => x.key && x.key === e.key.toLowerCase());
    if (s && !e.repeat) { e.preventDefault(); fire(s.id, e.shiftKey); }
  });

  // Character editor: the effect list.
  function fxOptions(cur) {
    const c = parseFx(cur), name = c ? c.preset || "custom" : "";
    let html = `<option value="">No effect</option>` + Object.entries(PRESETS).filter(([k]) => k !== "none").map(([k, [n]]) => `<option value="${esc(JSON.stringify({ ...FX0, ...PRESETS[k][1], preset: k }))}">${esc(n)}</option>`).join("");
    html += Object.entries(custom).map(([n, f]) => `<option value="${esc(JSON.stringify({ ...FX0, ...f, preset: n }))}">★ ${esc(n)}</option>`).join("");
    if (c && !PRESETS[name] && !custom[name]) html += `<option value="${esc(JSON.stringify(c))}">${esc(name === "custom" ? "Custom (from the Sound board)" : name)}</option>`;
    return html;
  }
  function fxSelectValue(sel, cur) {
    const c = parseFx(cur);
    if (!c) { sel.value = ""; return; }
    const name = c.preset || "custom";
    for (const o of sel.options) { const p = parseFx(o.value); if (p && (p.preset || "custom") === name) { sel.value = o.value; return; } }
  }
  async function preview(fxStr, sel) {
    const f = parseFx(fxStr) || {};
    const d = await makeTake("laugh", { src: "synth", synth: synthFor(sel), fx: f, variation: 0.2, intensity: 0.6, length: 1 });
    playData(d);
  }

  return { toggle, isOpen, draw, fxForItem, attachLive, chatClip, playData, TAGS, TURBO, gameSoundsOn, parseFx, fxOptions, fxSelectValue, preview, makeTake, synth, RECIPES, VOICES, applyFx, wav };
})();
