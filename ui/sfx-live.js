"use strict";
// Live voice for the Sound board's mic mode: a low-latency pitch shifter (two crossfaded
// delay taps), a shake (tremble), a breathy rasp and a noise gate. The rest of the
// effects (EQ, warmth, punch, gravel, robot, speakers, rooms…) run as audio nodes after it.
class LiveVoice extends AudioWorkletProcessor {
  static get parameterDescriptors() {
    return [{ name: "pitch", defaultValue: 0 }, { name: "shake", defaultValue: 0 }, { name: "rasp", defaultValue: 0 }, { name: "gate", defaultValue: 0 }, { name: "growl", defaultValue: 0 }];
  }
  constructor() {
    super();
    this.size = 8192; this.buf = new Float32Array(this.size); this.w = 0; this.ph = 0;
    this.win = Math.round(sampleRate * 0.05); this.win2 = Math.round(sampleRate * 0.07); this.ph2 = 0; this.t = 0; this.env = 0; this.g = 1; this.seed = 22222; this.n1 = 0; this.level = 0; this.frame = 0;
    this.port.onmessage = () => {};
  }
  rnd() { this.seed = (this.seed * 16807) % 2147483647; return this.seed / 2147483647 * 2 - 1; }
  tap(d) {
    let p = this.w - d - 1;
    while (p < 0) p += this.size;
    const i = Math.floor(p), f = p - i, a = this.buf[i % this.size], b = this.buf[(i + 1) % this.size];
    return a + (b - a) * f;
  }
  process(inputs, outputs, params) {
    const inp = inputs[0] && inputs[0][0], out = outputs[0] && outputs[0][0];
    if (!out) return true;
    if (!inp) { out.fill(0); return true; }
    const semis = params.pitch[0], shake = params.shake[0], rasp = params.rasp[0], gate = params.gate[0], growl = params.growl[0];
    const th = Math.pow(10, (-62 + gate * 30) / 20);
    let lv = 0;
    for (let i = 0; i < out.length; i++) {
      const x = inp[i];
      this.buf[this.w] = x;
      const st = semis + shake * 0.9 * Math.sin(2 * Math.PI * 6.5 * this.t);
      let y = x;
      if (Math.abs(st) > 0.02) {
        const ratio = Math.pow(2, st / 12);
        this.ph += (1 - ratio) / this.win;
        this.ph -= Math.floor(this.ph);
        const p2 = (this.ph + 0.5) % 1, g1 = Math.sin(Math.PI * this.ph) ** 2, g2 = Math.sin(Math.PI * p2) ** 2;
        y = this.tap(this.ph * this.win) * g1 + this.tap(p2 * this.win) * g2;
      }
      if (growl > 0.01) {   // a second voice an octave below, underneath (monsters, demons, giants)
        const ratio2 = Math.pow(2, (st - 12) / 12);
        this.ph2 += (1 - ratio2) / this.win2;
        this.ph2 -= Math.floor(this.ph2);
        const q2 = (this.ph2 + 0.5) % 1, h1 = Math.sin(Math.PI * this.ph2) ** 2, h2 = Math.sin(Math.PI * q2) ** 2;
        y += growl * 0.9 * (this.tap(this.ph2 * this.win2) * h1 + this.tap(q2 * this.win2) * h2);
      }
      const a = Math.abs(x);
      this.env += (a - this.env) * (a > this.env ? 0.02 : 0.0008);
      if (rasp > 0.01) { const n = this.rnd(); this.n1 = n - 0.6 * this.n1; y += rasp * 2.5 * this.env * this.n1 * (0.55 + 0.45 * Math.sin(2 * Math.PI * 47 * this.t)); }
      if (shake > 0.01) y *= 1 - shake * 0.3 * (0.5 + 0.5 * Math.sin(2 * Math.PI * 6.5 * this.t));
      if (gate > 0.01) { const want = this.env > th ? 1 : 0.03; this.g += (want - this.g) * (want > this.g ? 0.01 : 0.0005); y *= this.g; }
      out[i] = y;
      lv = Math.max(lv, Math.abs(y));
      this.w = (this.w + 1) % this.size;
      this.t += 1 / sampleRate;
    }
    this.level = Math.max(lv, this.level * 0.9);
    if ((this.frame++ & 7) === 0) this.port.postMessage(this.level);
    return true;
  }
}
registerProcessor("aicm-live", LiveVoice);
