import { beforeEach, describe, expect, it } from "vitest";
import { useTabs } from "./tabs";

describe("tabs", () => {
  beforeEach(() => useTabs.setState({ tabs: [{ id: "welcome", kind: "welcome" }], activeId: "welcome" }));

  it("abre aba única e reativa a existente", () => {
    useTabs.getState().open("settings");
    useTabs.getState().activate("welcome");
    useTabs.getState().open("settings");
    expect(useTabs.getState().tabs).toHaveLength(2);
    expect(useTabs.getState().activeId).toBe("settings");
  });

  it("fechar a ativa ativa a vizinha; fechar todas deixa null", () => {
    useTabs.getState().open("settings");
    useTabs.getState().close("settings");
    expect(useTabs.getState().activeId).toBe("welcome");
    useTabs.getState().close("welcome");
    expect(useTabs.getState().activeId).toBeNull();
  });
});
