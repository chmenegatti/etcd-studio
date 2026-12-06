import { describe, expect, it } from "vitest";
import { bounds, forceLayout } from "./forcelayout";

const dist = (a: { x: number; y: number }, b: { x: number; y: number }) => Math.hypot(a.x - b.x, a.y - b.y);

describe("forceLayout", () => {
  it("é determinístico e aproxima os ligados", () => {
    const ids = ["a", "b", "c", "d", "e", "f"];
    const edges: [string, string][] = [["a", "b"], ["b", "c"], ["d", "e"], ["e", "f"]];
    const p1 = forceLayout(ids, edges, 800, 600);
    const p2 = forceLayout(ids, edges, 800, 600);
    expect(p1).toEqual(p2);
    // ligados mais perto que não ligados, em média
    const linked = (dist(p1.a, p1.b) + dist(p1.d, p1.e)) / 2;
    const apart = (dist(p1.a, p1.f) + dist(p1.c, p1.d)) / 2;
    expect(linked).toBeLessThan(apart);
    for (const id of ids) expect(Number.isFinite(p1[id].x) && Number.isFinite(p1[id].y)).toBe(true);
  });
  it("aguenta 400 nós rápido e sem sobrepor", () => {
    const ids = Array.from({ length: 400 }, (_, i) => `n${i}`);
    const edges: [string, string][] = ids.slice(1).map((id, i) => [ids[Math.floor(i / 3)], id]);
    const t0 = performance.now();
    const p = forceLayout(ids, edges, 1600, 1200);
    expect(performance.now() - t0).toBeLessThan(3000);
    let close = 0;
    for (let i = 0; i < ids.length; i += 7) for (let j = i + 1; j < ids.length; j += 7) if (dist(p[ids[i]], p[ids[j]]) < 2) close++;
    expect(close).toBe(0);
  });
  it("componentes soltos ficam perto (sem espalhar pela área toda)", () => {
    const ids = ["a", "b", "c", "d", "e"];
    const p = forceLayout(ids, [["a", "b"], ["a", "c"], ["d", "e"]], 1600, 1000);
    const b = bounds(Object.values(p), 0);
    expect(Math.max(b.w, b.h)).toBeLessThan(700);
  });

  it("vários componentes ficam num retângulo compacto", () => {
    const ids: string[] = [];
    const edges: [string, string][] = [];
    for (let c = 0; c < 4; c++) {
      for (let i = 0; i < 4; i++) ids.push(`c${c}n${i}`);
      for (let i = 1; i < 4; i++) edges.push([`c${c}n0`, `c${c}n${i}`]);
    }
    const p = forceLayout(ids, edges, 1600, 1000);
    const b = bounds(Object.values(p), 0);
    expect(Math.max(b.w, b.h)).toBeLessThan(900);
    expect(Object.keys(p)).toHaveLength(16);
  });

  it("bounds enquadra com folga", () => {
    expect(bounds([{ x: 0, y: 0 }, { x: 10, y: 20 }], 5)).toEqual({ x: -5, y: -5, w: 20, h: 30 });
  });
});
