// A WebM recorded with MediaRecorder (Firefox and Chrome) has no Duration
// in its Segment Info: it is written while recording, before the length is
// known, so players cannot seek it. This writes the Duration in, a small
// EBML edit, without a dependency.
//
// EBML: an element is an ID (1-4 bytes, its length marker kept), a size
// (a variable-length integer, 1-8 bytes: leading zero bits + 1 is the
// length, the marker bit is dropped; all value bits set means "unknown",
// as MediaRecorder writes the Segment and its Clusters), then the data.
// The file is the EBML header, then one Segment holding Info, Tracks and
// the Clusters (in that order from MediaRecorder; a SeekHead first is
// allowed). Info holds TimecodeScale (ns per tick, default 1 ms) and,
// once patched, Duration: a float in ticks.
//
// The Duration goes at the end of Info: Info's size grows by 11 bytes
// (and the Segment's, when it has one), and SeekHead positions past Info
// move with it. A file with Cues before its first Cluster, or a SeekHead
// that points at Cues, is left as it is (the Cues' cluster positions would
// need moving too); so is anything this does not understand.

const EBML = 0x1a45dfa3, SEGMENT = 0x18538067, INFO = 0x1549a966, SEEKHEAD = 0x114d9b74, CLUSTER = 0x1f43b675, CUES = 0x1c53bb6b;
const TIMECODESCALE = 0x2ad7b1, DURATION = 0x4489, SEEK = 0x4dbb, SEEKID = 0x53ab, SEEKPOSITION = 0x53ac;

/** A variable-length integer at off: its length in bytes and value (unknown: all value bits set). */
function vint(b: Uint8Array, off: number): { len: number; value: number; unknown: boolean } | null {
  if (off >= b.length) return null;
  const first = b[off];
  if (first === 0) return null; // longer than 8 bytes: not EBML we write or read
  let len = 1;
  while (!(first & (0x80 >> (len - 1)))) len++;
  if (off + len > b.length) return null;
  let value = first & (0xff >> len);
  let ones = value === 0xff >> len;
  for (let i = 1; i < len; i++) {
    value = value * 256 + b[off + i];
    if (b[off + i] !== 0xff) ones = false;
  }
  return { len, value, unknown: ones };
}

/** An element's ID at off (with its marker bits, as IDs are written). */
function elementId(b: Uint8Array, off: number): { len: number; id: number } | null {
  if (off >= b.length) return null;
  const first = b[off];
  let len = 1;
  while (len <= 4 && !(first & (0x80 >> (len - 1)))) len++;
  if (len > 4 || off + len > b.length) return null;
  let id = 0;
  for (let i = 0; i < len; i++) id = id * 256 + b[off + i];
  return { len, id };
}

interface El { id: number; start: number; sizeAt: number; sizeLen: number; data: number; size: number; unknown: boolean }

/** The element at off, or null when it does not parse within the bytes. */
function element(b: Uint8Array, off: number): El | null {
  const id = elementId(b, off);
  if (!id) return null;
  const sz = vint(b, off + id.len);
  if (!sz) return null;
  const data = off + id.len + sz.len;
  if (!sz.unknown && data + sz.value > b.length) return null;
  return { id: id.id, start: off, sizeAt: off + id.len, sizeLen: sz.len, data, size: sz.value, unknown: sz.unknown };
}

/** The children of [from, to): stops at the first that does not parse or has an unknown size (that one included). */
function children(b: Uint8Array, from: number, to: number): El[] {
  const out: El[] = [];
  for (let off = from; off < to;) {
    const e = element(b, off);
    if (!e) break;
    out.push(e);
    if (e.unknown) break;
    off = e.data + e.size;
  }
  return out;
}

function readUint(b: Uint8Array, off: number, len: number): number {
  let v = 0;
  for (let i = 0; i < len; i++) v = v * 256 + b[off + i];
  return v;
}

/** Writes v as a len-byte big-endian unsigned integer; false when it does not fit. */
function writeUint(b: Uint8Array, off: number, len: number, v: number): boolean {
  if (v < 0 || v >= 2 ** (8 * len) || v > Number.MAX_SAFE_INTEGER) return false;
  for (let i = len - 1; i >= 0; i--) { b[off + i] = v % 256; v = Math.floor(v / 256); }
  return true;
}

/** A size as a len-byte vint; null when it does not fit (all value bits set is reserved for "unknown"). */
function sizeBytes(v: number, len: number): Uint8Array | null {
  if (len < 1 || len > 8 || v < 0 || v >= 2 ** (7 * len) - 1) return null;
  const out = new Uint8Array(len);
  let x = v;
  for (let i = len - 1; i >= 0; i--) { out[i] = x % 256; x = Math.floor(x / 256); }
  out[0] |= 0x80 >> (len - 1);
  return out;
}

/** The segment's top-level children before the first Cluster, and the Segment itself. */
function layoutOf(b: Uint8Array): { seg: El; top: El[] } | null {
  const head = element(b, 0);
  if (!head || head.id !== EBML || head.unknown) return null;
  const seg = element(b, head.data + head.size);
  if (!seg || seg.id !== SEGMENT) return null;
  const end = seg.unknown ? b.length : seg.data + seg.size;
  const top: El[] = [];
  for (const e of children(b, seg.data, end)) {
    if (e.id === CLUSTER) break;
    top.push(e);
    if (e.unknown) return null; // only Clusters may be of unknown size
  }
  return { seg, top };
}

/** The Duration in ms a WebM says it lasts; null when it has none (or is not one this understands). */
export function webmDuration(b: Uint8Array): number | null {
  const l = layoutOf(b);
  const info = l?.top.find((e) => e.id === INFO);
  if (!info) return null;
  const kids = children(b, info.data, info.data + info.size);
  const sc = kids.find((e) => e.id === TIMECODESCALE);
  const scale = sc ? readUint(b, sc.data, sc.size) : 1e6;
  const d = kids.find((e) => e.id === DURATION);
  if (!d || (d.size !== 4 && d.size !== 8)) return null;
  const v = new DataView(b.buffer, b.byteOffset + d.data, d.size);
  return ((d.size === 8 ? v.getFloat64(0) : v.getFloat32(0)) * scale) / 1e6;
}

/**
 * The WebM with its Duration set to ms: written over one it has, else
 * added to Info. patched: false (and the bytes unchanged) when the file is
 * not one this can safely edit; why says what stopped it.
 */
export function patchWebmDuration(input: Uint8Array, ms: number): { bytes: Uint8Array; patched: boolean; why?: string } {
  const no = (why: string) => ({ bytes: input, patched: false, why });
  if (!(ms > 0) || !Number.isFinite(ms)) return no("no duration to write");
  const l = layoutOf(input);
  if (!l) return no("not a WebM this understands");
  const { seg, top } = l;
  const info = top.find((e) => e.id === INFO);
  if (!info) return no("no Info before the first Cluster");
  if (top.some((e) => e.id === CUES)) return no("it has Cues");
  const kids = children(input, info.data, info.data + info.size);
  const sc = kids.find((e) => e.id === TIMECODESCALE);
  const scale = sc ? readUint(input, sc.data, sc.size) : 1e6;
  if (!(scale > 0)) return no("a TimecodeScale of 0");
  const ticks = (ms * 1e6) / scale;
  const b = input.slice();

  const had = kids.find((e) => e.id === DURATION);
  if (had) {
    const v = new DataView(b.buffer, had.data, had.size);
    if (had.size === 8) v.setFloat64(0, ticks);
    else if (had.size === 4) v.setFloat32(0, ticks);
    else return no("a Duration of an odd size");
    return { bytes: b, patched: true };
  }

  // Added at Info's end: ID 44 89, size 8 (as a one-byte vint: 0x88), a float64.
  const dur = new Uint8Array(11);
  dur[0] = 0x44; dur[1] = 0x89; dur[2] = 0x88;
  new DataView(dur.buffer).setFloat64(3, ticks);
  const infoSize = info.size + dur.length;
  let newSize = sizeBytes(infoSize, info.sizeLen);
  for (let len = 1; !newSize && len <= 8; len++) newSize = sizeBytes(infoSize, len);
  if (!newSize) return no("Info is too big");
  const delta = dur.length + newSize.length - info.sizeLen;

  // Positions in the SeekHead are from the Segment's data; what lies past Info moves by delta.
  const infoRel = info.start - seg.data;
  for (const sh of top.filter((e) => e.id === SEEKHEAD)) {
    for (const seek of children(b, sh.data, sh.data + sh.size)) {
      if (seek.id !== SEEK) continue;
      const parts = children(b, seek.data, seek.data + seek.size);
      const id = parts.find((e) => e.id === SEEKID);
      const pos = parts.find((e) => e.id === SEEKPOSITION);
      if (!id || !pos) continue;
      if (readUint(b, id.data, id.size) === CUES) return no("its SeekHead points at Cues");
      const p = readUint(b, pos.data, pos.size);
      if (p > infoRel && !writeUint(b, pos.data, pos.size, p + delta)) return no("a SeekPosition would not fit");
    }
  }
  if (!seg.unknown) {
    const s = sizeBytes(seg.size + delta, seg.sizeLen);
    if (!s) return no("the Segment's size would not fit");
    b.set(s, seg.sizeAt);
  }

  const end = info.data + info.size;
  const out = new Uint8Array(b.length + delta);
  out.set(b.subarray(0, info.sizeAt), 0);
  out.set(newSize, info.sizeAt);
  out.set(b.subarray(info.data, end), info.sizeAt + newSize.length);
  out.set(dur, end + newSize.length - info.sizeLen);
  out.set(b.subarray(end), end + delta);
  return { bytes: out, patched: true };
}
