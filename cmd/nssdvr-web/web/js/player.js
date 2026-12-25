// Shared WebCodecs player pieces: one canvas tile fed Annex-B frames, and the
// /stream wire-format reader.

// codec string "avc1.PPCCLL" from the SPS NAL unit inside an Annex-B keyframe
function codecFromKeyframe(data) {
  for (let i = 0; i + 7 < data.length; i++) {
    if (data[i] === 0 && data[i + 1] === 0 && data[i + 2] === 1 && (data[i + 3] & 0x1f) === 7) {
      const h = b => b.toString(16).padStart(2, "0");
      return "avc1." + h(data[i + 4]) + h(data[i + 5]) + h(data[i + 6]);
    }
  }
  return null;
}

// createTile builds the tile DOM inside container and returns its controls.
// feed(key, ts, data) takes one Annex-B frame; reset() drops the decoder (next
// keyframe restarts it); destroy() closes the decoder and removes the element.
export function createTile(container, { label } = {}) {
  const el = document.createElement("div");
  el.className = "tile";
  el.innerHTML = `<canvas></canvas><div class="label"></div><div class="meta"></div><div class="msg">waiting for video…</div>`;
  const canvas = el.querySelector("canvas");
  const labelEl = el.querySelector(".label");
  const meta = el.querySelector(".meta");
  const msg = el.querySelector(".msg");
  labelEl.textContent = label || "";
  container.appendChild(el);
  const ctx = canvas.getContext("2d");
  const t = { el, canvas, label: labelEl, meta, msg, drawn: 0, dropped: 0 };
  let decoder = null, waitKey = true;

  function reset() {
    if (decoder && decoder.state !== "closed") { try { decoder.close(); } catch {} }
    decoder = null;
    waitKey = true;
  }

  function ensureDecoder(keyData) {
    if (decoder && decoder.state === "configured") return true;
    const codec = codecFromKeyframe(keyData);
    if (!codec) return false;
    decoder = new VideoDecoder({
      output: frame => {
        if (canvas.width !== frame.displayWidth) {
          canvas.width = frame.displayWidth;
          canvas.height = frame.displayHeight;
        }
        ctx.drawImage(frame, 0, 0);
        frame.close();
        t.drawn++;
        msg.style.display = "none";
      },
      error: e => { console.warn("decoder error", e); reset(); },
    });
    // No "description" => decoder expects Annex-B, which is what the DVR sends.
    decoder.configure({ codec, optimizeForLatency: true, hardwareAcceleration: "no-preference" });
    return true;
  }

  t.feed = (key, ts, data) => {
    if (waitKey && !key) return;
    if (key && !ensureDecoder(data)) return;
    if (!decoder) return;
    // Falling behind (e.g. tab was in background): skip to the next keyframe.
    if (decoder.decodeQueueSize > 6 && !key) { waitKey = true; t.dropped++; return; }
    try {
      decoder.decode(new EncodedVideoChunk({ type: key ? "key" : "delta", timestamp: ts, data }));
      waitKey = false;
    } catch (e) {
      console.warn("decode failed", e);
      reset();
    }
  };
  t.reset = reset;
  t.destroy = () => { reset(); el.remove(); };
  return t;
}

// readFrames parses a /stream response body:
// [u32 len][u8 ch][u8 flags][u16][u64 ts µs][payload]...
// and calls onFrame(key, ts, data, ch) for each frame. It resolves when the
// body ends and rejects on a read error or abort.
export async function readFrames(response, onFrame) {
  const reader = response.body.getReader();
  let buf = new Uint8Array(1 << 20), len = 0;
  for (;;) {
    const { value, done } = await reader.read();
    if (done) return;
    if (len + value.length > buf.length) {
      const nb = new Uint8Array(Math.max(buf.length * 2, len + value.length));
      nb.set(buf.subarray(0, len)); buf = nb;
    }
    buf.set(value, len); len += value.length;
    let off = 0;
    while (len - off >= 16) {
      const dv = new DataView(buf.buffer, buf.byteOffset + off, 16);
      const n = dv.getUint32(0);
      if (len - off < 16 + n) break;
      const key = (dv.getUint8(5) & 1) === 1;
      const ts = Number(dv.getBigUint64(8));
      onFrame(key, ts, buf.slice(off + 16, off + 16 + n), dv.getUint8(4));
      off += 16 + n;
    }
    if (off > 0) { buf.copyWithin(0, off, len); len -= off; }
  }
}
