import type { Issue } from "@bindings/schema/models";
import type { MessageKey } from "@/lib/i18n";
import { setDetailFormatter } from "@/lib/errors";
import { t } from "@/stores/settings";

/** Códigos de problema com tradução (os outros mostram o texto da biblioteca). */
const KNOWN = new Set([
  "required", "type", "additional_properties", "enum", "const", "format", "min_length", "max_length", "pattern",
  "minimum", "maximum", "exclusive_minimum", "exclusive_maximum", "multiple_of", "min_items", "max_items",
  "unique_items", "min_properties", "max_properties", "dependent_required", "false_schema", "one_of",
]);

/** Texto traduzido de um problema de schema. */
export function issueText(is: Pick<Issue, "code" | "params" | "message">): string {
  if (!KNOWN.has(is.code)) return is.message;
  const p: Record<string, string> = {};
  for (const [k, v] of Object.entries(is.params ?? {})) p[k] = v ?? "";
  return t(`schema.issue.${is.code}` as MessageKey, p);
}

/** Onde está o problema: o ponteiro legível ("raiz" quando vazio). */
export function pointerText(ptr: string): string {
  return ptr === "" ? t("schema.root") : ptr;
}

// gravação recusada por schema (editor, terminal): qual schema, onde e o quê
setDetailFormatter("schema_invalid", (d) => {
  const params: Record<string, string> = {};
  for (const [k, v] of Object.entries(d)) if (k.startsWith("param.")) params[k.slice(6)] = v;
  const what = d.code ? issueText({ code: d.code, params, message: d.message ?? "" }) : (d.message ?? "");
  return [d.schema, [d.pointer ? d.pointer : t("schema.root"), what].filter(Boolean).join(": ")].filter(Boolean).join(" · ");
});
