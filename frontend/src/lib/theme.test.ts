import { describe, expect, it } from "vitest";
import { resolveTheme } from "./theme";

describe("resolveTheme", () => {
  it("segue o sistema quando a preferência é system", () => {
    expect(resolveTheme("system", true)).toBe("studio-dark");
    expect(resolveTheme("system", false)).toBe("studio-light");
  });
  it("respeita escolha explícita e cai no sistema para valor desconhecido", () => {
    expect(resolveTheme("studio-light", true)).toBe("studio-light");
    expect(resolveTheme("neon", true)).toBe("studio-dark");
  });
});
