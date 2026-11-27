import type { Appearance } from "@bindings/settings/models";
import { effectivePalette, findTheme, themeVars, type Theme } from "./themes";

export type ThemeId = string;

/** Resolve a preferência ("system" | tema) para um tema concreto. */
export function resolveTheme(pref: string, systemDark: boolean): Theme {
  return findTheme(pref) ?? findTheme(systemDark ? "studio-dark" : "studio-light")!;
}

const SANS = '"Inter Variable", ui-sans-serif, system-ui, sans-serif';
const MONO = '"JetBrains Mono Variable", ui-monospace, monospace';
const iconScale: Record<string, string> = { small: "0.875", normal: "1", large: "1.2" };

/** Variáveis da aparência personalizada (fontes, tamanhos, cores). */
export function appearanceVars(theme: Theme, a: Appearance): Record<string, string> {
  const p = effectivePalette(theme, { accent: a.accentColor || undefined, accent2: a.accent2Color || undefined });
  return {
    ...themeVars(p, theme.dark, 1 - a.transparency / 100),
    "--ui-font": a.uiFont ? `"${a.uiFont}", ${SANS}` : SANS,
    "--mono-font": a.monoFont ? `"${a.monoFont}", ${MONO}` : MONO,
    "--fs-scale": String(a.fontSize / 13),
    "--editor-font-size": `${a.editorFontSize}px`,
    "--editor-line-height": String(a.lineHeight),
    "--icon-scale": iconScale[a.iconSize] ?? "1",
  };
}

/** Aplica tema, aparência, idioma e animações no <html>. */
export function applyDocument(theme: Theme, a: Appearance, lang: string, animations: boolean) {
  const el = document.documentElement;
  el.dataset.theme = theme.id;
  el.dataset.density = a.density;
  el.dataset.motion = animations ? "on" : "off";
  el.style.colorScheme = theme.dark ? "dark" : "light";
  el.lang = lang;
  for (const [k, v] of Object.entries(appearanceVars(theme, a))) el.style.setProperty(k, v);
}
