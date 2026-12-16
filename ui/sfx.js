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
  // Glottal pulse. Louder (effort) = a sharper closing, so a brighter, harder voice.
  function rosen(p, tp, tn) { return p < tp ? 0.5 * (1 - Math.cos((Math.PI * p) / tp)) : p < tp + tn ? Math.cos((Math.PI / 2) * ((p - tp) / tn)) : 0; }
  function synth(segs, v, seed, effort = 0.6) {
    const r = rng(seed);
    const total = segs.reduce((s, g) => s + g.dur + (g.gap || 0), 0) + 0.12;
    const out = new Float32Array(Math.ceil(total * SR));
    const res = [0, 1, 2, 3].map(() => ({ y1: 0, y2: 0, a0: 0, b1: 0, b2: 0, g: 0 }));
    let phase = 0, prevG = 0, per = 0, jit = 1, shim = 1, idx = 0, drift = 0;
    const tp = 0.46 - 0.1 * effort, tn = 0.24 - 0.14 * effort;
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
        f0 = clamp(f0 * jit * (1 + drift), 30, 1400);
        phase += f0 / SR;
        if (phase >= 1) {
          phase -= 1; per++;
          jit = 1 + (r() - 0.5) * (0.02 + rough * 0.14);
          drift = drift * 0.985 + (r() - 0.5) * 0.004;   // slow wander, like a real voice
          shim = 1 - r() * (0.08 + rough * 0.45);
          if (rough > 0.3 && per % 2) shim *= 1 - (rough - 0.3) * 1.1;   // period doubling: a growl
        }
        const gl = rosen(phase, tp, tn), dg = ((gl - prevG) * SR) / f0 / 10;
        prevG = gl;
        const voiced = val(g.voiced ?? 1, t);
        let e = Math.min(1, ts / att) * Math.min(1, (g.dur - ts) / rel);
        e = e <= 0 ? 0 : e * e * (3 - 2 * e);
        // breath at the start and end of a voiced sound (people don't switch on like a buzzer)
        const noise = val(g.noise ?? 0.1, t) + v.breath * 0.35 * voiced + (voiced > 0.3 ? 0.35 * (1 - e) * (1 - e) : 0);
        const nz = r() * 2 - 1, mod = voiced > 0.3 ? 0.55 + 0.45 * gl : 1;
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


  // ---------- DSP: a voice changer (pitch and body size apart, like a real voice changer) ----------
  function fft(re, im, inv) {
    const n = re.length;
    for (let i = 1, j = 0; i < n; i++) {
      let bit = n >> 1;
      for (; j & bit; bit >>= 1) j ^= bit;
      j ^= bit;
      if (i < j) { let t = re[i]; re[i] = re[j]; re[j] = t; t = im[i]; im[i] = im[j]; im[j] = t; }
    }
    for (let len = 2; len <= n; len <<= 1) {
      const ang = ((inv ? 2 : -2) * Math.PI) / len, wr = Math.cos(ang), wi = Math.sin(ang), h = len >> 1;
      for (let i = 0; i < n; i += len) {
        let cr = 1, ci = 0;
        for (let k = 0; k < h; k++) {
          const a = i + k, b = a + h, tr = re[b] * cr - im[b] * ci, ti = re[b] * ci + im[b] * cr;
          re[b] = re[a] - tr; im[b] = im[a] - ti; re[a] += tr; im[a] += ti;
          const nr = cr * wr - ci * wi; ci = cr * wi + ci * wr; cr = nr;
        }
      }
    }
    if (inv) for (let i = 0; i < n; i++) { re[i] /= n; im[i] /= n; }
  }
  // Phase vocoder: shifts the pitch (harmonics) and the body size (formants, from the
  // spectral envelope) separately, changes speed without changing pitch, and can whisper
  // (noise through the voice's own envelope) or growl (an octave below, underneath).
  function voiceChange(x, o) {
    const p = Math.pow(2, (o.pitch || 0) / 12), s = o.size || 1, speed = o.speed || 1, wh = clamp(o.whisper || 0, 0, 1), sub = clamp(o.growl || 0, 0, 1);
    if (Math.abs(p - 1) < 0.002 && Math.abs(s - 1) < 0.005 && Math.abs(speed - 1) < 0.005 && wh < 0.01 && sub < 0.01) return x;
    const N = 2048, H = 512, half = N / 2, Hs = Math.max(64, Math.round(H / speed)), L = 36;
    const win = new Float64Array(N);
    for (let i = 0; i < N; i++) win[i] = 0.5 - 0.5 * Math.cos((2 * Math.PI * i) / N);
    const frames = Math.ceil(x.length / H) + 3, outLen = frames * Hs + N;
    const out = new Float64Array(outLen), wsum = new Float64Array(outLen);
    const lastPh = new Float64Array(half + 1), sumPh = new Float64Array(half + 1), sumSub = new Float64Array(half + 1);
    const re = new Float64Array(N), im = new Float64Array(N), cre = new Float64Array(N), cim = new Float64Array(N);
    const mag = new Float64Array(half + 1), frq = new Float64Array(half + 1), env = new Float64Array(half + 1);
    const sM = new Float64Array(half + 1), sF = new Float64Array(half + 1), uM = new Float64Array(half + 1), uF = new Float64Array(half + 1);
    const r = rng(4242), expct = (2 * Math.PI * H) / N, step = (2 * Math.PI * Hs) / N;
    const envAt = (q) => { if (q >= half) return 0; const i = Math.floor(q), f = q - i; return env[i] * (1 - f) + env[Math.min(half, i + 1)] * f; };
    for (let f = 0; f < frames; f++) {
      const pos = f * H - half;
      for (let i = 0; i < N; i++) { const k = pos + i; re[i] = (k >= 0 && k < x.length ? x[k] : 0) * win[i]; im[i] = 0; }
      fft(re, im, false);
      for (let k = 0; k <= half; k++) {
        const m = Math.hypot(re[k], im[k]), ph = Math.atan2(im[k], re[k]);
        let d = ph - lastPh[k] - k * expct; lastPh[k] = ph;
        d -= 2 * Math.PI * Math.round(d / (2 * Math.PI));
        mag[k] = m; frq[k] = k + d / expct;
      }
      // spectral envelope (cepstral smoothing): where the formants are
      for (let i = 0; i < N; i++) { cre[i] = Math.log(mag[i <= half ? i : N - i] + 1e-7); cim[i] = 0; }
      fft(cre, cim, false);
      for (let i = L; i <= N - L; i++) { cre[i] = 0; cim[i] = 0; }
      fft(cre, cim, true);
      for (let k = 0; k <= half; k++) env[k] = Math.exp(cre[k]);
      sM.fill(0); sF.fill(0); uM.fill(0); uF.fill(0);
      for (let k = 0; k <= half; k++) {
        const fine = mag[k] / (env[k] + 1e-9), j = Math.round(k * p);
        if (j <= half) { sM[j] += fine; sF[j] = frq[k] * p; }
        if (sub > 0.01) { const j2 = Math.round(k * p * 0.5); if (j2 <= half) { uM[j2] += fine; uF[j2] = frq[k] * p * 0.5; } }
      }
      for (let j = 0; j <= half; j++) {
        const e = envAt(j / s);
        sumPh[j] += sF[j] * step;
        let a = sM[j] * e * (1 - wh * 0.9), R = a * Math.cos(sumPh[j]), I = a * Math.sin(sumPh[j]);
        if (sub > 0.01) { sumSub[j] += uF[j] * step; const b = uM[j] * e * sub * 0.9; R += b * Math.cos(sumSub[j]); I += b * Math.sin(sumSub[j]); }
        if (wh > 0.01) { const w = e * wh * 0.55, th = r() * 2 * Math.PI; R += w * Math.cos(th); I += w * Math.sin(th); }
        re[j] = R; im[j] = I;
      }
      im[0] = 0; im[half] = 0;
      for (let j = 1; j < half; j++) { re[N - j] = re[j]; im[N - j] = -im[j]; }
      fft(re, im, true);
      const o0 = f * Hs;
      for (let i = 0; i < N; i++) { out[o0 + i] += re[i] * win[i]; wsum[o0 + i] += win[i] * win[i]; }
    }
    let wmax = 0;
    for (let i = 0; i < outLen; i++) wmax = Math.max(wmax, wsum[i]);
    const n = Math.round(x.length / speed), y = new Float32Array(n);
    for (let i = 0; i < n; i++) { const k = i + half; y[i] = k < outLen ? out[k] / Math.max(wsum[k], wmax * 0.1) : 0; }
    return y;
  }
  // Rasp: a rattle of breath that follows the voice (old, sick, monster, witch).
  function rasp(x, amt, seed) {
    if (amt < 0.01) return x;
    const r = rng(seed), y = new Float32Array(x.length);
    const res = (f, bw) => { const rr = Math.exp((-Math.PI * bw) / SR); return { b1: 2 * rr * Math.cos((2 * Math.PI * f) / SR), b2: -rr * rr, a0: 1 - rr, y1: 0, y2: 0 }; };
    const f1 = res(1700, 900), f2 = res(3600, 1800);
    let env = 0, pk = 0;
    for (let i = 0; i < x.length; i++) pk = Math.max(pk, Math.abs(x[i]));
    for (let i = 0; i < x.length; i++) {
      const a = Math.abs(x[i]); env += (a - env) * (a > env ? 0.02 : 0.0015);
      const n = r() * 2 - 1;
      let o1 = f1.a0 * n + f1.b1 * f1.y1 + f1.b2 * f1.y2; f1.y2 = f1.y1; f1.y1 = o1;
      let o2 = f2.a0 * n + f2.b1 * f2.y1 + f2.b2 * f2.y2; f2.y2 = f2.y1; f2.y1 = o2;
      const flutter = 0.55 + 0.45 * Math.sin((2 * Math.PI * 47 * i) / SR + Math.sin(i / 900) * 3);
      y[i] = x[i] + amt * 3.2 * env * (o1 + o2) * flutter * (pk ? 1 / pk : 1);
    }
    return y;
  }
  // ---------- enhance: clean-up and polish ----------
  // Noise reduction: learn the background hiss from the quietest moments and take it out.
  function denoise(x, amt) {
    if (amt < 0.01 || x.length < 4096) return x;
    const N = 2048, H = 512, half = N / 2, frames = Math.ceil(x.length / H) + 3;
    const win = new Float64Array(N);
    for (let i = 0; i < N; i++) win[i] = 0.5 - 0.5 * Math.cos((2 * Math.PI * i) / N);
    const specs = [];
    const re = new Float64Array(N), im = new Float64Array(N);
    for (let f = 0; f < frames; f++) {
      const pos = f * H - half;
      for (let i = 0; i < N; i++) { const k = pos + i; re[i] = (k >= 0 && k < x.length ? x[k] : 0) * win[i]; im[i] = 0; }
      fft(re, im, false);
      specs.push([re.slice(0, half + 1), im.slice(0, half + 1)]);
    }
    // per-bin noise level: the 15th percentile over time
    const noise = new Float64Array(half + 1), col = new Float64Array(frames);
    for (let k = 0; k <= half; k++) {
      for (let f = 0; f < frames; f++) col[f] = Math.hypot(specs[f][0][k], specs[f][1][k]);
      const sorted = Array.from(col).sort((a, b) => a - b);
      noise[k] = sorted[Math.floor(frames * 0.15)];
    }
    const out = new Float64Array(frames * H + N), wsum = new Float64Array(frames * H + N), over = 1 + amt * 2.5, floor = 0.12 - amt * 0.09;
    for (let f = 0; f < frames; f++) {
      const [sr, si] = specs[f];
      for (let k = 0; k <= half; k++) {
        const m = Math.hypot(sr[k], si[k]), g = m > 1e-9 ? Math.max(floor, 1 - (over * noise[k]) / m) : 0;
        re[k] = sr[k] * g; im[k] = si[k] * g;
      }
      for (let k = 1; k < half; k++) { re[N - k] = re[k]; im[N - k] = -im[k]; }
      fft(re, im, true);
      const o0 = f * H;
      for (let i = 0; i < N; i++) { out[o0 + i] += re[i] * win[i]; wsum[o0 + i] += win[i] * win[i]; }
    }
    const y = new Float32Array(x.length);
    for (let i = 0; i < x.length; i++) { const k = i + half; y[i] = out[k] / Math.max(wsum[k], 0.1); }
    return y;
  }
  // Noise gate: silence between sounds (breaths, room) is pulled down smoothly.
  function gate(x, amt) {
    if (amt < 0.01) return x;
    let pk = 0;
    for (let i = 0; i < x.length; i++) pk = Math.max(pk, Math.abs(x[i]));
    const th = pk * Math.pow(10, (-46 + amt * 30) / 20), y = new Float32Array(x.length);
    let env = 0, g = 1;
    for (let i = 0; i < x.length; i++) {
      const a = Math.abs(x[i]); env += (a - env) * (a > env ? 0.01 : 0.0004);
      const want = env > th ? 1 : 0.03;
      g += (want - g) * (want > g ? 0.01 : 0.0006);
      y[i] = x[i] * g;
    }
    return y;
  }
  // De-esser: tames sharp "s" and hiss.
  function deess(x, amt) {
    if (amt < 0.01) return x;
    const f = 5500, q = 0.7, w = (2 * Math.PI * f) / SR, al = Math.sin(w) / (2 * q), c = Math.cos(w), a0 = 1 + al;
    const b0 = (1 + c) / 2 / a0, b1 = -(1 + c) / a0, b2 = b0, a1 = (-2 * c) / a0, a2 = (1 - al) / a0;
    let x1 = 0, x2 = 0, y1 = 0, y2 = 0, env = 0, envAll = 0;
    const y = new Float32Array(x.length);
    for (let i = 0; i < x.length; i++) {
      const hp = b0 * x[i] + b1 * x1 + b2 * x2 - a1 * y1 - a2 * y2; x2 = x1; x1 = x[i]; y2 = y1; y1 = hp;
      env += (Math.abs(hp) - env) * 0.01; envAll += (Math.abs(x[i]) - envAll) * 0.01;
      const ratio = envAll > 1e-6 ? env / envAll : 0, over = Math.max(0, ratio - (0.45 - amt * 0.25));
      y[i] = x[i] - hp * Math.min(0.9, over * 2.5 * amt);
    }
    return y;
  }
  // Even loudness: the same perceived level for every take (good for game sound packs).
  function loudness(x, target = -16) {
    let s = 0, n = 0;
    for (let i = 0; i < x.length; i += 2) { const v = x[i]; if (Math.abs(v) > 1e-4) { s += v * v; n++; } }
    if (!n) return x;
    const g = Math.pow(10, target / 20) / Math.sqrt(s / n);
    for (let i = 0; i < x.length; i++) { const v = x[i] * g; x[i] = Math.abs(v) < 0.8 ? v : Math.sign(v) * (0.8 + 0.19 * Math.tanh((Math.abs(v) - 0.8) / 0.19)); }   // soft limit
    return x;
  }
  function crush(x, amt) {
    if (amt < 0.01) return x;
    const bits = Math.round(16 - 12 * amt), q = Math.pow(2, bits - 1), hold = 1 + Math.floor(amt * 9), y = new Float32Array(x.length);
    let v = 0;
    for (let i = 0; i < x.length; i++) { if (i % hold === 0) v = Math.round(x[i] * q) / q; y[i] = v; }
    return y;
  }

  // ---------- effects ----------
  const FX0 = { denoise: 0, gate: 0, deess: 0, low: 0, mid: 0, high: 0, warmth: 0, punch: 0, double: 0, even: false,
    pitch: 0, size: 1, speed: 1, whisper: 0, growl: 0, rasp: 0, breath: false, gravel: 0, crush: 0, robot: 0, warble: 0, crowd: 0,
    room: "room", reverb: 0, echo: 0, distance: 0, speaker: "none", tone: 0, reverse: false, volume: 1 };
  const ROOMS = { room: ["Small room", 0.5, 0.5, [0.007, 0.013, 0.021]], bathroom: ["Bathroom", 0.9, 0.05, [0.004, 0.006, 0.009, 0.012, 0.015]],
    hall: ["Big hall", 2.2, 0.3, [0.02, 0.035, 0.05]], cave: ["Cave", 3.4, 0.55, [0.03, 0.07, 0.11, 0.16]], cathedral: ["Cathedral", 5, 0.25, [0.04, 0.07, 0.1]],
    forest: ["Forest / outside", 0.9, 0.8, [0.05, 0.12, 0.2]], tunnel: ["Metal tunnel", 1.7, 0.05, [0.003, 0.006, 0.009, 0.012, 0.018, 0.024]] };
  const SPEAKERS = { none: "None", phone: "Phone call", radio: "Radio", walkie: "Walkie-talkie", megaphone: "Megaphone", helmet: "Helmet / mask", underwater: "Underwater", record: "Old record" };
  // Presets, in groups. Missing values = the defaults (FX0).
  const PRESETS = {
    none: ["None", "", {}],
    orc: ["Orc", "Fantasy", { pitch: -3, size: 0.85, gravel: 0.3, rasp: 0.3, growl: 0.15, reverb: 0.15 }],
    goblin: ["Goblin", "Fantasy", { pitch: 4, size: 1.25, rasp: 0.35, gravel: 0.15 }],
    troll: ["Troll", "Fantasy", { pitch: -6, size: 0.72, growl: 0.4, rasp: 0.4, reverb: 0.2 }],
    dwarf: ["Dwarf", "Fantasy", { pitch: -2, size: 1.1, gravel: 0.25, rasp: 0.15 }],
    elf: ["Elf", "Fantasy", { pitch: 2, size: 1.08, reverb: 0.3, room: "hall", warble: 0.1 }],
    giant: ["Giant", "Fantasy", { pitch: -8, size: 0.65, speed: 0.9, reverb: 0.4, room: "cave" }],
    dragon: ["Dragon", "Fantasy", { pitch: -9, size: 0.6, growl: 0.6, rasp: 0.5, gravel: 0.3, reverb: 0.35, room: "cave" }],
    witch: ["Witch", "Fantasy", { pitch: 3, size: 1.05, rasp: 0.5, whisper: 0.2 }],
    wizard: ["Wizard", "Fantasy", { pitch: -1, reverb: 0.45, room: "cathedral", echo: 0.15 }],
    fairy: ["Fairy", "Fantasy", { pitch: 9, size: 1.4, warble: 0.3, reverb: 0.35, room: "hall" }],
    zombie: ["Zombie", "Horror", { pitch: -3, size: 0.9, rasp: 0.6, growl: 0.3, speed: 0.85, gravel: 0.2 }],
    ghost: ["Ghost", "Horror", { whisper: 0.5, warble: 0.6, reverb: 0.7, room: "cathedral", echo: 0.3 }],
    demon: ["Demon", "Horror", { pitch: -7, size: 0.7, growl: 0.55, gravel: 0.5, reverb: 0.4, crowd: 0.2 }],
    vampire: ["Vampire", "Horror", { pitch: -2, size: 0.95, whisper: 0.15, reverb: 0.35, room: "hall" }],
    possessed: ["Possessed", "Horror", { crowd: 0.5, growl: 0.4, pitch: -4, reverb: 0.3, warble: 0.2 }],
    spirit: ["Whispering spirit", "Horror", { whisper: 1, reverb: 0.6, room: "cathedral", echo: 0.3 }],
    monster: ["Monster", "Horror", { pitch: -6, size: 0.75, growl: 0.5, gravel: 0.5, tone: -0.3 }],
    robot: ["Robot", "Sci-fi", { robot: 0.7, gravel: 0.1, tone: 0.15 }],
    cyborg: ["Cyborg", "Sci-fi", { robot: 0.35, speaker: "helmet", gravel: 0.15 }],
    alien: ["Alien", "Sci-fi", { pitch: 3, size: 1.3, robot: 0.3, warble: 0.5 }],
    ai: ["Computer AI", "Sci-fi", { robot: 0.2, crush: 0.15, echo: 0.15, tone: 0.1 }],
    marine: ["Space marine", "Sci-fi", { speaker: "helmet", gravel: 0.2, pitch: -1 }],
    walkie: ["Walkie-talkie", "Real world", { speaker: "walkie" }], phone: ["Phone call", "Real world", { speaker: "phone" }],
    radio: ["Radio", "Real world", { speaker: "radio" }], megaphone: ["Megaphone", "Real world", { speaker: "megaphone" }],
    far: ["Far away", "Real world", { distance: 0.7, room: "forest", reverb: 0.3 }], underwater: ["Underwater", "Real world", { speaker: "underwater" }],
    cave: ["Cave", "Real world", { room: "cave", reverb: 0.8, echo: 0.4 }], hall: ["Big hall", "Real world", { room: "hall", reverb: 0.6 }],
    bathroom: ["Bathroom", "Real world", { room: "bathroom", reverb: 0.5 }], army: ["Army (crowd)", "Real world", { crowd: 1, reverb: 0.25, room: "hall" }],
    chipmunk: ["Chipmunk", "Fun", { pitch: 9, size: 1.4, speed: 1.15 }], retro: ["Retro 8-bit", "Fun", { crush: 0.75 }],
    slowmo: ["Slow motion", "Fun", { speed: 0.55, pitch: -7 }], tiny: ["Tiny", "Fun", { pitch: 12, size: 1.6 }],
  };
  const pc = (v) => Math.round(v * 100) + "%";
  const fmtDb = (v) => (v > 0 ? "+" : "") + v + " dB";
  const SL = {
    Enhance: [["denoise", "Clean up", 0, 1, 0.05, (v) => (v < 0.02 ? "off" : pc(v))], ["gate", "Gate", 0, 1, 0.05, (v) => (v < 0.02 ? "off" : pc(v))], ["deess", "De-ess", 0, 1, 0.05, (v) => (v < 0.02 ? "off" : pc(v))],
      ["low", "Bass", -12, 12, 1, fmtDb], ["mid", "Mids", -12, 12, 1, fmtDb], ["high", "Treble", -12, 12, 1, fmtDb], ["warmth", "Warmth", 0, 1, 0.05, pc], ["punch", "Punch", 0, 1, 0.05, pc], ["double", "Double", 0, 1, 0.05, pc]],
    Voice: [["pitch", "Pitch", -12, 12, 0.5, (v) => { v = Math.round(v * 2) / 2; return (v > 0 ? "+" : "") + v + " st"; }], ["size", "Body", 0.6, 1.6, 0.01, (v) => (v < 0.9 ? "bigger" : v > 1.12 ? "smaller" : "same")],
      ["speed", "Speed", 0.5, 1.6, 0.01, (v) => v.toFixed(2) + "×"], ["whisper", "Whisper", 0, 1, 0.05, pc], ["growl", "Growl", 0, 1, 0.05, pc], ["rasp", "Rasp", 0, 1, 0.05, pc]],
    Texture: [["gravel", "Gravel", 0, 1, 0.05, pc], ["crush", "8-bit", 0, 1, 0.05, pc], ["robot", "Robot", 0, 1, 0.05, pc], ["warble", "Warble", 0, 1, 0.05, pc],
      ["crowd", "Crowd", 0, 1, 0.05, (v) => (v < 0.05 ? "just one" : 1 + Math.round(v * 5) + " voices")]],
    Space: [["reverb", "Room", 0, 1, 0.05, pc], ["echo", "Echo", 0, 1, 0.05, pc], ["distance", "Distance", 0, 1, 0.05, (v) => (v < 0.05 ? "close" : pc(v))]],
    Mix: [["tone", "Tone", -1, 1, 0.05, (v) => (v < -0.02 ? "darker" : v > 0.02 ? "brighter" : "normal")], ["volume", "Volume", 0, 1.5, 0.05, pc]],
  };
  const ALLSL = Object.values(SL).flat();
  const ENH = new Set(SL.Enhance.map((x) => x[0]).concat(["even"]));
  // One click: a cleaner, fuller, punchier voice at an even level.
  const AUTO_ENHANCE = { denoise: 0.35, gate: 0.25, deess: 0.35, low: 2, mid: 0, high: 3, warmth: 0.25, punch: 0.45, double: 0, even: true };
  function fixFx(f) {
    f = { ...FX0, ...(f || {}) };
    if (f.radio > 0.3 && f.speaker === "none") f.speaker = "radio";   // effects saved by 1.9.0
    delete f.radio;
    if (!ROOMS[f.room]) f.room = "room";
    if (!SPEAKERS[f.speaker]) f.speaker = "none";
    return f;
  }
  // A random effect. wild: 0 = small changes around the deck's own effect, 1 = anything goes.
  function randomFx(base, wild, r = Math.random) {
    const f = fixFx(base);
    if (wild > 0.5 && r() < 0.5) {
      const keys = Object.keys(PRESETS).filter((k) => k !== "none");
      Object.assign(f, FX0, PRESETS[keys[Math.floor(r() * keys.length)]][2]);
      f.preset = "";
    }
    const j = (k, a, b, amt) => (f[k] = clamp(f[k] + (r() * 2 - 1) * amt * (b - a), a, b));
    const amt = 0.08 + wild * 0.35;
    for (const [k, , a, b] of ALLSL) if (k !== "volume" && !ENH.has(k)) j(k, a, b, k === "pitch" || k === "size" || k === "speed" ? amt : amt * (f[k] > 0.02 || r() < wild * 0.3 ? 1 : 0));
    if (r() < wild * 0.25) f.speaker = pick(r, Object.keys(SPEAKERS));
    if (r() < wild * 0.35) f.room = pick(r, Object.keys(ROOMS));
    f.breath = r() < 0.3 ? !f.breath : f.breath;
    return f;
  }
  function driveCurve(k) {
    const n = 1024, c = new Float32Array(n), a = 1 + k * 30;
    for (let i = 0; i < n; i++) { const x = (i / (n - 1)) * 2 - 1; c[i] = Math.tanh(a * x) / Math.tanh(a); }
    return c;
  }
  const impCache = {};
  function impulse(c, room) {
    const key = room + c.sampleRate;
    const [, secs, damp, early] = ROOMS[room] || ROOMS.room;
    if (impCache[key] && impCache[key].sampleRate === c.sampleRate) { const b = c.createBuffer(2, impCache[key].length, c.sampleRate); for (let ch = 0; ch < 2; ch++) b.copyToChannel(impCache[key].data[ch], ch); return b; }
    const len = Math.floor(c.sampleRate * secs), b = c.createBuffer(2, len, c.sampleRate), r = rng(7), data = [];
    for (let ch = 0; ch < 2; ch++) {
      const d = b.getChannelData(ch);
      let y = 0;
      for (let i = 0; i < len; i++) {
        const t = i / len, k = 1 - damp * t * 0.95;   // the tail gets darker as it dies away
        y += (r() * 2 - 1 - y) * clamp(k, 0.02, 1);
        d[i] = y * Math.pow(10, (-3 * t)) ;
      }
      early.forEach((tm, n) => { const i = Math.floor(tm * c.sampleRate * (1 + ch * 0.07)); if (i < len) d[i] += (0.8 - n * 0.1) * (n % 2 ? -1 : 1); });
      data.push(d.slice());
    }
    impCache[key] = { sampleRate: c.sampleRate, length: len, data };
    return b;
  }
  function tailOf(f) { return Math.min(6, 0.1 + (f.echo > 0.01 ? 1.4 + f.echo * 1.6 : 0) + (f.reverb > 0.01 || f.distance > 0.01 ? ROOMS[f.room][1] : 0)); }
  // Effects after the voice changer, as an audio graph (rendered offline).
  function chain(c, input, f) {
    const starts = [];
    let node = input;
    const link = (n) => { node.connect(n); node = n; return n; };
    const bq = (type, freq, q, gain) => { const b = c.createBiquadFilter(); b.type = type; b.frequency.value = freq; if (q) b.Q.value = q; if (gain) b.gain.value = gain; return b; };
    const shaper = (k) => { const w = c.createWaveShaper(); w.curve = driveCurve(k); w.oversample = "4x"; return w; };
    // enhance first: EQ, warmth, punch
    link(bq("highpass", 70, 0.7));   // rumble out
    if (Math.abs(f.low) > 0.4) link(bq("lowshelf", 140, 0, f.low));
    if (Math.abs(f.mid) > 0.4) link(bq("peaking", 1100, 0.8, f.mid));
    if (Math.abs(f.high) > 0.4) link(bq("highshelf", 5000, 0, f.high));
    if (f.warmth > 0.01) {
      link(bq("lowshelf", 260, 0, f.warmth * 4)); link(bq("highshelf", 9000, 0, -f.warmth * 3));
      const pre = c.createGain(); pre.gain.value = 1 + f.warmth * 1.5; link(pre); link(shaper(f.warmth * 0.12));
      const post = c.createGain(); post.gain.value = 1 / (1 + f.warmth * 1.2); link(post);
    }
    if (f.punch > 0.01) {
      const k = c.createDynamicsCompressor();
      k.threshold.value = -12 - f.punch * 26; k.ratio.value = 2 + f.punch * 6; k.knee.value = 8; k.attack.value = 0.004 + (1 - f.punch) * 0.01; k.release.value = 0.12;
      link(k);
      const mk = c.createGain(); mk.gain.value = Math.pow(10, (f.punch * 10) / 20); link(mk);
    }
    if (f.gravel > 0.01) {
      const pre = c.createGain(); pre.gain.value = 1 + f.gravel * 4; link(pre); link(shaper(f.gravel));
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
    if (f.warble > 0.01 || f.speaker === "underwater") {
      const w = Math.max(f.warble, f.speaker === "underwater" ? 0.7 : 0);
      const d = c.createDelay(0.05), lfo = c.createOscillator(), lg = c.createGain();
      d.delayTime.value = 0.012; lfo.frequency.value = 4 + w * 3; lg.gain.value = 0.0015 + w * 0.005;
      lfo.connect(lg); lg.connect(d.delayTime); starts.push(lfo); link(d);
    }
    switch (f.speaker) {
      case "phone": link(bq("highpass", 400, 0.7)); link(bq("lowpass", 3200, 0.7)); link(shaper(0.25)); break;
      case "radio": link(bq("highpass", 320, 0.9)); link(bq("lowpass", 3800, 0.9)); link(bq("peaking", 1500, 1, 4)); link(shaper(0.4)); break;
      case "walkie": link(bq("highpass", 550, 1.2)); link(bq("lowpass", 2700, 1.2)); link(bq("peaking", 1800, 1.4, 8)); link(shaper(0.75)); break;
      case "megaphone": link(bq("highpass", 650, 1)); link(bq("lowpass", 4200, 1)); link(bq("peaking", 1800, 1.2, 10)); link(shaper(0.85)); break;
      case "helmet": {
        const d = c.createDelay(0.02), fb = c.createGain(), mix = c.createGain();
        d.delayTime.value = 0.0013; fb.gain.value = 0.55; node.connect(mix); node.connect(d); d.connect(fb); fb.connect(d); d.connect(mix); node = mix;
        link(bq("peaking", 900, 1.5, 7)); link(bq("lowpass", 3200, 0.8)); break;
      }
      case "underwater": link(bq("lowpass", 520, 3)); link(bq("peaking", 300, 1, 6)); break;
      case "record": link(bq("highpass", 260, 0.8)); link(bq("lowpass", 3000, 0.8)); link(bq("peaking", 1200, 0.8, 3)); link(shaper(0.2)); break;
    }
    if (f.tone < -0.02) link(bq("lowpass", 12000 * Math.pow(500 / 12000, -f.tone), 0.7));
    else if (f.tone > 0.02) { link(bq("highpass", 40 * Math.pow(600 / 40, f.tone), 0.7)); link(bq("highshelf", 3500, 0, 6 * f.tone)); }
    if (f.distance > 0.01) link(bq("lowpass", 1400 + 15000 * Math.pow(1 - f.distance, 2), 0.7));
    const out = c.createGain(), dry = c.createGain();
    node.connect(dry); dry.connect(out);
    dry.gain.value = 1 - f.distance * 0.7;
    if (f.echo > 0.01) {
      const d = c.createDelay(2), fb = c.createGain(), wet = c.createGain(), lp = bq("lowpass", 3500);
      d.delayTime.value = 0.18 + f.echo * 0.25; fb.gain.value = 0.25 + f.echo * 0.4; wet.gain.value = 0.3 + f.echo * 0.4;
      node.connect(d); d.connect(lp); lp.connect(fb); fb.connect(d); lp.connect(wet); wet.connect(out);
    }
    const rv = clamp(f.reverb + f.distance * 0.6, 0, 1);
    if (rv > 0.01) {
      const cv = c.createConvolver(), wet = c.createGain();
      cv.buffer = impulse(c, f.room); wet.gain.value = rv * 0.8; dry.gain.value *= 1 - rv * 0.4;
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
  // Every effect on a sound (Float32Array, 44.1 kHz). extraSemis: the take's random variation.
  async function applyFx(data, fx, extraSemis = 0, seed = 1) {
    const f = fixFx(fx);
    let x = deess(gate(denoise(data, f.denoise), f.gate), f.deess);
    if (f.reverse) x = x.slice().reverse();
    x = voiceChange(x, { pitch: f.pitch + extraSemis, size: f.size, speed: f.speed, whisper: f.whisper, growl: f.growl });
    x = rasp(x, f.rasp, seed);
    if (f.breath) {
      const inh = normalize(synth([S(0.38, { vowel: [[0, "a"], [1, "uh"]], voiced: 0, noise: 1, amp: [[0, 0.3], [1, 0.8]], att: 0.2, rel: 0.04 })], { pitch: 150, size: f.size, rough: 0, breath: 0 }, seed), 0.22);
      let pk = 0; for (let i = 0; i < x.length; i++) pk = Math.max(pk, Math.abs(x[i]));
      const y = new Float32Array(inh.length + Math.round(SR * 0.05) + x.length);
      for (let i = 0; i < inh.length; i++) y[i] = inh[i] * (pk || 1);
      y.set(x, inh.length + Math.round(SR * 0.05)); x = y;
    }
    const crowdN = f.crowd > 0.04 ? Math.round(f.crowd * 5) : 0;
    const len = Math.ceil((x.length / SR + tailOf(f) + (crowdN ? 0.08 : 0)) * SR);
    const oc = new OfflineAudioContext(1, len, SR);
    const b = oc.createBuffer(1, x.length, SR); b.copyToChannel(x, 0);
    const mix = oc.createGain();
    const srcs = [];
    const add = (rate, at, gain) => { const s = oc.createBufferSource(), g = oc.createGain(); s.buffer = b; s.playbackRate.value = rate; g.gain.value = gain; s.connect(g); g.connect(mix); srcs.push([s, at]); };
    add(1, 0, 1);
    if (f.double > 0.02) { add(Math.pow(2, 0.09 / 12), 0.017, f.double * 0.7); add(Math.pow(2, -0.08 / 12), 0.026, f.double * 0.55); }   // a tight double: fuller, like two takes
    const r = rng(seed + 9);
    for (let k = 0; k < crowdN; k++) add(Math.pow(2, ((r() * 2 - 1) * (0.2 + 0.3 * r())) / 12), 0.012 + r() * 0.05, 0.75);   // other voices, a little off
    const ch = chain(oc, mix, f);
    ch.out.connect(oc.destination); ch.starts.forEach((o) => o.start(0)); srcs.forEach(([s, at]) => s.start(at));
    const res = await oc.startRendering();
    let out = crush(res.getChannelData(0).slice(), f.crush);
    out = trim(out, true);
    if (f.even) { out = loudness(out, -16 + 6 * (Math.min(1.5, f.volume) - 1) - f.distance * 7); return out; }
    return normalize(out, 0.9 * Math.min(1, f.volume) * (1 - f.distance * 0.55));
  }
  const fxActive = (f) => { f = fixFx(f); return Object.keys(FX0).some((k) => (typeof FX0[k] === "number" ? Math.abs(f[k] - FX0[k]) > 0.01 : f[k] !== FX0[k] && !(k === "room" && f.reverb < 0.01 && f.distance < 0.01))); };

  // ---------- sounds from speaking voices, recordings, and Mynah's voice changer ----------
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
  const hdr = () => ({ "X-AICM-Token": TOKEN, "Content-Type": "application/json" });
  async function errOf(resp, m) { try { m = (await resp.json()).error || m; } catch {} return new Error(m); }
  async function speakWith(sel, text, style) {
    let resp;
    if (sel.startsWith("mynah:")) {
      if (!(await voiceReady(sel))) throw new Error("Mynah's voice isn't ready");
      resp = await fetch("/api/voice/speak", { method: "POST", headers: hdr(), body: JSON.stringify({ text, voice: sel.slice(6), style, speed: 1 }) });
    } else if (sel.startsWith("win:")) {
      resp = await fetch("/api/voice/win-wav", { method: "POST", headers: hdr(), body: JSON.stringify({ text, voice: sel.slice(4), speed: 1 }) });
    } else throw new Error("Pick a voice");
    if (!resp.ok) throw await errOf(resp, "The voice couldn't make that sound.");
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
  const canRevoice = () => !!(voice.info && voice.info.canConvert);
  const revoiceCache = new WeakMap();
  // Mynah's voice changer: the same sound (its timing and feeling) in a cloned voice.
  async function revoice(d, name, cache) {
    if (cache) { const m = revoiceCache.get(d); if (m && m[name]) return m[name]; }
    if (!(await voiceReady("mynah:" + name))) throw new Error("Mynah's voice isn't ready");
    const p = (async () => {
      const resp = await fetch("/api/voice/convert?voice=" + encodeURIComponent(name), { method: "POST", headers: { "X-AICM-Token": TOKEN, "Content-Type": "audio/wav" }, body: wav(d) });
      if (!resp.ok) throw await errOf(resp, "Mynah couldn't change the voice.");
      return normalize(trim(await decodeMono(await resp.arrayBuffer())), 0.9);
    })();
    if (cache) { const m = revoiceCache.get(d) || {}; m[name] = p; revoiceCache.set(d, m); p.catch(() => delete m[name]); }
    return p;
  }
  // Your own recordings and sound files, kept in the browser's storage for this app.
  const clips = [];
  let db = null;
  function openDb() {
    if (db) return db;
    db = new Promise((res, rej) => { const q = indexedDB.open("aicm-sfx", 1); q.onupgradeneeded = () => q.result.createObjectStore("clips", { keyPath: "id" }); q.onsuccess = () => res(q.result); q.onerror = () => rej(q.error); });
    return db;
  }
  async function dbDo(mode, fn) { const d = await openDb(); return new Promise((res, rej) => { const t = d.transaction("clips", mode), s = t.objectStore("clips"); const q = fn(s); t.oncomplete = () => res(q && q.result); t.onerror = () => rej(t.error); }); }
  async function loadClips() {
    try { const all = (await dbDo("readonly", (s) => s.getAll())) || []; clips.splice(0, clips.length, ...all.sort((a, b) => a.at - b.at)); } catch (e) { console.error(e); }
  }
  async function addClip(name, data) {
    const c = { id: "c" + Date.now() + Math.floor(Math.random() * 1e4), name: String(name).slice(0, 40), data: trim(normalize(data, 0.9)), at: Date.now() };
    clips.push(c);
    try { await dbDo("readwrite", (s) => s.put(c)); } catch (e) { console.error(e); }
    return c;
  }
  async function removeClip(id) { const i = clips.findIndex((c) => c.id === id); if (i >= 0) clips.splice(i, 1); try { await dbDo("readwrite", (s) => s.delete(id)); } catch {} }

  // ---------- two decks (A and B), each with its own voice and effect ----------
  const DECK0 = () => ({ src: "synth", voice: "man", synth: { ...VOICES.man }, intensity: 0.6, length: 1, variation: 0.35, fx: { ...FX0 }, preset: "none", revoice: "",
    jam: { group: "all", wild: 0.4, gap: 0.6, randomFx: true } });
  const saved = (() => { try { return JSON.parse(localStorage.getItem("sfxState") || "{}"); } catch { return {}; } })();
  const st = { cur: 0, pack: saved.pack || "My game", chatSrc: saved.chatSrc || "voice", decks: [] };
  if (Array.isArray(saved.decks) && saved.decks.length === 2) st.decks = saved.decks.map((d) => ({ ...DECK0(), ...d, jam: { ...DECK0().jam, ...(d.jam || {}) } }));
  else {   // 1.9.0 kept one set of settings
    const a = { ...DECK0() };
    for (const k of ["src", "voice", "synth", "intensity", "length", "variation", "fx", "preset"]) if (saved[k] !== undefined) a[k] = saved[k];
    st.decks = [a, { ...DECK0(), voice: "brute", synth: { ...VOICES.brute }, fx: fixFx(PRESETS.orc[2]), preset: "orc" }];
  }
  st.decks.forEach((d) => (d.fx = fixFx(d.fx)));
  st.layer = { on: false, balance: 0.5, offset: 0, ...(saved.layer || {}) };
  st.cur = saved.cur === 1 ? 1 : 0;
  const D = () => st.decks[st.cur];
  const save = () => { try { localStorage.setItem("sfxState", JSON.stringify(st)); } catch {} };
  let custom = (() => { try { return JSON.parse(localStorage.getItem("sfxCustom") || "{}"); } catch { return {}; } })();
  const saveCustom = () => { try { localStorage.setItem("sfxCustom", JSON.stringify(custom)); } catch {} };
  let voiceFx = (() => { try { return JSON.parse(localStorage.getItem("voiceFx") || "{}"); } catch { return {}; } })();
  const saveVoiceFx = () => { try { localStorage.setItem("voiceFx", JSON.stringify(voiceFx)); } catch {} };
  const takes = [];   // this session's takes, newest first

  // One take of a sound. o: deck (default the open one), fx, src, text, force, clip…
  async function makeTake(id, o = {}) {
    const d = o.deck || D();
    const seed = (Math.random() * 1e9) | 0, r = rng(seed);
    const src = o.src || d.src, fx = o.fx || d.fx, vr = o.variation ?? d.variation;
    const I = clamp((o.intensity ?? d.intensity) + (r() - 0.5) * vr * 0.3, 0, 1), L = o.length ?? d.length;
    let raw;
    if (!o.clip && src === "rec") {
      if (!clips.length) throw new Error(`Voice ${"AB"[st.decks.indexOf(d)] || ""} has no recordings yet`);
      o = { ...o, clip: clips[Math.floor(r() * clips.length)] };
    }
    if (o.clip) raw = o.clip.data;
    else if (src === "synth") {
      const v = { ...(o.synth || d.synth) };
      v.pitch *= 1 + (r() - 0.5) * vr * 0.12;
      raw = synth((RECIPES[id] || RECIPES.grunt)(I, L, r), v, seed, I);
    } else raw = await ttsTake(src, id, o.text, I, o.force, r);
    const rv = o.revoice !== undefined ? o.revoice : d.revoice;
    if (rv && canRevoice()) raw = await revoice(raw, rv, src !== "synth" || !!o.clip);
    return applyFx(raw, fx, (r() * 2 - 1) * vr * 2, seed);
  }

  // Layer A + B: the same sound from both decks, mixed into one (a human yell over a monster growl…).
  async function layerTake(id, o = {}) {
    const L = st.layer;
    const [a, b] = await Promise.all([0, 1].map((k) => makeTake(id, { ...o, deck: st.decks[k], fx: o.fxs ? o.fxs[k] : undefined })));
    const off = Math.round(Math.abs(L.offset) * SR), ga = Math.min(1, 2 * (1 - L.balance)), gb = Math.min(1, 2 * L.balance);
    const oa = L.offset < 0 ? off : 0, ob = L.offset > 0 ? off : 0;
    const out = new Float32Array(Math.max(a.length + oa, b.length + ob));
    for (let i = 0; i < a.length; i++) out[i + oa] += a[i] * ga;
    for (let i = 0; i < b.length; i++) out[i + ob] += b[i] * gb;
    return (o.fxs ? o.fxs[0] : st.decks[0].fx).even || st.decks[1].fx.even ? loudness(out) : normalize(out, 0.9);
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
  function fxLabel(d, fx) {
    if (fx && fx.preset === "") return "random effect";
    const p = (fx && fx.preset) || d.preset;
    if (!p || p === "custom") return fxActive(fx || d.fx) ? "custom effect" : "";
    if (p.startsWith("custom:")) return p.slice(7);
    return PRESETS[p] ? (p === "none" ? "" : PRESETS[p][0]) : p;
  }
  function srcName(d, src) {
    src = src || d.src;
    if (src === "synth") return (VOICES[d.voice] || {}).label || "Synth";
    if (src === "rec") return "Recording";
    return src.replace(/^\w+:/, "").replace(/^Microsoft\s+/, "").replace(/\s*-\s*.*$/, "");
  }

  // ---------- chat ----------
  function parseFx(s) { if (!s) return null; if (typeof s === "object") return s; try { const o = JSON.parse(s); return o && typeof o === "object" ? o : null; } catch { return null; } }
  const gameSoundsOn = () => { const o = chatOpts(); return !!o.gameSounds && !o.noSounds; };
  // The effect for a piece read in chat: its character's, else the voice's own.
  function fxForItem(it) {
    let id = it.who !== undefined ? idForName(it.who) : undefined;
    if (id === undefined && chat.cur) {
      id = castOf().find((x) => voiceForChar(x) === it.sel);
      if (id === undefined && it.sel === currentVoice()) id = chat.cur.character || "";
    }
    const ch = id ? charById(id) : null;
    const f = (ch && parseFx(ch.fx)) || voiceFx[it.sel] || null;
    return f && f.preset !== "none" && fxActive(f) ? f : null;
  }
  // A chat line (WAV from Mynah or Windows) through a character's effect.
  async function renderVoice(ab, fx) { return applyFx(trim(await decodeMono(ab)), fx, 0, 1); }
  function synthFor(sel) {
    const n = String(sel || "").toLowerCase();
    if (/zira|hazel|susan|jenny|aria|eva|linda|heera|helena|hortense|elsa|sabina|haruka|huihui|female|woman|girl|her\b/.test(n)) return VOICES.woman;
    if (/kid|child|boy/.test(n)) return VOICES.kid;
    return VOICES.man;
  }
  // A sound tag in a chat reply ("grunt", "evil laugh"…), ready to play.
  async function chatClip(tag, sel, fx) {
    const id = TAGS[String(tag).toLowerCase()] || "grunt";
    const useVoice = st.chatSrc === "voice" && sel && sel.startsWith("mynah:") && voice.info && voice.info.running;
    const o = { fx: fx || {}, intensity: 0.65, length: 1, variation: 0.3, revoice: "", deck: DECK0() };
    if (useVoice) { try { return await makeTake(id, { ...o, src: sel }); } catch {} }
    return makeTake(id, { ...o, src: "synth", synth: synthFor(sel) });
  }

  // ---------- auto-play: random sounds with random effects, made ahead while one plays ----------
  const jams = [0, 1].map(() => ({ on: false, queue: [], filling: false, waiting: false, now: null, player: null, timer: 0 }));
  function jamPool(d) {
    if (d.src === "rec") return clips.map((c) => ({ id: "rec", clip: c }));
    const g = d.jam.group;
    const list = g === "all" ? SOUNDS : g === "last" ? SOUNDS.filter((s) => s.id === (d.last || "grunt")) : SOUNDS.filter((s) => s.group === g);
    return (list.length ? list : SOUNDS).map((s) => ({ id: s.id }));
  }
  async function jamMake(k) {
    const d = st.decks[k], pool = jamPool(d);
    if (!pool.length) throw new Error("Record or add a sound first");
    const p = pool[Math.floor(Math.random() * pool.length)];
    const fx = d.jam.randomFx ? randomFx(d.fx, d.jam.wild) : d.fx;
    const layered = st.layer.on && !p.clip && st.decks[1 - k].src !== "rec";
    const data = layered
      ? await layerTake(p.id, { force: Math.random() < 0.5, fxs: k === 0 ? [fx, st.decks[1].fx] : [st.decks[0].fx, fx] })
      : await makeTake(p.id, { deck: d, fx, clip: p.clip, force: d.src !== "synth" && Math.random() < 0.5 });
    const s = p.clip ? { label: p.clip.name, emoji: "🎙" } : byId[p.id];
    return { id: p.clip ? "rec" : p.id, label: s.label, emoji: s.emoji, data, fx, deck: k, src: srcName(d), fxName: d.jam.randomFx ? "random effect" : fxLabel(d) };
  }
  async function jamFill(k) {
    const j = jams[k];
    if (j.filling) return;
    j.filling = true;
    try {
      while (j.on && j.queue.length < 2) {
        const t = await jamMake(k);
        if (!j.on) break;
        j.queue.push(t);
        drawJam(k);
        if (j.waiting) { j.waiting = false; jamNext(k); }
      }
    } catch (e) { toast((k ? "Voice B: " : "Voice A: ") + (e.message || e), true); jamStop(k); }
    finally { j.filling = false; }
  }
  function jamNext(k) {
    const j = jams[k];
    if (!j.on) return;
    const t = j.queue.shift();
    if (!t) { j.waiting = true; j.now = null; drawJam(k); return; }
    j.now = t;
    addTake(t);
    if (isOpen() && st.cur === k) drawWave(t.data);
    j.player = playData(t.data, () => {
      j.player = null;
      if (!j.on) return;
      j.timer = setTimeout(() => jamNext(k), st.decks[k].jam.gap * 1000);
    });
    drawJam(k);
    jamFill(k);
  }
  function jamStart(k) {
    const j = jams[k];
    if (j.on) return;
    audioCtx();
    j.on = true; j.queue = []; j.waiting = true;
    drawJam(k); jamFill(k);
  }
  function jamStop(k) {
    const j = jams[k];
    j.on = false; j.queue = []; j.waiting = false; clearTimeout(j.timer);
    if (j.player) j.player.pause();
    j.now = null; drawJam(k);
  }
  function drawJam(k) {
    if (!el) return;
    const j = jams[k];
    el.querySelectorAll(`[data-jamtab="${k}"]`).forEach((b) => b.classList.toggle("live", j.on));
    const box = $(`#sfxJam${k}`, el);
    if (!box) return;
    const btn = $(".sfx-jambtn", box);
    btn.textContent = j.on ? "■ Stop" : "▶ Start";
    btn.classList.toggle("danger", j.on); btn.classList.toggle("primary", !j.on);
    const now = $(".sfx-now", box);
    now.innerHTML = j.on ? (j.now ? `<b>Now:</b> ${j.now.emoji} ${esc(j.now.label)} <span class="faint">· ${esc(j.now.fxName || "no effect")}</span>` : `<span class="spin"></span> Making the first ones…`) +
      (j.on ? ` <span class="faint">· ${j.queue.length} ready</span>` : "") : `<span class="faint">Plays random sounds${st.decks[k].jam.randomFx ? " with random effects" : ""}, one after another. The next ones are made while one plays.</span>`;
    const keep = $(".sfx-keep", box); if (keep) keep.disabled = !j.now;
  }

  // ---------- the board ----------
  let el = null, lastPlay = null, clipsLoaded = false;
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
    if (on) {
      stopReading();
      if (!clipsLoaded) { clipsLoaded = true; loadClips().then(draw); }
      draw();
    }   // decks keep playing when the board is closed (until Stop)
  }
  function srcOptions() {
    const my = mynahVoices().map((n) => `<option value="mynah:${esc(n)}">🐦 ${esc(n)}</option>`).join("");
    const win = voice.winVoices.map((v) => `<option value="win:${esc(v.name)}">${esc(v.name.replace(/^Microsoft\s+/, "").replace(/\s*-\s*.*$/, ""))}</option>`).join("");
    return `<option value="synth">🎛 Built-in synth (instant)</option><option value="rec">🎙 Your recordings and files</option>` + (my ? `<optgroup label="Your voices (Mynah)">${my}</optgroup>` : "") + (win ? `<optgroup label="Windows voices">${win}</optgroup>` : "");
  }
  const slider = (k, label, min, max, step, value, fmt) =>
    `<label class="sfx-sl"><span>${label}</span><input type="range" data-k="${k}" min="${min}" max="${max}" step="${step}" value="${value}"><b data-v="${k}">${fmt(+value)}</b></label>`;
  const FMT = {
    intensity: (x) => (x < 0.35 ? "soft" : x < 0.7 ? "medium" : "extreme"), length: (x) => x.toFixed(2) + "×", variation: (x) => (x < 0.05 ? "same every time" : pc(x)),
    "s.pitch": (x) => Math.round(x) + " Hz", "s.size": (x) => (x < 0.9 ? "big" : x > 1.2 ? "small" : "normal"), "s.rough": pc, "s.breath": pc,
    "layer.balance": (x) => (x < 0.45 ? "more A" : x > 0.55 ? "more B" : "even"), "layer.offset": (x) => (Math.abs(x) < 0.005 ? "together" : x > 0 ? Math.round(x * 1000) + " ms after A" : Math.round(-x * 1000) + " ms before A"),
    "jam.wild": (x) => (x < 0.25 ? "subtle" : x < 0.6 ? "varied" : "wild"), "jam.gap": (x) => x.toFixed(1) + " s",
  };
  for (const [k, , , , , f] of ALLSL) FMT["fx." + k] = f;
  function padsHTML(d) {
    if (d.src === "rec") {
      const list = clips.map((c, i) => `<button class="sfx-pad" data-clip="${esc(c.id)}" title="${esc(c.name)}: click to play it with this deck's effect (key ${(KEYS[i] || "").toUpperCase()}). Right-click to rename or delete."><span class="e">🎙</span><span class="l">${esc(c.name)}</span><kbd>${(KEYS[i] || "").toUpperCase()}</kbd></button>`).join("");
      return `<div class="sfx-group"><div class="sfx-gt">Your recordings and files</div>
        <div class="row wrap" style="gap:8px;margin-bottom:10px"><button class="btn sm primary" id="sfxRec">🎙 Record</button><button class="btn sm" id="sfxAddFile">📂 Add sound files</button><input type="file" id="sfxFileIn" accept="audio/*,.wav,.mp3,.ogg,.m4a,.flac" multiple hidden>
          <span class="small muted">Do the grunt, laugh or yell yourself, then make it an orc, a robot, a crowd… You can also drop sound files here.</span></div>
        <div class="sfx-pads">${list || `<div class="small faint">Nothing yet.</div>`}</div></div>`;
    }
    const groups = [...new Set(SOUNDS.map((s) => s.group))];
    return groups.map((g) => `<div class="sfx-group"><div class="sfx-gt">${esc(g)}</div><div class="sfx-pads">${SOUNDS.filter((s) => s.group === g).map((s) =>
      `<button class="sfx-pad" data-snd="${s.id}" title="${esc(s.label)}: click for a new take (key ${s.key.toUpperCase()}). Shift+click: always a fresh take from a speaking voice."><span class="e">${s.emoji}</span><span class="l">${esc(s.label)}</span><kbd>${s.key.toUpperCase()}</kbd></button>`).join("")}</div></div>`).join("");
  }
  function presetsHTML(d) {
    const groups = [...new Set(Object.values(PRESETS).map((p) => p[1]).filter(Boolean))];
    const chip = (k, n) => `<button class="chip ${d.preset === k ? "on" : ""}" data-preset="${k}">${esc(n)}</button>`;
    return `<div class="sfx-presets"><div class="chips">${chip("none", "None")}<button class="chip" id="sfxRandFx" title="A random effect">🎲 Random</button></div>` +
      groups.map((g) => `<div class="sfx-pg"><span>${esc(g)}</span><div class="chips">${Object.entries(PRESETS).filter(([, p]) => p[1] === g).map(([k, p]) => chip(k, p[0])).join("")}</div></div>`).join("") +
      (Object.keys(custom).length ? `<div class="sfx-pg"><span>Yours</span><div class="chips">${Object.keys(custom).map((n) => `<button class="chip ${d.preset === "custom:" + n ? "on" : ""}" data-preset="custom:${esc(n)}" title="Your effect. Right-click to delete.">★ ${esc(n)}</button>`).join("")}</div></div>` : "") + `</div>`;
  }
  function draw() {
    if (!el) return;
    const d = D(), k = st.cur, f = d.fx;
    const voices = Object.entries(VOICES).map(([vk, v]) => `<button class="chip ${d.voice === vk ? "on" : ""}" data-voice="${vk}">${esc(v.label)}</button>`).join("");
    const chars = (chat.chars || []).map((c) => `<option value="char:${esc(c.id)}">${esc(c.emoji || "🎭")} ${esc(c.name)}</option>`).join("");
    const vlist = mynahVoices().map((n) => `<option value="voice:mynah:${esc(n)}">🐦 ${esc(n)} (any chat)</option>`).join("") +
      voice.winVoices.map((v) => `<option value="voice:win:${esc(v.name)}">${esc(v.name.replace(/^Microsoft\s+/, "").replace(/\s*-\s*.*$/, ""))} (any chat)</option>`).join("");
    const my = mynahVoices();
    const revoiceBox = my.length ? `<label class="sfx-sl" style="grid-template-columns:64px 1fr" title="Mynah's voice changer turns the sound into one of your cloned voices: the most realistic option. ${canRevoice() ? "" : "Needs Mynah 1.9.1 (Settings → Voice → Update Mynah)."}"><span>Re-voice</span>
        <select id="sfxRevoice" ${canRevoice() ? "" : "disabled"}><option value="">Off</option>${my.map((n) => `<option value="${esc(n)}">🐦 as ${esc(n)}</option>`).join("")}</select></label>
        ${canRevoice() ? `<div class="small faint">Real human sound: Mynah turns each take into your voice. Slower (a second or two a take).</div>` : `<div class="small faint">Update Mynah to 1.9.1 to turn takes into your cloned voices.</div>`}` : "";
    const groups = [...new Set(SOUNDS.map((s) => s.group))];
    el.innerHTML = `
      <div class="sfx-head"><b>🎭 Sound board</b>
        <div class="seg sfx-tabs">${[0, 1].map((i) => `<button data-tab="${i}" data-jamtab="${i}" class="${i === k ? "on" : ""} ${jams[i].on ? "live" : ""}">Voice ${"AB"[i]} <span class="small">· ${esc(srcName(st.decks[i]))}${fxLabel(st.decks[i]) ? " · " + esc(fxLabel(st.decks[i])) : ""}</span></button>`).join("")}</div>
        <span class="spacer"></span><button class="btn sm" id="sfxStopAll" title="Stop both decks (Esc)">■ Stop all</button><button class="btn sm" id="sfxBack">✕ Back to chat</button></div>
      <div class="sfx-body">
        <div class="sfx-left">
          <div class="sfx-jam" id="sfxJam${k}">
            <button class="btn sfx-jambtn primary">▶ Start</button>
            <div class="sfx-jamopts">
              <label class="small muted">Sounds <select id="sfxJamGroup" ${d.src === "rec" ? "disabled" : ""}><option value="all">All</option>${groups.map((g) => `<option value="${esc(g)}">${esc(g)}</option>`).join("")}<option value="last">Only the last pad I clicked</option></select></label>
              <label class="row small" style="gap:6px"><input type="checkbox" id="sfxJamFx" ${d.jam.randomFx ? "checked" : ""}> Random effects</label>
              ${slider("jam.wild", "How wild", 0, 1, 0.05, d.jam.wild, FMT["jam.wild"])}
              ${slider("jam.gap", "Gap", 0, 3, 0.1, d.jam.gap, FMT["jam.gap"])}
            </div>
            <div class="sfx-now"></div>
            <button class="btn sm sfx-keep" title="Put the effect of the sound playing now on this deck's sliders">🎚 Keep this effect</button>
          </div>
          <div class="sfx-layer">
            <label class="row small" style="gap:6px" title="Every pad plays the sound from Voice A and Voice B mixed together, as one take: a human yell over a monster growl, a crowd of two different creatures…"><input type="checkbox" id="sfxLayer" ${st.layer.on ? "checked" : ""}> <b>🔗 Layer A + B</b> into one sound</label>
            ${st.layer.on ? slider("layer.balance", "Balance", 0, 1, 0.05, st.layer.balance, FMT["layer.balance"]) + slider("layer.offset", "B starts", -0.3, 0.3, 0.01, st.layer.offset, FMT["layer.offset"]) : `<span class="small faint">Or keep them apart: both decks can ▶ Start at once.</span>`}
          </div>
          ${padsHTML(d)}
          <div class="sfx-say" ${d.src === "synth" || d.src === "rec" ? "hidden" : ""}><input id="sfxText" placeholder="Or type any sound for this voice to say, e.g. Hrrraaagh!"><button class="btn sm" id="sfxSay">▶ Say it</button></div>
          <canvas id="sfxWave" height="70"></canvas>
          <div class="sfx-takes" id="sfxTakes"></div>
        </div>
        <div class="sfx-right">
          <div class="sfx-box"><div class="sfx-bt">Voice ${"AB"[k]}</div>
            <select id="sfxSrc" style="width:100%">${srcOptions()}</select>
            <div ${d.src === "synth" ? "" : "hidden"} style="margin-top:8px"><div class="chips" style="margin-bottom:8px">${voices}</div>
              ${slider("s.pitch", "Pitch", 50, 500, 1, d.synth.pitch, FMT["s.pitch"])}${slider("s.size", "Body", 0.65, 1.5, 0.01, d.synth.size, FMT["s.size"])}
              ${slider("s.rough", "Rough", 0, 1, 0.05, d.synth.rough, pc)}${slider("s.breath", "Breathy", 0, 1, 0.05, d.synth.breath, pc)}</div>
            <div style="margin-top:6px">${slider("intensity", "Intensity", 0, 1, 0.05, d.intensity, FMT.intensity)}${slider("length", "Length", 0.5, 2, 0.05, d.length, FMT.length)}${slider("variation", "Variation", 0, 1, 0.05, d.variation, FMT.variation)}</div>
            ${revoiceBox}
          </div>
          <div class="sfx-box"><div class="sfx-bt">Effects <span class="spacer"></span><button class="link small" id="sfxResetFx">Reset</button>&nbsp;·&nbsp;<button class="link small" id="sfxSaveFx">★ Save</button></div>
            ${presetsHTML(d)}
            ${Object.entries(SL).map(([g, list]) => `<div class="sfx-sub">${g}</div>` + list.map(([kk, l, a, b, s, fm]) => slider("fx." + kk, l, a, b, s, f[kk], fm)).join("") +
              (g === "Enhance" ? `<label class="row small" style="gap:8px;margin:2px 0 0 72px" title="Every take at the same loudness: good for game sound packs"><input type="checkbox" id="sfxEven" ${f.even ? "checked" : ""}> Even loudness</label>
                <div class="row" style="gap:6px;margin:6px 0 0 72px"><button class="btn sm" id="sfxAuto" title="Clean up, de-ess, a little warmth, punch and treble, even loudness">✨ Auto enhance</button><button class="btn sm ghost" id="sfxEnhOff">Off</button></div>` : "") +
              (g === "Voice" ? `<label class="row small" style="gap:8px;margin:2px 0 0 72px"><input type="checkbox" id="sfxBreath" ${f.breath ? "checked" : ""}> Breath in before</label>` : "") +
              (g === "Space" ? `<label class="sfx-sl" style="grid-template-columns:64px 1fr"><span>Place</span><select id="sfxRoom">${Object.entries(ROOMS).map(([rk, r]) => `<option value="${rk}">${esc(r[0])}</option>`).join("")}</select></label>
                <label class="sfx-sl" style="grid-template-columns:64px 1fr"><span>Speaker</span><select id="sfxSpeaker">${Object.entries(SPEAKERS).map(([sk, n]) => `<option value="${sk}">${esc(n)}</option>`).join("")}</select></label>` : "") +
              (g === "Mix" ? `<label class="row small" style="gap:8px;margin:2px 0 0 72px"><input type="checkbox" id="sfxRev" ${f.reverse ? "checked" : ""}> Backwards</label>` : "")).join("")}
          </div>
          <div class="sfx-box"><div class="sfx-bt">Save</div>
            <label class="small muted">Pack name (folder and file names)<input id="sfxPack" value="${esc(st.pack)}"></label>
            <div class="row wrap" style="gap:6px;margin-top:8px"><button class="btn sm primary" id="sfxMakePack">📦 Make a sound pack…</button><button class="btn sm" id="sfxOpen">📂 Open folder</button></div>
            <div class="small faint" style="margin-top:6px">WAV files go to Documents\\Game Voice Sounds.</div>
          </div>
          <div class="sfx-box"><div class="sfx-bt">Use in chat</div>
            <div class="small muted">Put Voice ${"AB"[k]}'s effect on a character's voice (or a voice in every chat) when replies are read aloud.</div>
            <div class="row" style="gap:6px;margin-top:6px"><select id="sfxUseOn" style="flex:1"><option value="">Pick a character or voice…</option>${chars}${vlist}</select><button class="btn sm" id="sfxUse">Use</button></div>
            <label class="row small" style="gap:8px;margin-top:8px"><input type="checkbox" id="sfxGame" ${gameSoundsOn() ? "checked" : ""}> Game sounds in replies: [grunt] [yell] [scream]…</label>
            <label class="small muted" style="display:block;margin-top:6px">Chat sounds are made with
              <select id="sfxChatSrc"><option value="voice">the character's own 🐦 voice, when it has one</option><option value="synth">the built-in synth</option></select></label>
          </div>
        </div>
      </div>`;
    const ss = $("#sfxSrc", el); ss.value = d.src; if (ss.value !== d.src) { d.src = "synth"; ss.value = "synth"; }
    $("#sfxRoom", el).value = f.room; $("#sfxSpeaker", el).value = f.speaker;
    $("#sfxJamGroup", el).value = d.jam.group;
    const rvs = $("#sfxRevoice", el); if (rvs) rvs.value = d.revoice || "";
    $("#sfxChatSrc", el).value = st.chatSrc;
    wire();
    drawJam(0); drawJam(1);
    drawTakes(); drawWave(takes[0] && takes[0].data);
  }
  function setPreset(key) {
    const d = D();
    d.preset = key;
    const keep = {};
    for (const k of ENH) keep[k] = d.fx[k];   // the enhance settings stay when you switch effects
    d.fx = key.startsWith("custom:") ? fixFx(custom[key.slice(7)]) : fixFx({ ...(PRESETS[key] || PRESETS.none)[2], ...keep });
    save(); draw();
  }
  function fxChanged() { const d = D(); d.preset = "custom"; el.querySelectorAll("[data-preset]").forEach((c) => c.classList.remove("on")); save(); }
  function wire() {
    const d = D();
    $("#sfxBack", el).onclick = () => toggle(false);
    $("#sfxStopAll", el).onclick = () => { jamStop(0); jamStop(1); if (lastPlay) lastPlay.pause(); };
    el.querySelectorAll("[data-tab]").forEach((b) => (b.onclick = () => { st.cur = +b.dataset.tab; save(); draw(); }));
    $(".sfx-jambtn", el).onclick = () => (jams[st.cur].on ? jamStop(st.cur) : jamStart(st.cur));
    $(".sfx-keep", el).onclick = () => {
      const t = jams[st.cur].now; if (!t) return;
      d.fx = fixFx(t.fx); d.preset = "custom"; d.jam.randomFx = false; save(); draw();
      toast("Kept that effect on Voice " + "AB"[st.cur] + ". Random effects are off now, so you hear it on every sound");
    };
    $("#sfxJamGroup", el).onchange = (e) => { d.jam.group = e.target.value; save(); };
    $("#sfxJamFx", el).onchange = (e) => { d.jam.randomFx = e.target.checked; save(); drawJam(st.cur); };
    $("#sfxSrc", el).onchange = (e) => {
      d.src = e.target.value; save();
      if (d.src.startsWith("mynah:")) voiceReady(d.src).then((ok) => ok && warmVoice(d.src));
      draw();
    };
    const rvs = $("#sfxRevoice", el);
    if (rvs) rvs.onchange = (e) => { d.revoice = e.target.value; save(); if (d.revoice) voiceReady("mynah:" + d.revoice); };
    el.querySelectorAll(".sfx-pad[data-snd]").forEach((b) => (b.onclick = (e) => fire(b.dataset.snd, e.shiftKey)));
    el.querySelectorAll(".sfx-pad[data-clip]").forEach((b) => {
      b.onclick = () => fireClip(b.dataset.clip);
      b.oncontextmenu = (e) => { e.preventDefault(); clipMenu(b.dataset.clip); };
    });
    el.querySelectorAll("input[type=range]").forEach((inp) => (inp.oninput = () => {
      const k = inp.dataset.k, v = +inp.value;
      if (k.startsWith("fx.")) { d.fx[k.slice(3)] = v; fxChanged(); }
      else if (k.startsWith("s.")) { d.synth[k.slice(2)] = v; d.voice = ""; el.querySelectorAll("[data-voice]").forEach((c) => c.classList.remove("on")); }
      else if (k.startsWith("jam.")) d.jam[k.slice(4)] = v;
      else if (k.startsWith("layer.")) st.layer[k.slice(6)] = v;
      else d[k] = v;
      const lab = $(`[data-v="${k}"]`, el);
      if (lab) lab.textContent = (FMT[k] || pc)(v);
      save();
    }));
    el.querySelectorAll("[data-preset]").forEach((b) => {
      b.onclick = () => setPreset(b.dataset.preset);
      if (b.dataset.preset.startsWith("custom:")) b.oncontextmenu = async (e) => {
        e.preventDefault();
        const n = b.dataset.preset.slice(7);
        if (await confirmBox(`Delete the effect "${n}"?`, "Characters already using it keep it.", "Delete", true)) { delete custom[n]; saveCustom(); st.decks.forEach((x) => { if (x.preset === "custom:" + n) x.preset = "custom"; }); save(); }
        draw();
      };
    });
    $("#sfxRandFx", el).onclick = () => { d.fx = randomFx(FX0, 0.8); d.preset = "custom"; save(); draw(); fire(d.last || "grunt"); };
    $("#sfxResetFx", el).onclick = () => setPreset("none");
    el.querySelectorAll("[data-voice]").forEach((b) => (b.onclick = () => { d.voice = b.dataset.voice; d.synth = { ...VOICES[d.voice] }; save(); draw(); }));
    $("#sfxBreath", el).onchange = (e) => { d.fx.breath = e.target.checked; fxChanged(); };
    $("#sfxRev", el).onchange = (e) => { d.fx.reverse = e.target.checked; fxChanged(); };
    $("#sfxEven", el).onchange = (e) => { d.fx.even = e.target.checked; fxChanged(); };
    $("#sfxAuto", el).onclick = () => { Object.assign(d.fx, AUTO_ENHANCE); if (d.src === "synth") d.fx.denoise = 0; fxChanged(); draw(); fire(d.last || "grunt"); };
    $("#sfxEnhOff", el).onclick = () => { for (const k of ENH) d.fx[k] = FX0[k]; fxChanged(); draw(); };
    $("#sfxLayer", el).onchange = (e) => { st.layer.on = e.target.checked; save(); draw(); };
    $("#sfxRoom", el).onchange = (e) => { d.fx.room = e.target.value; if (d.fx.reverb < 0.05) { d.fx.reverb = 0.4; } fxChanged(); draw(); };
    $("#sfxSpeaker", el).onchange = (e) => { d.fx.speaker = e.target.value; fxChanged(); };
    $("#sfxSaveFx", el).onclick = () => {
      modal(`<h2>Save this effect</h2><p>Give it a name. It shows up with the other effects, and in the character editor.</p><input id="mFxName" placeholder="e.g. Cave troll" style="width:100%" value="${esc(d.preset.startsWith("custom:") ? d.preset.slice(7) : "")}">
        <div class="actions"><button class="btn" data-close>Cancel</button><button class="btn primary" id="mFxOk">Save</button></div>`, (close) => {
        const ok = () => { const n = $("#mFxName").value.trim().slice(0, 40); if (!n) return; custom[n] = { ...d.fx }; saveCustom(); d.preset = "custom:" + n; save(); close(); draw(); toast("Saved the effect " + n); };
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
    // recordings
    const rb = $("#sfxRec", el);
    if (rb) rb.onclick = () => recordDialog();
    const af = $("#sfxAddFile", el);
    if (af) { af.onclick = () => $("#sfxFileIn", el).click(); $("#sfxFileIn", el).onchange = (e) => { addFiles([...e.target.files]); e.target.value = ""; }; }
    el.ondragover = (e) => { if (e.dataTransfer && [...e.dataTransfer.types].includes("Files")) { e.preventDefault(); el.classList.add("drop"); } };
    el.ondragleave = (e) => { if (e.target === el) el.classList.remove("drop"); };
    el.ondrop = (e) => { e.preventDefault(); el.classList.remove("drop"); const fs = [...(e.dataTransfer.files || [])].filter((f) => /^audio\//.test(f.type) || /\.(wav|mp3|ogg|m4a|flac|aac|webm)$/i.test(f.name)); if (fs.length) addFiles(fs); };
  }
  async function addFiles(files) {
    let n = 0;
    for (const f of files) {
      try { await addClip(f.name.replace(/\.[^.]+$/, ""), await decodeMono(await f.arrayBuffer())); n++; }
      catch { toast(`Couldn't read ${f.name} as sound`, true); }
    }
    if (n) { D().src = "rec"; save(); draw(); toast(`Added ${n} sound${n > 1 ? "s" : ""}`); }
  }
  function recordDialog() {
    let rec = null, stream = null, chunks = [], t0 = 0, tick = 0;
    modal(`<h2>🎙 Record a sound</h2><p>Grunt, laugh, yell… anything. Effects, variation and re-voicing are added afterwards.</p>
      <label class="small muted">Name <input id="mRecName" value="${esc("Take " + (clips.length + 1))}" style="width:100%"></label>
      <div class="sfx-recstate" id="mRecState">Press Record, make the sound, then Stop.</div>
      <div class="actions"><button class="btn" data-close>Close</button><button class="btn primary" id="mRecGo">● Record</button></div>`, (close) => {
      const go = $("#mRecGo"), stEl = $("#mRecState");
      const finish = () => { clearInterval(tick); if (stream) stream.getTracks().forEach((t) => t.stop()); };
      $("#modalBox").querySelectorAll("[data-close]").forEach((b) => b.addEventListener("click", () => { if (rec && rec.state === "recording") { rec.onstop = null; rec.stop(); } finish(); }));
      go.onclick = async () => {
        if (rec && rec.state === "recording") { rec.stop(); return; }
        try { stream = await navigator.mediaDevices.getUserMedia({ audio: { echoCancellation: false, noiseSuppression: true, autoGainControl: false } }); }
        catch { stEl.textContent = "The microphone isn't available (or wasn't allowed)."; return; }
        chunks = []; rec = new MediaRecorder(stream);
        rec.ondataavailable = (e) => e.data.size && chunks.push(e.data);
        rec.onstop = async () => {
          finish();
          try {
            const data = await decodeMono(await new Blob(chunks, { type: rec.mimeType }).arrayBuffer());
            const c = await addClip($("#mRecName").value.trim() || "Take", data);
            close(); D().src = "rec"; save(); draw();
            playData(c.data);
            toast("Saved the recording. Click it to play it through this deck's effect");
          } catch (e) { stEl.textContent = "Couldn't use that recording: " + (e.message || e); go.textContent = "● Record"; }
        };
        rec.start(); t0 = Date.now(); go.textContent = "■ Stop"; go.classList.add("danger");
        tick = setInterval(() => { stEl.innerHTML = `<span class="rec-dot"></span> Recording… ${((Date.now() - t0) / 1000).toFixed(1)} s`; if (Date.now() - t0 > 30000) rec.stop(); }, 100);
      };
    });
  }
  function clipMenu(id) {
    const c = clips.find((x) => x.id === id); if (!c) return;
    modal(`<h2>🎙 ${esc(c.name)}</h2><label class="small muted">Name <input id="mClipName" value="${esc(c.name)}" style="width:100%"></label>
      <div class="actions"><button class="btn danger" id="mClipDel">Delete</button><span class="spacer"></span><button class="btn" data-close>Cancel</button><button class="btn primary" id="mClipOk">Save</button></div>`, (close) => {
      $("#mClipOk").onclick = async () => { c.name = $("#mClipName").value.trim().slice(0, 40) || c.name; try { await dbDo("readwrite", (s) => s.put(c)); } catch {} close(); draw(); };
      $("#mClipDel").onclick = async () => { await removeClip(id); close(); draw(); };
    });
  }
  function currentFx(d) { return { ...d.fx, preset: d.preset.startsWith("custom:") ? d.preset.slice(7) : d.preset }; }
  async function useInChat() {
    const v = $("#sfxUseOn", el).value, d = D();
    if (!v) return toast("Pick a character or a voice first", true);
    const f = currentFx(d), none = d.preset === "none" || !fxActive(f);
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
  function addTake(t) {
    takes.unshift({ ...t, at: Date.now() });
    if (takes.length > 30) takes.pop();
    drawTakes();
  }
  const busy = new Set();
  async function fire(id, force, text) {
    const d = D(), k = st.cur, pad = el && $(`.sfx-pad[data-snd="${id}"]`, el);
    const slow = d.src !== "synth" || (d.revoice && canRevoice());
    const key = k + id + (text || "");
    if (slow && busy.has(key)) return;
    if (id !== "custom") d.last = id;
    if (slow) { busy.add(key); pad && pad.classList.add("busy"); }
    try {
      const data = st.layer.on && id !== "custom" ? await layerTake(id, { force }) : await makeTake(id === "custom" ? "grunt" : id, { force, text });
      if (pad) { pad.classList.add("hit"); setTimeout(() => pad.classList.remove("hit"), 160); }
      lastPlay = playData(data);
      const s = byId[id] || { label: text || "Sound", emoji: "💬", id: "custom" };
      if (st.layer.on && id !== "custom") addTake({ id: s.id, label: s.label, emoji: s.emoji, data, fx: { ...d.fx }, deck: k, src: "A + B", fxName: [0, 1].map((i) => fxLabel(st.decks[i]) || "plain").join(" + ") });
      else addTake({ id: s.id, label: s.label, emoji: s.emoji, data, fx: { ...d.fx }, deck: k, src: srcName(d), fxName: fxLabel(d) });
      drawWave(data);
    } catch (e) { toast(e.message || String(e), true); }
    finally { busy.delete(key); pad && pad.classList.remove("busy"); }
  }
  async function fireClip(cid) {
    const c = clips.find((x) => x.id === cid), d = D(), k = st.cur;
    if (!c) return;
    const pad = $(`.sfx-pad[data-clip="${cid}"]`, el);
    pad && pad.classList.add("busy");
    try {
      const data = await makeTake("rec", { clip: c });
      lastPlay = playData(data);
      addTake({ id: "rec", label: c.name, emoji: "🎙", data, fx: { ...d.fx }, deck: k, src: "Recording", fxName: fxLabel(d) });
      drawWave(data);
    } catch (e) { toast(e.message || String(e), true); }
    finally { pad && pad.classList.remove("busy"); }
  }
  const takeName = (t) => `${slug(st.pack)}_${slug(t.id === "custom" || t.id === "rec" ? t.label : t.id)}`;
  function drawTakes() {
    const box = el && $("#sfxTakes", el);
    if (!box) return;
    box.innerHTML = takes.length ? `<div class="sfx-gt">Takes (newest first)</div>` + takes.map((t, i) =>
      `<div class="sfx-take"><button class="btn ghost sm" data-tp="${i}" title="Play">▶</button><span class="sfx-deckdot d${t.deck}">${"AB"[t.deck]}</span><span>${t.emoji} ${esc(t.label)} <span class="faint small">${esc(t.src)}${t.fxName ? " · " + esc(t.fxName) : ""} · ${(t.data.length / SR).toFixed(2)} s</span></span><span class="spacer"></span>
        <button class="btn ghost sm" data-tk="${i}" title="Put this take's effect on Voice ${"AB"[st.cur]}">🎚 Use effect</button><button class="btn ghost sm" data-ts="${i}" title="Save as a WAV file">💾 Save</button></div>`).join("")
      : `<div class="small faint" style="padding:10px 2px">Your takes show up here, ready to save as WAV files. Sounds from ▶ Start land here too, so you can save the good ones.</div>`;
    box.querySelectorAll("[data-tp]").forEach((b) => (b.onclick = () => { const t = takes[+b.dataset.tp]; lastPlay = playData(t.data); drawWave(t.data); }));
    box.querySelectorAll("[data-tk]").forEach((b) => (b.onclick = () => { const t = takes[+b.dataset.tk], d = D(); d.fx = fixFx(t.fx); d.preset = "custom"; d.jam.randomFx = false; save(); draw(); toast(`Voice ${"AB"[st.cur]} now uses that effect`); }));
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
    const d = D(), groups = [...new Set(SOUNDS.map((s) => s.group))];
    const items = d.src === "rec" ? clips.map((c) => ({ id: c.id, label: c.name, emoji: "🎙", group: "Your recordings", on: true })) : SOUNDS.map((s) => ({ ...s, on: s.group === "Action" || s.group === "Yells" }));
    const gs = d.src === "rec" ? ["Your recordings"] : groups;
    modal(`<h2>📦 Make a sound pack with Voice ${"AB"[st.cur]}</h2>
      <p>Several takes of each sound you pick, with this deck's voice and effect, saved as WAV files in <b>Documents\\Game Voice Sounds\\${esc(st.pack || "My game")}</b>.</p>
      <div class="row" style="gap:10px"><label class="small muted">Takes of each sound <input type="number" id="mPackN" min="1" max="12" value="4" style="width:70px"></label>
        <label class="row small" style="gap:6px"><input type="checkbox" id="mPackRand"> A different random effect for each take</label>
        <span class="spacer"></span><button class="link small" id="mPackAll">All</button><button class="link small" id="mPackNone">None</button></div>
      <div class="sfx-packlist">${gs.map((g) => `<div><div class="sfx-gt">${esc(g)}</div>${items.filter((s) => s.group === g).map((s) => `<label class="row small" style="gap:6px"><input type="checkbox" data-pk="${esc(s.id)}" ${s.on ? "checked" : ""}> ${s.emoji} ${esc(s.label)}</label>`).join("")}</div>`).join("")}</div>
      ${d.src === "synth" && !d.revoice ? "" : `<p class="small">Each take is made fresh by a voice, so this can take a while.</p>`}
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
        const ids = boxes().filter((b) => b.checked).map((b) => b.dataset.pk), n = clamp(+$("#mPackN").value || 4, 1, 12), rand = $("#mPackRand").checked;
        if (!ids.length) return toast("Pick at least one sound", true);
        running = true; $("#mPackGo").textContent = "Stop";
        const prog = $("#mPackProg"), total = ids.length * n;
        let done = 0;
        try {
          for (const id of ids) for (let k = 1; k <= n; k++) {
            if (stop) throw new Error("stopped");
            const clip = d.src === "rec" ? clips.find((c) => c.id === id) : null;
            const label = clip ? clip.name : byId[id].label;
            prog.textContent = `Making ${label} ${k} of ${n}… (${done} of ${total} done)`;
            const data = await makeTake(clip ? "rec" : id, { deck: d, clip, force: true, variation: Math.max(d.variation, 0.25), fx: rand ? randomFx(d.fx, 0.5) : d.fx });
            await saveWav(data, `${slug(st.pack)}_${slug(clip ? clip.name : id)}_${String(k).padStart(2, "0")}`, st.pack);
            done++;
          }
          prog.innerHTML = `✓ Saved ${done} sounds. <button class="link small" id="mPackOpen">Open the folder</button>`;
        } catch (e) {
          prog.innerHTML = `${e.message === "stopped" ? "Stopped" : esc(e.message)}: saved ${done} of ${total}. ${done ? '<button class="link small" id="mPackOpen">Open the folder</button>' : ""}`;
        }
        const o = $("#mPackOpen"); if (o) o.onclick = () => act("sfx-open", { pack: st.pack });
        running = false; stop = false; const g = $("#mPackGo"); if (g) g.textContent = "Make the pack";
      };
    });
  }
  // Pads on the keyboard while the board is open. Esc stops everything.
  document.addEventListener("keydown", (e) => {
    if (!isOpen() || page !== "chat" || e.ctrlKey || e.metaKey || e.altKey || !$("#modal").hidden) return;
    if (e.target.closest && e.target.closest("input, textarea, select, [contenteditable]")) return;
    if (e.key === "Escape") { jamStop(0); jamStop(1); if (lastPlay) lastPlay.pause(); return; }
    if (e.key === " ") { e.preventDefault(); jams[st.cur].on ? jamStop(st.cur) : jamStart(st.cur); return; }
    const key = e.key.toLowerCase(), i = KEYS.indexOf(key);
    if (i < 0 || e.repeat) return;
    if (D().src === "rec") { if (clips[i]) { e.preventDefault(); fireClip(clips[i].id); } return; }
    const s = SOUNDS[i];
    if (s) { e.preventDefault(); fire(s.id, e.shiftKey); }
  });

  // Character editor: the effect list.
  function fxOptions(cur) {
    const c = parseFx(cur), name = c ? c.preset || "custom" : "";
    let html = `<option value="">No effect</option>` + Object.entries(PRESETS).filter(([k]) => k !== "none").map(([k, p]) => `<option value="${esc(JSON.stringify({ ...fixFx(p[2]), preset: k }))}">${esc(p[1] + ": " + p[0])}</option>`).join("");
    html += Object.entries(custom).map(([n, f]) => `<option value="${esc(JSON.stringify({ ...fixFx(f), preset: n }))}">★ ${esc(n)}</option>`).join("");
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
    const d = await makeTake("laugh", { deck: DECK0(), src: "synth", synth: synthFor(sel), fx: parseFx(fxStr) || {}, variation: 0.2, intensity: 0.6, length: 1, revoice: "" });
    playData(d);
  }

  return { denoise, gate, deess, loudness, layerTake, toggle, isOpen, draw, fxForItem, renderVoice, chatClip, playData, TAGS, TURBO, gameSoundsOn, parseFx, fxOptions, fxSelectValue, preview, makeTake,
    synth, RECIPES, VOICES, applyFx, voiceChange, wav, randomFx, PRESETS, jamStart, jamStop, jams, st };
})();
