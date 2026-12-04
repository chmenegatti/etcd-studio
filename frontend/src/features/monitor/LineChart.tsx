import { useLayoutEffect, useRef, useState } from "react";
import { cn } from "@/lib/utils";

export interface ChartPoint {
  at: number;
  v: number | null;
  /** Máximo do intervalo (o ponto é a média): aparece no tooltip. */
  max?: number | null;
}

export interface ChartSeries {
  key: string;
  label: string;
  color: string;
  points: ChartPoint[];
}

interface Props {
  title: string;
  series: ChartSeries[];
  from: number;
  to: number;
  /** Largura do intervalo (ms): pontos mais afastados que 2,5 intervalos quebram a linha (app fechado). */
  step: number;
  fmt: (v: number) => string;
  fmtTime: (at: number) => string;
  /** Teto mínimo do eixo (ex.: 100 para %). */
  minMax?: number;
  empty: string;
  height?: number;
  /** Rótulo do máximo no tooltip (pontos com max). */
  maxLabel?: (v: number) => string;
}

const M = { top: 8, right: 10, bottom: 20, left: 56 };

/** Três marcas "redondas" de 0 até ≥ max. */
function niceTicks(max: number): number[] {
  if (max <= 0) return [0, 1];
  const raw = max / 3;
  const mag = 10 ** Math.floor(Math.log10(raw));
  const step = [1, 2, 2.5, 5, 10].map((m) => m * mag).find((s) => s >= raw) ?? raw;
  return [0, step, step * 2, step * 3];
}

/**
 * Gráfico de linhas de série temporal: eixo y começando em zero, grade
 * discreta, linha de 2px por endpoint, régua vertical com tooltip de todas
 * as séries no ponto. Lacunas (sem coleta) quebram a linha.
 */
export function LineChart({ title, series, from, to, step, fmt, fmtTime, minMax = 0, empty, height = 150, maxLabel }: Props) {
  const box = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  const [hover, setHover] = useState<number | null>(null);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setWidth(el.clientWidth));
    ro.observe(el);
    setWidth(el.clientWidth);
    return () => ro.disconnect();
  }, []);

  const values = series.flatMap((s) => s.points.map((p) => p.v).filter((v): v is number => v != null && Number.isFinite(v)));
  const has = values.length > 0;
  const ticks = niceTicks(Math.max(minMax, ...values, 0));
  const yMax = ticks[ticks.length - 1];
  const iw = Math.max(width - M.left - M.right, 10);
  const ih = height - M.top - M.bottom;
  const x = (at: number) => M.left + ((at - from) / Math.max(to - from, 1)) * iw;
  const y = (v: number) => M.top + ih - (v / yMax) * ih;
  const gap = step * 2.5;

  const paths = series.map((s) => {
    const segs: ChartPoint[][] = [];
    let cur: ChartPoint[] = [];
    let last = -Infinity;
    for (const p of s.points) {
      if (p.v == null || !Number.isFinite(p.v) || p.at - last > gap) {
        if (cur.length) segs.push(cur);
        cur = [];
      }
      if (p.v != null && Number.isFinite(p.v)) cur.push(p);
      last = p.at;
    }
    if (cur.length) segs.push(cur);
    return { s, segs };
  });

  const xTicks = [0, 1, 2, 3].map((i) => from + ((to - from) * i) / 3);
  // ponto mais próximo de cada série no instante sob o cursor
  const near = (s: ChartSeries, at: number) => {
    let best: ChartPoint | null = null;
    for (const p of s.points) if (p.v != null && Math.abs(p.at - at) <= step && (!best || Math.abs(p.at - at) < Math.abs(best.at - at))) best = p;
    return best;
  };
  const onMove = (e: React.PointerEvent<SVGRectElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    setHover(from + ((e.clientX - r.left) / r.width) * (to - from));
  };
  const rows = hover == null ? [] : series.map((s) => ({ s, p: near(s, hover) })).filter((r) => r.p);
  const hx = rows.length ? x(rows[0].p!.at) : 0;

  return (
    <figure className="relative flex min-w-0 flex-col gap-1" data-chart={title}>
      <figcaption className="text-xs font-medium text-muted">{title}</figcaption>
      <div ref={box} className="relative" style={{ height }}>
        {!has ? (
          <div className="grid h-full place-items-center rounded-lg border border-dashed border-line/60 text-xs text-faint">{empty}</div>
        ) : (
          width > 0 && (
            <svg width={width} height={height} role="img" aria-label={title} className="block overflow-visible">
              {ticks.map((tk) => (
                <g key={tk}>
                  <line x1={M.left} x2={M.left + iw} y1={y(tk)} y2={y(tk)} stroke="var(--border)" strokeOpacity={tk === 0 ? 0.9 : 0.4} />
                  <text x={M.left - 6} y={y(tk)} dy="0.32em" textAnchor="end" className="fill-[var(--text-faint)] text-[10px] tabular-nums">
                    {fmt(tk)}
                  </text>
                </g>
              ))}
              {xTicks.map((tk, i) => (
                <text key={i} x={x(tk)} y={height - 5} textAnchor={i === 0 ? "start" : i === 3 ? "end" : "middle"} className="fill-[var(--text-faint)] text-[10px] tabular-nums">
                  {fmtTime(tk)}
                </text>
              ))}
              {paths.map(({ s, segs }) =>
                segs.map((seg, i) =>
                  seg.length === 1 ? (
                    <circle key={`${s.key}-${i}`} cx={x(seg[0].at)} cy={y(seg[0].v!)} r={2.5} fill={s.color} />
                  ) : (
                    <polyline
                      key={`${s.key}-${i}`}
                      points={seg.map((p) => `${x(p.at)},${y(p.v!)}`).join(" ")}
                      fill="none"
                      stroke={s.color}
                      strokeWidth={2}
                      strokeLinejoin="round"
                      strokeLinecap="round"
                    />
                  ),
                ),
              )}
              {rows.length > 0 && (
                <g pointerEvents="none">
                  <line x1={hx} x2={hx} y1={M.top} y2={M.top + ih} stroke="var(--text-muted)" strokeOpacity={0.6} />
                  {rows.map(({ s, p }) => (
                    <circle key={s.key} cx={x(p!.at)} cy={y(p!.v!)} r={4} fill={s.color} stroke="var(--surface)" strokeWidth={2} />
                  ))}
                </g>
              )}
              <rect
                x={M.left}
                y={M.top}
                width={iw}
                height={ih}
                fill="transparent"
                onPointerMove={onMove}
                onPointerLeave={() => setHover(null)}
              />
            </svg>
          )
        )}
        {rows.length > 0 && (
          <div
            role="tooltip"
            className={cn(
              "pointer-events-none absolute top-1 z-10 min-w-36 rounded-lg border border-line-strong bg-bg-elevated px-2.5 py-1.5 text-xs shadow-lg",
            )}
            style={hx > width / 2 ? { right: width - hx + 10 } : { left: hx + 10 }}
          >
            <div className="mb-1 text-2xs text-faint tabular-nums">{fmtTime(rows[0].p!.at)}</div>
            {rows.map(({ s, p }) => (
              <div key={s.key} className="flex items-center gap-2">
                <span className="h-2 w-2 shrink-0 rounded-full" style={{ background: s.color }} />
                <strong className="font-mono font-medium tabular-nums text-fg">{fmt(p!.v!)}</strong>
                <span className="truncate text-muted">{s.label}</span>
                {maxLabel && p!.max != null && p!.max > p!.v! && <span className="ml-auto pl-2 text-2xs text-faint tabular-nums">{maxLabel(p!.max)}</span>}
              </div>
            ))}
          </div>
        )}
      </div>
    </figure>
  );
}
