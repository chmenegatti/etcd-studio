import { describe, expect, it } from "vitest";
import { formatBytes, relativeTime } from "./format";

describe("format", () => {
  it("bytes", () => {
    expect(formatBytes(0, "en")).toBe("0 B");
    expect(formatBytes(1536, "en")).toBe("1.5 KB");
    expect(formatBytes(20 * 1024 * 1024, "en")).toBe("20 MB");
    expect(formatBytes(-1)).toBe("—");
  });
  it("tempo relativo", () => {
    expect(relativeTime(0, "en", 5 * 60 * 1000)).toBe("5 minutes ago");
    expect(relativeTime(0, "pt-BR", 2 * 86400 * 1000)).toBe("anteontem");
  });
});
