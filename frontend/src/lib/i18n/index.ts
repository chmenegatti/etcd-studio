import { ptBR, type MessageKey } from "./pt-BR";
import { en } from "./en";

export type Locale = "pt-BR" | "en";
export type { MessageKey };

export const dictionaries: Record<Locale, Record<MessageKey, string>> = { "pt-BR": ptBR, en };

/** Resolve a preferência ("system" | "pt-BR" | "en") para um idioma suportado. */
export function resolveLocale(pref: string, systemLanguage: string): Locale {
  if (pref === "pt-BR" || pref === "en") return pref;
  return systemLanguage.toLowerCase().startsWith("pt") ? "pt-BR" : "en";
}

/** Traduz uma chave, substituindo {nome} pelos parâmetros. */
export function translate(locale: Locale, key: MessageKey, params?: Record<string, string | number>): string {
  const msg = dictionaries[locale][key] ?? ptBR[key] ?? key;
  if (!params) return msg;
  return msg.replace(/\{(\w+)\}/g, (_, k: string) => String(params[k] ?? `{${k}}`));
}
