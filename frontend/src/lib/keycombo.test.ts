import { describe, expect, it } from "vitest";
import { comboFromEvent, isAssignable, normalizeCombo } from "./keycombo";

const ev = (key: string, code: string, mods: Partial<Record<"ctrlKey" | "metaKey" | "altKey" | "shiftKey", boolean>> = {}) =>
  ({ key, code, ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, ...mods });

describe("keycombo", () => {
  it("monta a combinação pela tecla física (Shift não muda a letra nem o número)", () => {
    expect(comboFromEvent(ev("P", "KeyP", { ctrlKey: true, shiftKey: true }))).toBe("Ctrl+Shift+P");
    expect(comboFromEvent(ev("!", "Digit1", { altKey: true, shiftKey: true }))).toBe("Alt+Shift+1");
    expect(comboFromEvent(ev(",", "Comma", { metaKey: true }))).toBe("Ctrl+,");
    expect(comboFromEvent(ev("F3", "F3", { shiftKey: true }))).toBe("Shift+F3");
    expect(comboFromEvent(ev("PageDown", "PageDown", { ctrlKey: true }))).toBe("Ctrl+PageDown");
    expect(comboFromEvent(ev("Control", "ControlLeft", { ctrlKey: true }))).toBeNull();
  });
  it("normaliza a ordem e diz o que pode ser atalho global", () => {
    expect(normalizeCombo("shift+ctrl+p")).toBe("Ctrl+Shift+P");
    expect(isAssignable("Ctrl+K")).toBe(true);
    expect(isAssignable("F2")).toBe(true);
    expect(isAssignable("Shift+K")).toBe(false);
    expect(isAssignable("K")).toBe(false);
  });
});
