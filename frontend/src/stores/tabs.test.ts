import { beforeEach, describe, expect, it } from "vitest";
import { useTabs } from "./tabs";

describe("tabs", () => {
  beforeEach(() => useTabs.setState({ tabs: [{ id: "welcome", kind: "welcome" }], activeId: "welcome", closed: [] }));

  it("abre aba única e reativa a existente", () => {
    useTabs.getState().open("settings");
    useTabs.getState().activate("welcome");
    useTabs.getState().open("settings");
    expect(useTabs.getState().tabs).toHaveLength(2);
    expect(useTabs.getState().activeId).toBe("settings");
  });

  it("abas por conexão são únicas por conexão e fecham juntas", () => {
    useTabs.getState().open("connection", "a");
    useTabs.getState().open("connection", "b");
    useTabs.getState().open("connection", "a");
    expect(useTabs.getState().tabs.map((t) => t.id)).toEqual(["welcome", "connection:a", "connection:b"]);
    expect(useTabs.getState().activeId).toBe("connection:a");
    useTabs.getState().closeConnection("a");
    expect(useTabs.getState().tabs.map((t) => t.id)).toEqual(["welcome", "connection:b"]);
  });

  it("aba de diretório navega com voltar/avançar e é reaproveitada", () => {
    useTabs.getState().open("dir", "c", "");
    const id = useTabs.getState().activeId!;
    useTabs.getState().navigate(id, "L2Ev"); // "/a/"
    useTabs.getState().navigate(id, "L2EvYi8"); // "/a/b/"
    const tab = () => useTabs.getState().tabs.find((t) => t.id === id)!;
    expect(tab().ref).toBe("L2EvYi8");
    useTabs.getState().back(id);
    expect(tab().ref).toBe("L2Ev");
    useTabs.getState().forward(id);
    expect(tab().ref).toBe("L2EvYi8");
    useTabs.getState().back(id);
    useTabs.getState().navigate(id, "eA"); // navegar após voltar descarta o "avançar"
    expect(tab().forward).toEqual([]);
    // Abrir um prefixo que uma aba já mostra ativa essa aba (não duplica).
    useTabs.getState().activate("welcome");
    useTabs.getState().open("dir", "c", "eA");
    expect(useTabs.getState().activeId).toBe(id);
    expect(useTabs.getState().tabs.filter((t) => t.kind === "dir")).toHaveLength(1);
  });

  it("fechar a ativa ativa a vizinha; fechar todas deixa null", () => {
    useTabs.getState().open("settings");
    useTabs.getState().close("settings");
    expect(useTabs.getState().activeId).toBe("welcome");
    useTabs.getState().close("welcome");
    expect(useTabs.getState().activeId).toBeNull();
  });

  it("reabre a última aba fechada (com o histórico) e pula a que já voltou", () => {
    useTabs.getState().open("dir", "a", "p1");
    useTabs.getState().navigate("dir:a:p1", "p2");
    useTabs.getState().open("settings");
    useTabs.getState().close("dir:a:p1");
    useTabs.getState().close("settings");
    useTabs.getState().open("settings");
    useTabs.getState().reopenClosed();
    const dir = useTabs.getState().tabs.find((t) => t.id === "dir:a:p1");
    expect(dir?.ref).toBe("p2");
    expect(dir?.back).toEqual(["p1"]);
    expect(useTabs.getState().activeId).toBe("dir:a:p1");
    useTabs.getState().reopenClosed(); // nada mais para reabrir
    expect(useTabs.getState().tabs).toHaveLength(3);
  });

  it("alterna abas em círculo", () => {
    useTabs.getState().open("settings");
    useTabs.getState().cycle(1);
    expect(useTabs.getState().activeId).toBe("welcome");
    useTabs.getState().cycle(-1);
    expect(useTabs.getState().activeId).toBe("settings");
  });
});
