// IDs de chave: base64url dos bytes crus (internal/explorer/ids.go). Chaves
// podem não ser UTF-8; comparações são feitas em bytes.

export function idToBytes(id: string): Uint8Array {
  const b64 = id.replace(/-/g, "+").replace(/_/g, "/");
  const bin = atob(b64 + "===".slice((b64.length + 3) % 4));
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

export function bytesToId(b: Uint8Array): string {
  let bin = "";
  for (const x of b) bin += String.fromCharCode(x);
  return btoa(bin).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export const ROOT_ID = ""; // prefixo vazio

export function startsWith(b: Uint8Array, prefix: Uint8Array): boolean {
  if (prefix.length > b.length) return false;
  for (let i = 0; i < prefix.length; i++) if (b[i] !== prefix[i]) return false;
  return true;
}

const decoder = new TextDecoder("utf-8", { fatal: false });

/** Texto exibível de um ID (bytes inválidos viram �; os nomes vêm do backend quando possível). */
export function displayOf(id: string): string {
  return decoder.decode(idToBytes(id));
}

/**
 * Prefixos ancestrais (pastas) de uma chave ou pasta, da raiz até o pai:
 * "/a/b/c" com "/" → ["", "/", "/a/", "/a/b/"].
 */
export function ancestorPrefixes(id: string, sep: string): string[] {
  const b = idToBytes(id);
  const s = sep.charCodeAt(0);
  const out = [ROOT_ID];
  for (let i = 0; i < b.length - 1; i++) {
    if (b[i] === s) out.push(bytesToId(b.slice(0, i + 1)));
  }
  return out;
}

/** Segmentos para breadcrumb: [{label, prefixId}] até o pai; o último é a própria chave. */
export function breadcrumb(id: string, sep: string): { label: string; prefixId: string }[] {
  const b = idToBytes(id);
  const s = sep.charCodeAt(0);
  const out: { label: string; prefixId: string }[] = [];
  let start = 0;
  for (let i = 0; i < b.length; i++) {
    if (b[i] === s) {
      const seg = decoder.decode(b.slice(start, i));
      out.push({ label: seg === "" ? sep : seg, prefixId: bytesToId(b.slice(0, i + 1)) });
      start = i + 1;
    }
  }
  if (start < b.length) out.push({ label: decoder.decode(b.slice(start)), prefixId: "" });
  return out;
}

/** ID de um caminho digitado (texto UTF-8). */
export function textToId(s: string): string {
  return bytesToId(new TextEncoder().encode(s));
}

/** Prefixo pai (pasta) de uma chave ou pasta; raiz se não houver separador. */
export function parentPrefix(id: string, sep: string): string {
  const a = ancestorPrefixes(id, sep);
  return a[a.length - 1];
}
