import { describe, expect, it } from "vitest";
import { dictionaries, resolveLocale, translate } from ".";

describe("i18n", () => {
  it("todos os idiomas têm as mesmas chaves, sem texto vazio", () => {
    const ref = Object.keys(dictionaries["pt-BR"]).sort();
    for (const [locale, dict] of Object.entries(dictionaries)) {
      expect(Object.keys(dict).sort(), locale).toEqual(ref);
      for (const [k, v] of Object.entries(dict)) expect(v.trim(), `${locale}:${k}`).not.toBe("");
    }
  });

  it("resolve o idioma do sistema", () => {
    expect(resolveLocale("system", "pt-BR")).toBe("pt-BR");
    expect(resolveLocale("system", "pt-PT")).toBe("pt-BR");
    expect(resolveLocale("system", "en-US")).toBe("en");
    expect(resolveLocale("system", "de-DE")).toBe("en");
    expect(resolveLocale("en", "pt-BR")).toBe("en");
  });

  it("interpola parâmetros", () => {
    expect(translate("en", "app.name")).toBe("ETCD Studio");
  });
});
