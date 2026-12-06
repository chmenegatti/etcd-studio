// Gera site/themes.js a partir dos temas do app: make site-themes
import { themes } from "../frontend/src/lib/themes.ts";
const keys = ["bg","bgElevated","surface","surfaceHover","border","borderStrong","text","textMuted","textFaint","accent","accentFg","accentFrom","accentTo","accent2","accent2Light","accent2Fg","success","warning","danger","envDev","envHml","envQa","envProd"];
const out = themes.map(t => [t.id, t.dark ? 1 : 0, keys.map(k => (t.palette as any)[k].slice(1)).join(" ")]);
console.log("// Gerado de frontend/src/lib/themes.ts (mesmas paletas do app). Ordem das cores: " + keys.join(", "));
console.log("export const KEYS = " + JSON.stringify(keys) + ";");
console.log("export const THEMES = [\n" + out.map(o => "  " + JSON.stringify(o)).join(",\n") + "\n];");
