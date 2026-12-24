/** What the bytes of a message read as. They arrive as base64; `null` is a
 *  message without a key, or a deletion. */

export const FORMATS = ['auto', 'json', 'text', 'hex', 'base64', 'integer'] as const;
export type Format = (typeof FORMATS)[number];
/** What a value was drawn as: `auto` always ends as one of the others. */
export type Drawn = Exclude<Format, 'auto'>;

export interface Reading {
  as: Drawn;
  text: string;
  /** The bytes are not what was asked for, and are drawn as `as` instead. */
  fallback: boolean;
}

export function bytesOf(base64: string): Uint8Array {
  const raw = atob(base64);
  return Uint8Array.from(raw, (c) => c.charCodeAt(0));
}

/** UTF-8 with no control character but the ones a text has; `cut` allows the
 *  last character to be half there. */
function textOf(bytes: Uint8Array, cut: boolean): string | undefined {
  try {
    const text = new TextDecoder('utf-8', { fatal: true }).decode(bytes, { stream: cut });
    // eslint-disable-next-line no-control-regex
    return /[\u0000-\u0008\u000e-\u001f]/.test(text) ? undefined : text;
  } catch {
    return undefined;
  }
}

/** JSON laid out by moving its spaces alone. It is never parsed and written
 *  back: a number past 2^53 would come out changed. */
export function layOut(json: string): string {
  let out = '';
  let depth = 0;
  const line = () => `\n${'  '.repeat(depth)}`;
  for (const token of json.match(/"(?:\\.|[^"\\])*"|[{}[\],:]|[^\s"{}[\],:]+/g) ?? []) {
    if (token === '}' || token === ']') {
      depth -= 1;
      out = /[{[]\s*$/.test(out) && !out.trimEnd().endsWith('"') ? out.trimEnd() + token : out + line() + token;
    } else if (token === '{' || token === '[') {
      depth += 1;
      out += token + line();
    } else if (token === ',') out += token + line();
    else if (token === ':') out += ': ';
    else out += token;
  }
  return out;
}

function jsonOf(text: string | undefined): string | undefined {
  if (text === undefined || !/^\s*[{["\-\dtfn]/.test(text)) return undefined;
  try {
    JSON.parse(text);
    return layOut(text);
  } catch {
    return undefined;
  }
}

/** A signed big-endian integer, as Kafka's own serializers write it. */
function integerOf(bytes: Uint8Array): string | undefined {
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  switch (bytes.length) {
    case 1:
      return String(view.getInt8(0));
    case 2:
      return String(view.getInt16(0));
    case 4:
      return String(view.getInt32(0));
    case 8:
      return String(view.getBigInt64(0));
    default:
      return undefined;
  }
}

const hexOf = (bytes: Uint8Array) => Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join(' ');

/** Reads base64 bytes as `format`, or as what they can be read as. `size` is
 *  the whole size: more than what is here when it was cut. */
export function readAs(base64: string, format: Format, size: number): Reading {
  const bytes = bytesOf(base64);
  if (format === 'base64') return { as: 'base64', text: base64, fallback: false };
  if (format === 'hex') return { as: 'hex', text: hexOf(bytes), fallback: false };
  if (format === 'integer') {
    const n = size === bytes.length ? integerOf(bytes) : undefined;
    return n === undefined ? { as: 'hex', text: hexOf(bytes), fallback: true } : { as: 'integer', text: n, fallback: false };
  }
  const text = textOf(bytes, size > bytes.length);
  if (text === undefined) return { as: 'hex', text: hexOf(bytes), fallback: format !== 'auto' };
  if (format === 'text') return { as: 'text', text, fallback: false };
  const json = jsonOf(text);
  // A lone word or number is JSON too; drawn as the text it is.
  if (json !== undefined && (format === 'json' || /^\s*[{[]/.test(text))) return { as: 'json', text: json, fallback: false };
  return { as: 'text', text, fallback: format === 'json' };
}
