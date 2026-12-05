// @vitest-environment jsdom
import { beforeAll, describe, expect, it } from "vitest";
import { useState } from "react";
import type { Issue } from "@bindings/schema/models";
import { applyChanges } from "./jsonast";

beforeAll(async () => {
  window.matchMedia = (() => ({ matches: false, addEventListener: () => {}, removeEventListener: () => {} })) as unknown as typeof window.matchMedia;
  // o virtualizador precisa de tamanho
  Object.defineProperty(Element.prototype, "clientHeight", { configurable: true, get: () => 600 });
  Object.defineProperty(HTMLElement.prototype, "offsetHeight", { configurable: true, get: () => 600 });
  Object.defineProperty(HTMLElement.prototype, "offsetWidth", { configurable: true, get: () => 800 });
  Element.prototype.getBoundingClientRect = () => ({ width: 800, height: 600, top: 0, left: 0, bottom: 600, right: 800, x: 0, y: 0, toJSON: () => {} });
  const settings = await import("@/stores/settings");
  settings.useSettings.setState({ systemLanguage: "pt-BR", settings: { theme: "system", language: "pt-BR", keybindings: {}, layout: {} } as never });
});

const doc = `{
  "name": "svc",
  "port": 8080,
  "debug": false,
  "tags": ["a"]
}`;

async function mount(issues: Issue[] = []) {
  const rtl = await import("@testing-library/react");
  const { JsonVisual } = await import("./JsonVisual");
  rtl.cleanup();
  let current = doc;
  function Host() {
    const [text, setText] = useState(doc);
    current = text;
    return <JsonVisual text={text} readOnly={false} issues={issues} onChange={(c) => setText((s) => applyChanges(s, c))} onUndo={() => {}} onRedo={() => {}} onSave={() => {}} />;
  }
  rtl.render(<Host />);
  return { rtl, text: () => current };
}

const row = (ptr: string) => document.querySelector(`[data-node="${ptr}"]`) as HTMLElement;

describe("JsonVisual", () => {
  it("edita valor, chave, booleano e tipo trocando só o trecho", async () => {
    const { rtl, text } = await mount();
    rtl.fireEvent.click(row("/port").querySelector("[data-value]")!);
    const input = row("/port").querySelector("[data-value-input]") as HTMLInputElement;
    rtl.fireEvent.change(input, { target: { value: "12a" } });
    rtl.fireEvent.keyDown(input, { key: "Enter" });
    expect(text()).toContain("8080"); // número inválido não grava
    rtl.fireEvent.change(input, { target: { value: "9090" } });
    rtl.fireEvent.keyDown(input, { key: "Enter" });
    expect(text()).toBe(doc.replace("8080", "9090"));

    rtl.fireEvent.click(row("/debug").querySelector("[data-bool]")!);
    expect(text()).toContain('"debug": true');

    rtl.fireEvent.click(rtl.within(row("/name")).getByText("name"));
    const key = row("/name").querySelector("[data-key-input]") as HTMLInputElement;
    rtl.fireEvent.change(key, { target: { value: "port" } });
    rtl.fireEvent.keyDown(key, { key: "Enter" });
    expect(text()).toContain('"name"'); // nome repetido recusado
    rtl.fireEvent.change(key, { target: { value: "nome" } });
    rtl.fireEvent.keyDown(key, { key: "Enter" });
    expect(text()).toContain('"nome": "svc"');

    rtl.fireEvent.change(row("/port").querySelector("select")!, { target: { value: "string" } });
    expect(text()).toContain('"port": "9090"');
  });

  it("acrescenta, move e remove entradas", async () => {
    const { rtl, text } = await mount();
    rtl.fireEvent.click(document.querySelector('[data-add="/tags"]')!);
    expect(JSON.parse(text()).tags).toEqual(["a", ""]);
    rtl.fireEvent.click(document.querySelector('[data-add=""]')!);
    expect(text()).toContain(`  "tags": ["a", ""],\n  "chave": ""\n}`);
    // o campo novo abre para dar nome
    const key = await rtl.waitFor(() => row("/chave").querySelector("[data-key-input]") as HTMLInputElement);
    rtl.fireEvent.change(key, { target: { value: "env" } });
    rtl.fireEvent.keyDown(key, { key: "Enter" });
    expect(JSON.parse(text())).toHaveProperty("env", "");
    rtl.fireEvent.click(rtl.within(row("/env")).getByRole("button", { name: "Mover para cima" }));
    expect(Object.keys(JSON.parse(text()))).toEqual(["name", "port", "debug", "env", "tags"]);
    rtl.fireEvent.click(rtl.within(row("/name")).getByRole("button", { name: "Remover" }));
    expect(Object.keys(JSON.parse(text()))).toEqual(["port", "debug", "env", "tags"]);
  });

  it("marca os problemas de schema no campo e avisa JSON inválido", async () => {
    const is = { schemaId: "s", schema: "Serviço", mode: "block", pointer: "/port", code: "maximum", params: { got: "8080", want: "100" }, message: "", line: 3, column: 11 };
    const { rtl } = await mount([is]);
    expect(document.querySelector('[data-issue="/port"]')!.textContent).toBe("8080 é maior que o máximo 100");
    const { JsonVisual } = await import("./JsonVisual");
    rtl.cleanup();
    rtl.render(<JsonVisual text={'{"a": 1,}'} readOnly={false} issues={[]} onChange={() => {}} onUndo={() => {}} onRedo={() => {}} onSave={() => {}} />);
    expect(document.body.textContent).toContain("JSON inválido na linha 1");
  });
});
