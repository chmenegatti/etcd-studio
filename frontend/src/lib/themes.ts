/**
 * Temas do app: 10 escuros e 5 claros. Cada tema define a mesma paleta; os
 * tokens derivados (vidro, brilhos, sombra) saem dela em `themeVars`.
 *
 * Contraste AA (4,5:1) verificado por `npm run contrast` e pelo teste
 * `themes.test.ts` — veja `contrastChecks` para os pares exigidos.
 * Sem imports do app: o script roda no Node puro.
 */
import { contrast, readableOn } from "./contrast.ts";

export interface Palette {
  bg: string;
  bgElevated: string;
  surface: string;
  surfaceHover: string;
  border: string;
  borderStrong: string;
  text: string;
  textMuted: string;
  textFaint: string;
  track: string;
  accent: string;
  accentFg: string;
  accentFrom: string;
  accentTo: string;
  accent2: string;
  accent2Light: string;
  accent2Fg: string;
  success: string;
  warning: string;
  danger: string;
  envDev: string;
  envHml: string;
  envQa: string;
  envProd: string;
}

export interface Theme {
  id: string;
  dark: boolean;
  palette: Palette;
}

export const themes: Theme[] = [
  // ——— escuros ———
  {
    id: "studio-dark",
    dark: true,
    palette: {
      bg: "#101b2f", bgElevated: "#1a2238", surface: "#202b49", surfaceHover: "#293754",
      border: "#3a4666", borderStrong: "#5b6686", text: "#e8edf7", textMuted: "#959fbf", textFaint: "#8b95af", track: "#3d4a6c",
      accent: "#00b7be", accentFg: "#04121c", accentFrom: "#0090ca", accentTo: "#03d9b0",
      accent2: "#7e57fb", accent2Light: "#9f7cfe", accent2Fg: "#ffffff",
      success: "#03d9b0", warning: "#f59e0b", danger: "#ef6767",
      envDev: "#22c55e", envHml: "#f59e0b", envQa: "#5994f6", envProd: "#ef6767",
    },
  },
  {
    id: "midnight",
    dark: true,
    palette: {
      bg: "#0a0e17", bgElevated: "#111724", surface: "#161e2e", surfaceHover: "#1e2840",
      border: "#2a3550", borderStrong: "#45537a", text: "#e6ebf5", textMuted: "#9aa6c4", textFaint: "#7d89a8", track: "#2e3a56",
      accent: "#4aa3ff", accentFg: "#04101f", accentFrom: "#3b82f6", accentTo: "#60c5ff",
      accent2: "#a041f7", accent2Light: "#c084fc", accent2Fg: "#ffffff",
      success: "#34d399", warning: "#fbbf24", danger: "#f87171",
      envDev: "#4ade80", envHml: "#fbbf24", envQa: "#60a5fa", envProd: "#f87171",
    },
  },
  {
    id: "graphite",
    dark: true,
    palette: {
      bg: "#161618", bgElevated: "#1d1d20", surface: "#242428", surfaceHover: "#2e2e33",
      border: "#3a3a40", borderStrong: "#55555d", text: "#ececef", textMuted: "#a1a1aa", textFaint: "#8b8b93", track: "#3f3f46",
      accent: "#60a5fa", accentFg: "#0b1220", accentFrom: "#3b82f6", accentTo: "#93c5fd",
      accent2: "#8552f6", accent2Light: "#a78bfa", accent2Fg: "#ffffff",
      success: "#4ade80", warning: "#facc15", danger: "#f87171",
      envDev: "#4ade80", envHml: "#facc15", envQa: "#60a5fa", envProd: "#f87171",
    },
  },
  {
    id: "forest",
    dark: true,
    palette: {
      bg: "#0e1712", bgElevated: "#14201a", surface: "#1a2a21", surfaceHover: "#22362a",
      border: "#2f4a3a", borderStrong: "#4a6b57", text: "#e4f1e8", textMuted: "#9cb8a6", textFaint: "#7f9c8a", track: "#30473a",
      accent: "#34d399", accentFg: "#04140d", accentFrom: "#10b981", accentTo: "#a3e635",
      accent2: "#705df2", accent2Light: "#a59cf7", accent2Fg: "#ffffff",
      success: "#4ade80", warning: "#facc15", danger: "#fb7185",
      envDev: "#4ade80", envHml: "#facc15", envQa: "#7dd3fc", envProd: "#fb7185",
    },
  },
  {
    id: "ember",
    dark: true,
    palette: {
      bg: "#1a1210", bgElevated: "#221815", surface: "#2b1f1b", surfaceHover: "#372823",
      border: "#4a3730", borderStrong: "#6d5248", text: "#f5e9e4", textMuted: "#c0a69c", textFaint: "#a08a81", track: "#4d3a33",
      accent: "#fb923c", accentFg: "#1c0d03", accentFrom: "#f97316", accentTo: "#fbbf24",
      accent2: "#db2777", accent2Light: "#f472b6", accent2Fg: "#ffffff",
      success: "#4ade80", warning: "#facc15", danger: "#f87171",
      envDev: "#4ade80", envHml: "#facc15", envQa: "#7dd3fc", envProd: "#f87171",
    },
  },
  {
    id: "amethyst",
    dark: true,
    palette: {
      bg: "#15112a", bgElevated: "#1c1735", surface: "#241e42", surfaceHover: "#2e2752",
      border: "#3e3566", borderStrong: "#5d528a", text: "#eee9fb", textMuted: "#aea4cf", textFaint: "#9086b4", track: "#3f366a",
      accent: "#c084fc", accentFg: "#16052b", accentFrom: "#a855f7", accentTo: "#f0abfc",
      accent2: "#08819e", accent2Light: "#22d3ee", accent2Fg: "#ffffff",
      success: "#34d399", warning: "#fbbf24", danger: "#fb7185",
      envDev: "#4ade80", envHml: "#fbbf24", envQa: "#7dd3fc", envProd: "#fb7185",
    },
  },
  {
    id: "ocean",
    dark: true,
    palette: {
      bg: "#081c24", bgElevated: "#0d2530", surface: "#122e3b", surfaceHover: "#183a4a",
      border: "#24505f", borderStrong: "#3d6d7e", text: "#e2f3f8", textMuted: "#98bfcb", textFaint: "#7ba3b0", track: "#24505f",
      accent: "#22d3ee", accentFg: "#03161c", accentFrom: "#0ea5e9", accentTo: "#2dd4bf",
      accent2: "#5e61f1", accent2Light: "#a5b4fc", accent2Fg: "#ffffff",
      success: "#34d399", warning: "#fbbf24", danger: "#f87171",
      envDev: "#4ade80", envHml: "#fbbf24", envQa: "#93c5fd", envProd: "#f87171",
    },
  },
  {
    id: "carbon",
    dark: true,
    palette: {
      bg: "#000000", bgElevated: "#0a0a0a", surface: "#121212", surfaceHover: "#1f1f1f",
      border: "#3d3d3d", borderStrong: "#7a7a7a", text: "#ffffff", textMuted: "#cfcfcf", textFaint: "#b0b0b0", track: "#4a4a4a",
      accent: "#ffd60a", accentFg: "#000000", accentFrom: "#ffb703", accentTo: "#ffe566",
      accent2: "#5ac8fa", accent2Light: "#8fdcff", accent2Fg: "#000000",
      success: "#5af78e", warning: "#ffd60a", danger: "#ff6b6b",
      envDev: "#5af78e", envHml: "#ffd60a", envQa: "#8fdcff", envProd: "#ff6b6b",
    },
  },
  {
    id: "dusk",
    dark: true,
    palette: {
      bg: "#1a1a2e", bgElevated: "#212138", surface: "#292944", surfaceHover: "#333352",
      border: "#44446a", borderStrong: "#62628e", text: "#ecebf7", textMuted: "#aeadcc", textFaint: "#9190b2", track: "#44446a",
      accent: "#f9a8d4", accentFg: "#2a0619", accentFrom: "#f472b6", accentTo: "#fcd34d",
      accent2: "#4566f7", accent2Light: "#93c5fd", accent2Fg: "#ffffff",
      success: "#6ee7b7", warning: "#fcd34d", danger: "#fca5a5",
      envDev: "#6ee7b7", envHml: "#fcd34d", envQa: "#93c5fd", envProd: "#fca5a5",
    },
  },
  {
    id: "slate",
    dark: true,
    palette: {
      bg: "#1c2128", bgElevated: "#22282f", surface: "#2a313a", surfaceHover: "#343c46",
      border: "#434d59", borderStrong: "#5f6b79", text: "#e9edf1", textMuted: "#a9b3be", textFaint: "#919ba6", track: "#434d59",
      accent: "#fbbf24", accentFg: "#1a1203", accentFrom: "#f59e0b", accentTo: "#fde047",
      accent2: "#186df6", accent2Light: "#93c5fd", accent2Fg: "#ffffff",
      success: "#4ade80", warning: "#fdba74", danger: "#f87171",
      envDev: "#4ade80", envHml: "#fdba74", envQa: "#93c5fd", envProd: "#f87171",
    },
  },
  // ——— claros ———
  {
    id: "studio-light",
    dark: false,
    palette: {
      bg: "#eef1f8", bgElevated: "#f6f8fc", surface: "#ffffff", surfaceHover: "#f0f3fa",
      border: "#d7dcea", borderStrong: "#b3bbd2", text: "#17203a", textMuted: "#4f5a7a", textFaint: "#626c8e", track: "#d7dcea",
      accent: "#007a81", accentFg: "#ffffff", accentFrom: "#0077a8", accentTo: "#008568",
      accent2: "#6b46f0", accent2Light: "#7248fb", accent2Fg: "#ffffff",
      success: "#007b63", warning: "#af5109", danger: "#d62222",
      envDev: "#147c3b", envHml: "#af5109", envQa: "#1d4ed8", envProd: "#d62222",
    },
  },
  {
    id: "paper",
    dark: false,
    palette: {
      bg: "#f4f2ec", bgElevated: "#f9f8f4", surface: "#ffffff", surfaceHover: "#f1efe8",
      border: "#dedad0", borderStrong: "#bdb7a8", text: "#1f1d1a", textMuted: "#5c574e", textFaint: "#6f6a60", track: "#dedad0",
      accent: "#1d4ed8", accentFg: "#ffffff", accentFrom: "#2563eb", accentTo: "#7c3aed",
      accent2: "#7e22ce", accent2Light: "#7e22ce", accent2Fg: "#ffffff",
      success: "#147c3b", warning: "#9c5f07", danger: "#b91c1c",
      envDev: "#147c3b", envHml: "#9c5f07", envQa: "#1d4ed8", envProd: "#b91c1c",
    },
  },
  {
    id: "sand",
    dark: false,
    palette: {
      bg: "#f2e9d8", bgElevated: "#f7f1e4", surface: "#fdfaf3", surfaceHover: "#efe5d1",
      border: "#dccfb5", borderStrong: "#bfae8c", text: "#2b2216", textMuted: "#5f513b", textFaint: "#6e5f47", track: "#dccfb5",
      accent: "#9a4a07", accentFg: "#ffffff", accentFrom: "#b45309", accentTo: "#9d6e04",
      accent2: "#0f766e", accent2Light: "#0f766e", accent2Fg: "#ffffff",
      success: "#166534", warning: "#92400e", danger: "#b91c1c",
      envDev: "#166534", envHml: "#92400e", envQa: "#1e40af", envProd: "#b91c1c",
    },
  },
  {
    id: "mint",
    dark: false,
    palette: {
      bg: "#eaf5ef", bgElevated: "#f3faf6", surface: "#ffffff", surfaceHover: "#e5f2eb",
      border: "#cfe3d8", borderStrong: "#a5c6b4", text: "#13261c", textMuted: "#45604f", textFaint: "#566f60", track: "#cfe3d8",
      accent: "#047857", accentFg: "#ffffff", accentFrom: "#058760", accentTo: "#0d857c",
      accent2: "#6d28d9", accent2Light: "#6d28d9", accent2Fg: "#ffffff",
      success: "#147c3b", warning: "#9c5f07", danger: "#be123c",
      envDev: "#147c3b", envHml: "#9c5f07", envQa: "#1d4ed8", envProd: "#be123c",
    },
  },
  {
    id: "daylight",
    dark: false,
    palette: {
      bg: "#ffffff", bgElevated: "#ffffff", surface: "#ffffff", surfaceHover: "#eeeeee",
      border: "#8a8a8a", borderStrong: "#3d3d3d", text: "#000000", textMuted: "#2e2e2e", textFaint: "#454545", track: "#bdbdbd",
      accent: "#0040c1", accentFg: "#ffffff", accentFrom: "#0040c1", accentTo: "#6a00b8",
      accent2: "#7a00b0", accent2Light: "#7a00b0", accent2Fg: "#ffffff",
      success: "#006b2e", warning: "#8a4b00", danger: "#b00020",
      envDev: "#006b2e", envHml: "#8a4b00", envQa: "#0040c1", envProd: "#b00020",
    },
  },
];

export const themeIds = themes.map((t) => t.id);

export function findTheme(id: string): Theme | undefined {
  return themes.find((t) => t.id === id);
}

/** Cores que o usuário pode trocar (vazio = a do tema). */
export interface ColorOverrides {
  accent?: string;
  accent2?: string;
}

/** Paleta efetiva: tema + cores personalizadas (texto sobre elas recalculado). */
export function effectivePalette(theme: Theme, o: ColorOverrides = {}): Palette {
  const p = { ...theme.palette };
  if (o.accent) {
    p.accent = o.accent;
    p.accentFrom = o.accent;
    p.accentTo = o.accent;
    p.accentFg = readableOn(o.accent);
  }
  if (o.accent2) {
    p.accent2 = o.accent2;
    p.accent2Light = o.accent2;
    p.accent2Fg = readableOn(o.accent2);
  }
  return p;
}

const rgb = (hex: string) => {
  const n = parseInt(hex.slice(1, 7), 16);
  return `${(n >> 16) & 255} ${(n >> 8) & 255} ${n & 255}`;
};

/** Variáveis CSS do tema (as mesmas que o index.css define para o Studio). */
export function themeVars(p: Palette, dark: boolean, opacity = 1): Record<string, string> {
  const glass = Math.round(Math.min(opacity, dark ? 0.72 : 0.8) * 100) / 100;
  return {
    "--bg": p.bg,
    "--bg-elevated": p.bgElevated,
    "--surface": p.surface,
    "--surface-hover": p.surfaceHover,
    "--surface-glass": `rgb(${rgb(p.surface)} / ${glass})`,
    "--border": p.border,
    "--border-strong": p.borderStrong,
    "--text": p.text,
    "--text-muted": p.textMuted,
    "--text-faint": p.textFaint,
    "--track": p.track,
    "--accent": p.accent,
    "--accent-fg": p.accentFg,
    "--accent-from": p.accentFrom,
    "--accent-via": p.accent,
    "--accent-to": p.accentTo,
    "--accent-2": p.accent2,
    "--accent-2-light": p.accent2Light,
    "--accent-2-fg": p.accent2Fg,
    "--success": p.success,
    "--warning": p.warning,
    "--danger": p.danger,
    "--env-dev": p.envDev,
    "--env-hml": p.envHml,
    "--env-qa": p.envQa,
    "--env-prod": p.envProd,
    "--shadow": dark ? "0 8px 28px rgb(0 0 0 / 0.35)" : "0 8px 24px rgb(23 32 58 / 0.12)",
    "--glow-accent": `0 0 0 1px rgb(${rgb(p.accent)} / 0.55), 0 0 14px rgb(${rgb(p.accent)} / ${dark ? 0.25 : 0.15})`,
    "--glow-accent-2": `0 0 0 1px rgb(${rgb(p.accent2)} / 0.6), 0 0 14px rgb(${rgb(p.accent2)} / ${dark ? 0.25 : 0.15})`,
    "--panel-opacity": String(opacity),
  };
}

/**
 * Pares de contraste exigidos (AA, 4,5:1):
 * - texto, texto secundário e texto discreto sobre os quatro fundos;
 * - cores usadas como texto (destaque, sintaxe, estados, ambientes) sobre
 *   fundo, fundo elevado e superfície;
 * - texto dos botões sobre as cores de destaque (e as pontas do gradiente).
 * Bordas não entram (os campos também se distinguem pelo fundo).
 */
export function contrastChecks(p: Palette): { fg: string; bg: string; ratio: number }[] {
  const out: { fg: string; bg: string; ratio: number }[] = [];
  const add = (fg: keyof Palette, bg: keyof Palette) => out.push({ fg, bg, ratio: contrast(p[fg], p[bg]) });
  for (const fg of ["text", "textMuted"] as const)
    for (const bg of ["bg", "bgElevated", "surface", "surfaceHover"] as const) add(fg, bg);
  for (const fg of ["textFaint", "accent", "accent2Light", "success", "warning", "danger", "envDev", "envHml", "envQa", "envProd"] as const)
    for (const bg of ["bg", "bgElevated", "surface"] as const) add(fg, bg);
  add("accentFg", "accent");
  add("accentFg", "accentFrom"); // pílula selecionada usa o gradiente
  add("accentFg", "accentTo");
  add("accent2Fg", "accent2");
  return out;
}
