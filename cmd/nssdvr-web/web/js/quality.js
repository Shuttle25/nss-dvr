// Per-camera stream quality: "main" (High) or "sub" (Low).
// A camera without its own pick follows the default (High on site, Low
// remote), or the pre-per-camera single "quality" choice if one was saved.

const valid = q => q === "main" || q === "sub";

export class QualityPrefs {
  constructor(storage, fallback) {
    this.s = storage;
    this.fallback = fallback;
  }
  setDefault(q) { this.fallback = q; }
  chosen(ch) {
    const v = this.s.getItem(`quality.ch${ch}`);
    if (valid(v)) return v;
    const old = this.s.getItem("quality");
    return valid(old) ? old : null;
  }
  get(ch) { return this.chosen(ch) || this.fallback; }
  set(ch, q) { if (valid(q)) this.s.setItem(`quality.ch${ch}`, q); }
  setAll(chans, q) {
    if (!valid(q)) return;
    for (const ch of chans) this.set(ch, q);
    this.s.removeItem("quality");
  }
}

// summarize returns the common quality of qs, "mixed", or null for none.
export function summarize(qs) {
  if (!qs.length) return null;
  return qs.every(q => q === qs[0]) ? qs[0] : "mixed";
}
