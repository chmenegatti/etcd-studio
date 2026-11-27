import { describe, expect, it } from "vitest";
import { cn } from "./utils";

describe("cn", () => {
  it("tamanho de fonte próprio não é tomado por cor", () => {
    expect(cn("text-2xs text-muted")).toBe("text-2xs text-muted");
    expect(cn("text-ui text-xs")).toBe("text-xs");
  });
});
