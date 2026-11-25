import { describe, expect, it } from "vitest";
import { ancestorPrefixes, breadcrumb, bytesToId, displayOf, idToBytes, startsWith } from "./keys";

const id = (s: string) => bytesToId(new TextEncoder().encode(s));

describe("keys", () => {
  it("ID ida e volta, inclusive bytes não-UTF-8", () => {
    const raw = new Uint8Array([0x2f, 0x61, 0xff, 0x00]);
    expect(Array.from(idToBytes(bytesToId(raw)))).toEqual(Array.from(raw));
    expect(id("/a/b")).toBe("L2EvYg"); // mesmo formato do Go (RawURLEncoding)
    expect(displayOf(id("ç/日本"))).toBe("ç/日本");
  });

  it("ancestrais e breadcrumb", () => {
    expect(ancestorPrefixes(id("/a/b/c"), "/").map(displayOf)).toEqual(["", "/", "/a/", "/a/b/"]);
    expect(ancestorPrefixes(id("/a/b/"), "/").map(displayOf)).toEqual(["", "/", "/a/"]);
    expect(ancestorPrefixes(id("cfg:svc:x"), ":").map(displayOf)).toEqual(["", "cfg:", "cfg:svc:"]);
    expect(breadcrumb(id("/a/b"), "/").map((s) => s.label)).toEqual(["/", "a", "b"]);
    expect(breadcrumb(id("/a/"), "/").map((s) => displayOf(s.prefixId))).toEqual(["/", "/a/"]);
  });

  it("startsWith em bytes", () => {
    expect(startsWith(idToBytes(id("/a/b")), idToBytes(id("/a/")))).toBe(true);
    expect(startsWith(idToBytes(id("/ab")), idToBytes(id("/a/")))).toBe(false);
  });
});
