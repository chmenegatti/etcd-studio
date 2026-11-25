export type ThemeId = "studio-dark" | "studio-light";

/** Resolve a preferência ("system" | tema) para um tema concreto. */
export function resolveTheme(pref: string, systemDark: boolean): ThemeId {
  if (pref === "studio-dark" || pref === "studio-light") return pref;
  return systemDark ? "studio-dark" : "studio-light";
}

/** Aplica tema, idioma e animações no <html>. */
export function applyDocument(theme: ThemeId, lang: string, animations: boolean) {
  const el = document.documentElement;
  el.dataset.theme = theme;
  el.dataset.motion = animations ? "on" : "off";
  el.lang = lang;
}
