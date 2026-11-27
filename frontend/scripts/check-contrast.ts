// Verifica o contraste AA (4,5:1) dos temas: `npm run contrast`.
import { AA } from "../src/lib/contrast.ts";
import { contrastChecks, themes } from "../src/lib/themes.ts";

let failed = 0;
for (const t of themes) {
  const checks = contrastChecks(t.palette);
  const bad = checks.filter((c) => c.ratio < AA);
  const min = Math.min(...checks.map((c) => c.ratio));
  console.log(`${bad.length ? "✗" : "✓"} ${t.id.padEnd(14)} ${checks.length} pares, menor ${min.toFixed(2)}:1`);
  for (const c of bad) console.log(`    ${c.fg} sobre ${c.bg}: ${c.ratio.toFixed(2)}:1`);
  failed += bad.length;
}
if (failed) {
  console.error(`\n${failed} par(es) abaixo de ${AA}:1`);
  process.exit(1);
}
console.log(`\n${themes.length} temas, todos AA.`);
