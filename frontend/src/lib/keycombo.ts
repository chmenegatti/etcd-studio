/**
 * Combinações de teclas no formato "Ctrl+Shift+P" (mesmo formato validado no
 * Go, internal/settings). Ctrl inclui Cmd (metaKey) no macOS.
 */

const named: Record<string, string> = {
  " ": "Space", Escape: "Escape", Enter: "Enter", Tab: "Tab", Backspace: "Backspace", Delete: "Delete", Insert: "Insert",
  Home: "Home", End: "End", PageUp: "PageUp", PageDown: "PageDown",
  ArrowUp: "ArrowUp", ArrowDown: "ArrowDown", ArrowLeft: "ArrowLeft", ArrowRight: "ArrowRight",
};
const punct = new Set([",", ".", "/", ";", "'", "[", "]", "\\", "=", "-", "`"]);
const codePunct: Record<string, string> = {
  Comma: ",", Period: ".", Slash: "/", Semicolon: ";", Quote: "'", BracketLeft: "[", BracketRight: "]",
  Backslash: "\\", Equal: "=", Minus: "-", Backquote: "`",
};

/** Tecla principal do evento, independente do Shift e do layout ("!" → "1"). */
function mainKey(e: Pick<KeyboardEvent, "key" | "code">): string | null {
  if (/^Key[A-Z]$/.test(e.code)) return e.code.slice(3);
  if (/^Digit[0-9]$/.test(e.code)) return e.code.slice(5);
  if (/^F([1-9]|1[0-2])$/.test(e.key)) return e.key;
  if (named[e.key]) return named[e.key];
  if (codePunct[e.code]) return codePunct[e.code];
  if (e.key.length === 1) {
    if (/[a-z]/i.test(e.key)) return e.key.toUpperCase();
    if (/[0-9]/.test(e.key) || punct.has(e.key)) return e.key;
  }
  return null; // só modificador, ou tecla sem nome estável
}

export function comboFromEvent(e: Pick<KeyboardEvent, "key" | "code" | "ctrlKey" | "metaKey" | "altKey" | "shiftKey">): string | null {
  const k = mainKey(e);
  if (!k) return null;
  const parts: string[] = [];
  if (e.ctrlKey || e.metaKey) parts.push("Ctrl");
  if (e.altKey) parts.push("Alt");
  if (e.shiftKey) parts.push("Shift");
  parts.push(k);
  return parts.join("+");
}

/** Normaliza a ordem dos modificadores ("Shift+Ctrl+p" → "Ctrl+Shift+P"). */
export function normalizeCombo(c: string): string {
  const parts = c.split("+").filter(Boolean);
  const key = parts.pop() ?? "";
  const mods = new Set(parts.map((p) => p.toLowerCase()));
  const out: string[] = [];
  if (mods.has("ctrl") || mods.has("meta") || mods.has("cmd")) out.push("Ctrl");
  if (mods.has("alt")) out.push("Alt");
  if (mods.has("shift")) out.push("Shift");
  out.push(key.length === 1 ? key.toUpperCase() : key);
  return out.join("+");
}

/** Combinação que pode virar atalho global: com Ctrl/Alt, ou tecla F. */
export function isAssignable(c: string): boolean {
  return /^(Ctrl|Alt)\+/.test(c) || /(^|\+)F([1-9]|1[0-2])$/.test(c);
}

/** Atalhos do sistema/WebView que não podem ser trocados com segurança. */
export const reserved = new Set(["Ctrl+C", "Ctrl+V", "Ctrl+X", "Ctrl+A", "Ctrl+Z", "Ctrl+Y", "Ctrl+Shift+Z", "Ctrl+S", "Ctrl+F", "Ctrl+Q", "Alt+F4"]);
