/**
 * Layout de grafo por forças (Fruchterman–Reingold) sem dependências:
 * nós se repelem, arestas puxam, uma gravidade fraca segura componentes
 * soltos perto do centro. Determinístico (mesma entrada, mesmo desenho).
 */
export interface Point {
  x: number;
  y: number;
}

/**
 * Cada componente conexo é desenhado sozinho e os componentes são
 * empacotados em linhas: componentes soltos não se repelem até virar pontos
 * minúsculos no enquadramento.
 */
export function forceLayout(ids: string[], edges: [string, string][], width: number, height: number, iterations?: number): Record<string, Point> {
  const out: Record<string, Point> = {};
  if (ids.length === 0) return out;
  // componentes (union-find)
  const parent = new Map(ids.map((id) => [id, id]));
  const find = (x: string): string => {
    let r = x;
    while (parent.get(r) !== r) r = parent.get(r)!;
    while (parent.get(x) !== r) {
      const n = parent.get(x)!;
      parent.set(x, r);
      x = n;
    }
    return r;
  };
  for (const [a, b] of edges) {
    if (parent.has(a) && parent.has(b)) parent.set(find(a), find(b));
  }
  const groups = new Map<string, string[]>();
  for (const id of ids) {
    const r = find(id);
    const g = groups.get(r);
    if (g) g.push(id);
    else groups.set(r, [id]);
  }
  if (groups.size === 1) return layoutOne(ids, edges, width, height, iterations);
  // maiores primeiro; ordem estável
  const comps = [...groups.values()].sort((a, b) => b.length - a.length || (a[0] < b[0] ? -1 : 1));
  const total = ids.length;
  const boxes = comps.map((c) => {
    const set = new Set(c);
    const share = Math.sqrt(c.length / total);
    const pos = layoutOne(c, edges.filter(([a, b]) => set.has(a) && set.has(b)), width * share, height * share, iterations);
    const b = bounds(Object.values(pos), 40);
    b.w += 120; // rótulos ficam à direita do nó
    return { pos, b };
  });
  // prateleiras: largura alvo próxima de um retângulo 16:10
  const area = boxes.reduce((s, x) => s + x.b.w * x.b.h, 0);
  const rowMax = Math.max(Math.sqrt(area * 1.6), ...boxes.map((x) => x.b.w));
  let x = 0;
  let y = 0;
  let rowH = 0;
  for (const { pos, b } of boxes) {
    if (x > 0 && x + b.w > rowMax) {
      x = 0;
      y += rowH;
      rowH = 0;
    }
    for (const [id, p] of Object.entries(pos)) out[id] = { x: p.x - b.x + x, y: p.y - b.y + y };
    x += b.w;
    rowH = Math.max(rowH, b.h);
  }
  return out;
}

function layoutOne(ids: string[], edges: [string, string][], width: number, height: number, iterations?: number): Record<string, Point> {
  const n = ids.length;
  const out: Record<string, Point> = {};
  if (n === 0) return out;
  const idx = new Map(ids.map((id, i) => [id, i]));
  const xs = new Float64Array(n);
  const ys = new Float64Array(n);
  const dx = new Float64Array(n);
  const dy = new Float64Array(n);
  const cx = width / 2;
  const cy = height / 2;
  // começo em espiral (determinístico; evita nós sobrepostos)
  const golden = Math.PI * (3 - Math.sqrt(5));
  const r0 = Math.min(width, height) * 0.45;
  for (let i = 0; i < n; i++) {
    const r = r0 * Math.sqrt((i + 0.5) / n);
    xs[i] = cx + r * Math.cos(i * golden);
    ys[i] = cy + r * Math.sin(i * golden);
  }
  const links: [number, number][] = [];
  for (const [a, b] of edges) {
    const i = idx.get(a);
    const j = idx.get(b);
    if (i !== undefined && j !== undefined && i !== j) links.push([i, j]);
  }
  // distância ideal: teto fixo para poucos nós não se espalharem pela área
  // inteira (componentes soltos iam parar longe e o enquadramento encolhia tudo)
  const k = Math.min(Math.sqrt((width * height) / n) * 0.8, 110);
  const iters = iterations ?? (n > 250 ? 160 : n > 100 ? 250 : 350);
  let temp = Math.min(width, height) / 8;
  const cool = temp / (iters + 1);
  for (let it = 0; it < iters; it++) {
    dx.fill(0);
    dy.fill(0);
    for (let i = 0; i < n; i++) {
      for (let j = i + 1; j < n; j++) {
        let ddx = xs[i] - xs[j];
        let ddy = ys[i] - ys[j];
        let d2 = ddx * ddx + ddy * ddy;
        if (d2 < 0.01) {
          ddx = 0.1 * ((i % 7) - 3);
          ddy = 0.1 * ((j % 5) - 2);
          d2 = ddx * ddx + ddy * ddy + 0.01;
        }
        const f = (k * k) / d2; // k²/d, já dividido por d para normalizar
        dx[i] += ddx * f;
        dy[i] += ddy * f;
        dx[j] -= ddx * f;
        dy[j] -= ddy * f;
      }
    }
    for (const [i, j] of links) {
      const ddx = xs[i] - xs[j];
      const ddy = ys[i] - ys[j];
      const d = Math.sqrt(ddx * ddx + ddy * ddy) || 0.01;
      const f = d / k; // d²/k, dividido por d
      dx[i] -= ddx * f;
      dy[i] -= ddy * f;
      dx[j] += ddx * f;
      dy[j] += ddy * f;
    }
    for (let i = 0; i < n; i++) {
      dx[i] += (cx - xs[i]) * 0.15;
      dy[i] += (cy - ys[i]) * 0.15;
      const d = Math.sqrt(dx[i] * dx[i] + dy[i] * dy[i]) || 1;
      const step = Math.min(d, temp);
      xs[i] += (dx[i] / d) * step;
      ys[i] += (dy[i] / d) * step;
    }
    temp = Math.max(temp - cool, 0.5);
  }
  for (let i = 0; i < n; i++) out[ids[i]] = { x: xs[i], y: ys[i] };
  return out;
}

/** Caixa que envolve os pontos (com folga), para enquadrar o desenho. */
export function bounds(pts: Point[], pad: number): { x: number; y: number; w: number; h: number } {
  if (pts.length === 0) return { x: 0, y: 0, w: 100, h: 100 };
  let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
  for (const p of pts) {
    x0 = Math.min(x0, p.x);
    y0 = Math.min(y0, p.y);
    x1 = Math.max(x1, p.x);
    y1 = Math.max(y1, p.y);
  }
  return { x: x0 - pad, y: y0 - pad, w: Math.max(x1 - x0, 1) + pad * 2, h: Math.max(y1 - y0, 1) + pad * 2 };
}
