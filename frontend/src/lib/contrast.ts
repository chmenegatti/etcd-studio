/** Contraste WCAG 2.x entre cores #rrggbb. Sem dependências (roda no Node puro). */

export function luminance(hex: string): number {
  const n = parseInt(hex.slice(1, 7), 16);
  const ch = [(n >> 16) & 255, (n >> 8) & 255, n & 255].map((v) => {
    const c = v / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * ch[0] + 0.7152 * ch[1] + 0.0722 * ch[2];
}

export function contrast(a: string, b: string): number {
  const [x, y] = [luminance(a), luminance(b)].sort((p, q) => q - p);
  return (x + 0.05) / (y + 0.05);
}

/** AA para texto normal. */
export const AA = 4.5;

/** Texto legível sobre a cor: preto ou branco, o que contrastar mais. */
export function readableOn(bg: string): string {
  return contrast("#ffffff", bg) >= contrast("#0b0f17", bg) ? "#ffffff" : "#0b0f17";
}

export function isHex(v: string): boolean {
  return /^#[0-9a-fA-F]{6}$/.test(v);
}
