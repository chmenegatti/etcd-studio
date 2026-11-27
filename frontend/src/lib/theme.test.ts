import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { appearanceVars, resolveTheme } from "./theme";
import { AA, contrast } from "./contrast";
import { contrastChecks, effectivePalette, themes } from "./themes";

const appearance = { accentColor: "", accent2Color: "", uiFont: "", monoFont: "", fontSize: 13, editorFontSize: 13, lineHeight: 1.55, density: "normal", iconSize: "normal", transparency: 25 };

describe("temas", () => {
  it("segue o sistema quando a preferência é system", () => {
    expect(resolveTheme("system", true).id).toBe("studio-dark");
    expect(resolveTheme("system", false).id).toBe("studio-light");
  });
  it("respeita escolha explícita e cai no sistema para valor desconhecido", () => {
    expect(resolveTheme("ember", false).id).toBe("ember");
    expect(resolveTheme("neon", true).id).toBe("studio-dark");
  });
  it("10 escuros e 5 claros, todos AA", () => {
    expect(themes.filter((t) => t.dark)).toHaveLength(10);
    expect(themes.filter((t) => !t.dark)).toHaveLength(5);
    for (const t of themes) {
      const bad = contrastChecks(t.palette).filter((c) => c.ratio < AA);
      expect(bad, t.id).toEqual([]);
    }
  });
  it("a lista do Go é a mesma", () => {
    const go = readFileSync(new URL("../../../internal/settings/settings.go", import.meta.url), "utf8");
    const block = go.slice(go.indexOf("Themes = []string{"), go.indexOf("}", go.indexOf("Themes = []string{")));
    const ids = [...block.matchAll(/"([a-z-]+)"/g)].map((m) => m[1]).filter((x) => x !== "system");
    expect(ids.sort()).toEqual(themes.map((t) => t.id).sort());
  });
  it("cor personalizada recalcula o texto do botão", () => {
    const p = effectivePalette(themes[0], { accent: "#ffee00", accent2: "#220044" });
    expect(contrast(p.accentFg, p.accent)).toBeGreaterThanOrEqual(AA);
    expect(contrast(p.accent2Fg, p.accent2)).toBeGreaterThanOrEqual(AA);
  });
  it("aparência vira variáveis CSS (fonte com aspas, escala, transparência)", () => {
    const v = appearanceVars(themes[0], { ...appearance, uiFont: "Noto Sans", fontSize: 15, transparency: 40, iconSize: "large" });
    expect(v["--ui-font"]).toMatch(/^"Noto Sans", /);
    expect(Number(v["--fs-scale"])).toBeCloseTo(15 / 13);
    expect(v["--surface-glass"]).toMatch(/\/ 0\.6\)$/);
    expect(v["--icon-scale"]).toBe("1.2");
  });
});
