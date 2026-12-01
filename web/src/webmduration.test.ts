import { describe, expect, it } from "vitest";
import { patchWebmDuration, webmDuration } from "./webmduration";

// Invented minimal WebMs, built element by element: enough structure for the
// patch (header, Segment, SeekHead, Info, Tracks, Cluster), no real media.

const bytes = (...xs: (number | Uint8Array | number[])[]): Uint8Array => {
  const parts = xs.map((x) => (typeof x === "number" ? Uint8Array.of(x) : x instanceof Uint8Array ? x : Uint8Array.from(x)));
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let o = 0;
  for (const p of parts) { out.set(p, o); o += p.length; }
  return out;
};
/** A size as a vint of len bytes (8: as MediaRecorder writes them). */
const size = (n: number, len = 1): Uint8Array => {
  const out = new Uint8Array(len);
  let x = n;
  for (let i = len - 1; i >= 0; i--) { out[i] = x % 256; x = Math.floor(x / 256); }
  out[0] |= 0x80 >> (len - 1);
  return out;
};
const UNKNOWN = Uint8Array.of(0x01, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff);
const el = (id: number[], data: Uint8Array, len = 1) => bytes(id, size(data.length, len), data);
const uint = (v: number, len: number) => { const b = new Uint8Array(len); for (let i = len - 1; i >= 0; i--) { b[i] = v % 256; v = Math.floor(v / 256); } return b; };
const f32 = (v: number) => { const b = new Uint8Array(4); new DataView(b.buffer).setFloat32(0, v); return b; };

const HEADER = el([0x1a, 0x45, 0xdf, 0xa3], el([0x42, 0x82], new TextEncoder().encode("webm")));
const timecodeScale = (v = 1_000_000) => el([0x2a, 0xd7, 0xb1], uint(v, 3));
const muxingApp = el([0x4d, 0x80], new TextEncoder().encode("test"));
const info = (...kids: Uint8Array[]) => el([0x15, 0x49, 0xa9, 0x66], bytes(...kids), 8);
const TRACKS = el([0x16, 0x54, 0xae, 0x6b], el([0xae], el([0xd7], uint(1, 1))));
// A Cluster of unknown size: Timecode 0, one SimpleBlock of three bytes.
const CLUSTER = bytes([0x1f, 0x43, 0xb6, 0x75], UNKNOWN, el([0xe7], uint(0, 1)), el([0xa3], Uint8Array.of(0x81, 0, 0, 0x80, 1, 2, 3)));
const segment = (body: Uint8Array, known = false) => bytes([0x18, 0x53, 0x80, 0x67], known ? size(body.length, 8) : UNKNOWN, body);
const seek = (id: number[], pos: number) => el([0x4d, 0xbb], bytes(el([0x53, 0xab], Uint8Array.from(id)), el([0x53, 0xac], uint(pos, 4))));

/** Walks a file's top level and the Segment's children: [id hex, size] pairs (checks every size still adds up). */
function walk(b: Uint8Array): string[] {
  const out: string[] = [];
  const read = (off: number) => {
    let idLen = 1;
    while (!(b[off] & (0x80 >> (idLen - 1)))) idLen++;
    const id = Array.from(b.subarray(off, off + idLen), (x) => x.toString(16).padStart(2, "0")).join("");
    const s = off + idLen;
    let len = 1;
    while (!(b[s] & (0x80 >> (len - 1)))) len++;
    let v = b[s] & (0xff >> len), ones = v === 0xff >> len;
    for (let i = 1; i < len; i++) { v = v * 256 + b[s + i]; if (b[s + i] !== 0xff) ones = false; }
    return { id, data: s + len, size: ones ? -1 : v };
  };
  const h = read(0);
  const seg = read(h.data + h.size);
  out.push(h.id, seg.id);
  const end = seg.size < 0 ? b.length : seg.data + seg.size;
  expect(end).toBe(b.length);
  for (let off = seg.data; off < end;) {
    const e = read(off);
    out.push(`${e.id}:${e.size}`);
    if (e.size < 0) break;
    off = e.data + e.size;
  }
  return out;
}

describe("WebM duration", () => {
  it("adds a Duration to Info when the recorder left it out, as MediaRecorder does", () => {
    const file = bytes(HEADER, segment(bytes(info(timecodeScale(), muxingApp), TRACKS, CLUSTER)));
    expect(webmDuration(file)).toBeNull();
    const r = patchWebmDuration(file, 10_250);
    expect(r.patched).toBe(true);
    expect(r.bytes.length).toBe(file.length + 11);
    expect(webmDuration(r.bytes)).toBe(10_250);
    // Info grew by the element; everything after it is untouched.
    expect(walk(r.bytes)).toEqual(["1a45dfa3", "18538067", `1549a966:${timecodeScale().length + muxingApp.length + 11}`, `1654ae6b:${TRACKS.length - 5}`, "1f43b675:-1"]);
    expect(r.bytes.subarray(r.bytes.length - CLUSTER.length)).toEqual(CLUSTER);
    expect(file).toEqual(bytes(HEADER, segment(bytes(info(timecodeScale(), muxingApp), TRACKS, CLUSTER)))); // the input is not changed
  });

  it("writes the duration in TimecodeScale ticks, and 1 ms ticks when there is none", () => {
    const micro = bytes(HEADER, segment(bytes(info(timecodeScale(1000), muxingApp), TRACKS, CLUSTER)));
    const r = patchWebmDuration(micro, 1500);
    expect(webmDuration(r.bytes)).toBe(1500);
    const at = r.bytes.length - CLUSTER.length - TRACKS.length - 8;
    expect(new DataView(r.bytes.buffer).getFloat64(at)).toBe(1_500_000);
    const none = patchWebmDuration(bytes(HEADER, segment(bytes(info(muxingApp), TRACKS, CLUSTER))), 2000);
    expect(webmDuration(none.bytes)).toBe(2000);
  });

  it("overwrites a Duration that is there, in place and at its own size", () => {
    const file = bytes(HEADER, segment(bytes(info(timecodeScale(), el([0x44, 0x89], f32(0))), TRACKS, CLUSTER)));
    const r = patchWebmDuration(file, 4000);
    expect(r.patched).toBe(true);
    expect(r.bytes.length).toBe(file.length);
    expect(webmDuration(r.bytes)).toBe(4000);
  });

  it("grows a Segment of known size and re-encodes a one-byte Info size that no longer fits", () => {
    const pad = el([0xec], new Uint8Array(110)); // a Void: Info of 119 bytes, its size one byte (at most 126)
    const small = el([0x15, 0x49, 0xa9, 0x66], bytes(timecodeScale(), pad), 1);
    const file = bytes(HEADER, segment(bytes(small, TRACKS, CLUSTER), true));
    const r = patchWebmDuration(file, 750);
    expect(r.patched).toBe(true);
    expect(r.bytes.length).toBe(file.length + 12); // 11 + one more size byte
    expect(webmDuration(r.bytes)).toBe(750);
    expect(walk(r.bytes)).toEqual(["1a45dfa3", "18538067", `1549a966:${small.length - 5 + 11}`, `1654ae6b:${TRACKS.length - 5}`, "1f43b675:-1"]);
  });

  it("moves SeekHead positions past Info, and not those before it", () => {
    const build = (tracksAt: number, infoAt: number) => {
      const sh = el([0x11, 0x4d, 0x9b, 0x74], bytes(seek([0x15, 0x49, 0xa9, 0x66], infoAt), seek([0x16, 0x54, 0xae, 0x6b], tracksAt)));
      return { sh, body: (i: Uint8Array) => bytes(sh, i, TRACKS, CLUSTER) };
    };
    const inf = info(timecodeScale(), muxingApp);
    const { sh } = build(0, 0);
    const infoAt = sh.length, tracksAt = sh.length + inf.length;
    const file = bytes(HEADER, segment(build(tracksAt, infoAt).body(inf)));
    const r = patchWebmDuration(file, 3000);
    expect(r.patched).toBe(true);
    // Read the positions back, and check each points at its element.
    const segData = HEADER.length + 4 + 8;
    const positions: number[] = [];
    for (let i = 0; i + 3 < r.bytes.length; i++) {
      if (r.bytes[i] === 0x53 && r.bytes[i + 1] === 0xac && r.bytes[i + 2] === 0x84) positions.push(new DataView(r.bytes.buffer).getUint32(i + 3));
    }
    expect(positions).toEqual([infoAt, tracksAt + 11]);
    expect(Array.from(r.bytes.subarray(segData + positions[0], segData + positions[0] + 4))).toEqual([0x15, 0x49, 0xa9, 0x66]);
    expect(Array.from(r.bytes.subarray(segData + positions[1], segData + positions[1] + 4))).toEqual([0x16, 0x54, 0xae, 0x6b]);
  });

  it("leaves alone what it cannot safely edit", () => {
    const cues = el([0x1c, 0x53, 0xbb, 0x6b], el([0xbb], new Uint8Array(2)));
    const withCues = bytes(HEADER, segment(bytes(info(timecodeScale()), cues, TRACKS, CLUSTER)));
    expect(patchWebmDuration(withCues, 1000)).toMatchObject({ patched: false, why: "it has Cues" });
    const noInfo = bytes(HEADER, segment(bytes(TRACKS, CLUSTER)));
    expect(patchWebmDuration(noInfo, 1000).patched).toBe(false);
    const garbage = Uint8Array.from([1, 2, 3, 4, 5]);
    const r = patchWebmDuration(garbage, 1000);
    expect(r.patched).toBe(false);
    expect(r.bytes).toBe(garbage);
    expect(patchWebmDuration(new Uint8Array(0), 1000).patched).toBe(false);
    const truncated = bytes(HEADER, segment(bytes(info(timecodeScale(), muxingApp), TRACKS, CLUSTER))).subarray(0, HEADER.length + 20);
    expect(patchWebmDuration(truncated, 1000).patched).toBe(false);
    expect(patchWebmDuration(bytes(HEADER, segment(bytes(info(timecodeScale()), TRACKS, CLUSTER))), 0).patched).toBe(false);
  });
});
