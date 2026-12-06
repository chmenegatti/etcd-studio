import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowDownLeft, ArrowUpRight, Folder, File, Loader2, Network, RefreshCw, Search, Share2 } from "lucide-react";
import * as DependencyService from "@bindings/service/dependencyservice";
import type { DepEdge, DepGraph, DepNode } from "@bindings/service/models";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Segmented } from "@/components/ui/segmented";
import { errorDetail, errorKey } from "@/lib/errors";
import { bounds, forceLayout, type Point } from "@/lib/forcelayout";
import type { MessageKey } from "@/lib/i18n";
import { displayOf, textToId } from "@/lib/keys";
import { cn } from "@/lib/utils";
import { connState, useConnections } from "@/stores/connections";
import { useT } from "@/stores/settings";
import { openDir, openKey } from "@/features/explorer/actions";

type EdgeKind = "path" | "host" | "declared";
const KINDS: EdgeKind[] = ["path", "host", "declared"];
const EDGE_COLOR: Record<EdgeKind, string> = { path: "var(--color-accent)", host: "var(--color-accent-2-light)", declared: "var(--color-warning)" };
const W = 1600;
const H = 1100;
const R = 7;

const label = (key: string, sep: string) => {
  const s = key.endsWith(sep) ? key.slice(0, -1) : key;
  const i = s.lastIndexOf(sep);
  return (i >= 0 ? s.slice(i + 1) : s) + (key.endsWith(sep) ? sep : "");
};

/**
 * Aba "Dependências" de uma conexão: grafo das relações entre chaves de uma
 * pasta — inferidas do valor (caminho de outra chave, host com nome de
 * pasta) e declaradas na documentação. Nada vai ao etcd.
 */
export function DepsTab({ connId, prefixId }: { connId: string; prefixId?: string }) {
  const t = useT();
  const conn = useConnections((s) => s.connections.find((c) => c.id === connId));
  const connected = useConnections((s) => connState(s.statuses[connId]) === "connected");
  const sep = conn?.separator || "/";
  const [prefix, setPrefix] = useState(displayOf(prefixId ?? "") || sep);
  const [graph, setGraph] = useState<DepGraph | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");
  const [kinds, setKinds] = useState<Record<EdgeKind, boolean>>({ path: true, host: true, declared: true });
  const [view, setView] = useState<"graph" | "list">("graph");
  const [sel, setSel] = useState<string | null>(null);
  const [hover, setHover] = useState<string | null>(null);
  const [q, setQ] = useState("");

  const build = async () => {
    setBusy(true);
    setErr("");
    try {
      const p = prefix.trim() === "" || prefix.trim() === sep ? "" : textToId(prefix.trim());
      setGraph(await DependencyService.Graph(connId, p));
      setSel(null);
    } catch (e) {
      setErr(`${t(errorKey(e))} — ${errorDetail(e)}`);
    } finally {
      setBusy(false);
    }
  };

  useEffect(() => {
    if (connected) void build();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [connId, connected]);

  const edges = useMemo(() => (graph?.edges ?? []).filter((e) => kinds[e.kind as EdgeKind]), [graph, kinds]);
  const nodes = useMemo(() => {
    const used = new Set(edges.flatMap((e) => [e.from, e.to]));
    return (graph?.nodes ?? []).filter((n) => used.has(n.id));
  }, [graph, edges]);
  const pos = useMemo(() => forceLayout(nodes.map((n) => n.id), edges.map((e) => [e.from, e.to]), W, H), [nodes, edges]);
  const byId = useMemo(() => new Map(nodes.map((n) => [n.id, n])), [nodes]);
  const needle = q.trim().toLowerCase();
  const matches = useMemo(() => new Set(needle ? nodes.filter((n) => n.key.toLowerCase().includes(needle)).map((n) => n.id) : []), [nodes, needle]);
  const counts = useMemo(() => {
    const c: Record<string, number> = {};
    for (const e of graph?.edges ?? []) c[e.kind] = (c[e.kind] ?? 0) + 1;
    return c;
  }, [graph]);

  const open = (n: DepNode) => (n.folder ? openDir(connId, n.id) : openKey(connId, n.id));

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex flex-wrap items-center gap-2 border-b border-line px-4 py-2">
        <Share2 className="h-4 w-4 text-accent" />
        <h2 className="text-sm font-semibold">{t("tabs.deps")}</h2>
        <form
          className="flex items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            void build();
          }}
        >
          <Input value={prefix} onChange={(e) => setPrefix(e.target.value)} aria-label={t("deps.folder")} className="w-64 font-mono text-xs" data-deps-prefix />
          <Button type="submit" size="sm" disabled={busy || !connected} data-deps-build>
            {busy ? <Loader2 className="h-3.5 w-3.5 animate-spin" /> : <RefreshCw className="h-3.5 w-3.5" />}
            {t("deps.build")}
          </Button>
        </form>
        <div className="flex items-center gap-1" role="group" aria-label={t("deps.kinds")}>
          {KINDS.map((k) => (
            <button
              key={k}
              type="button"
              aria-pressed={kinds[k]}
              onClick={() => setKinds({ ...kinds, [k]: !kinds[k] })}
              className={cn("flex items-center gap-1.5 rounded-lg border px-2 py-1 text-xs", kinds[k] ? "border-line-strong text-fg" : "border-line text-faint line-through")}
              title={t(`deps.kindHint.${k}` as MessageKey)}
            >
              <span className="h-0.5 w-3 rounded" style={{ background: EDGE_COLOR[k] }} />
              {t(`deps.kind.${k}` as MessageKey)} <span className="text-faint">{counts[k] ?? 0}</span>
            </button>
          ))}
        </div>
        <div className="flex-1" />
        <div className="relative">
          <Search className="pointer-events-none absolute top-1/2 left-2 h-3.5 w-3.5 -translate-y-1/2 text-faint" />
          <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("deps.find")} aria-label={t("deps.find")} className="w-48 pl-7" />
        </div>
        <Segmented<"graph" | "list">
          label={t("deps.view")}
          value={view}
          onChange={setView}
          options={[
            { value: "graph", label: t("deps.viewGraph") },
            { value: "list", label: t("deps.viewList") },
          ]}
        />
      </div>
      {graph && (
        <div className="flex flex-wrap gap-x-4 gap-y-1 border-b border-line px-4 py-1.5 text-2xs text-faint" data-deps-summary>
          <span>{t("deps.summary", { keys: graph.scanned, nodes: graph.nodes?.length ?? 0, edges: graph.edges?.length ?? 0 })}</span>
          {graph.skipped > 0 && <span>{t("deps.skipped", { n: graph.skipped })}</span>}
          {graph.limited && <span className="text-warning">{t("deps.limited")}</span>}
          {graph.truncated && <span className="text-warning">{t("deps.truncated")}</span>}
        </div>
      )}
      {err && <p className="px-4 py-2 text-xs text-danger" role="alert">{err}</p>}
      <div className="flex min-h-0 flex-1">
        <div className="relative min-w-0 flex-1">
          {!connected ? (
            <Empty text={t("deps.needConnection")} />
          ) : !graph ? (
            <Empty text={busy ? t("deps.loading") : t("deps.intro")} />
          ) : nodes.length === 0 ? (
            <Empty text={t("deps.none")} />
          ) : view === "graph" ? (
            <GraphView nodes={nodes} edges={edges} pos={pos} sep={sep} sel={sel} hover={hover} matches={matches} onSelect={setSel} onHover={setHover} onOpen={open} />
          ) : (
            <ListView edges={edges} byId={byId} onSelect={setSel} sel={sel} needle={needle} />
          )}
        </div>
        {sel && byId.get(sel) && <NodePanel node={byId.get(sel)!} edges={edges} byId={byId} onSelect={setSel} onOpen={open} />}
      </div>
    </div>
  );
}

function Empty({ text }: { text: string }) {
  return (
    <div className="flex h-full flex-col items-center justify-center gap-3 p-10 text-center text-sm text-muted">
      <Network className="h-8 w-8 text-faint" />
      <p className="max-w-lg">{text}</p>
    </div>
  );
}

interface GraphProps {
  nodes: DepNode[];
  edges: DepEdge[];
  pos: Record<string, Point>;
  sep: string;
  sel: string | null;
  hover: string | null;
  matches: Set<string>;
  onSelect: (id: string | null) => void;
  onHover: (id: string | null) => void;
  onOpen: (n: DepNode) => void;
}

function GraphView({ nodes, edges, pos, sep, sel, hover, matches, onSelect, onHover, onOpen }: GraphProps) {
  const t = useT();
  // grafo pequeno não vira zoom gigante: caixa mínima centrada
  const fit = useMemo(() => {
    const b0 = bounds(Object.values(pos), 60);
    const b = { ...b0, w: b0.w + 140 }; // rótulos ficam à direita do nó
    const w = Math.max(b.w, 720);
    const h = Math.max(b.h, 440);
    return { x: b.x - (w - b.w) / 2, y: b.y - (h - b.h) / 2, w, h };
  }, [pos]);
  const [vb, setVb] = useState(fit);
  const drag = useRef<{ x: number; y: number; vb: typeof fit } | null>(null);
  const svg = useRef<SVGSVGElement>(null);
  useEffect(() => setVb(fit), [fit]);

  const focus = hover ?? sel;
  const near = useMemo(() => {
    if (!focus) return null;
    const s = new Set([focus]);
    for (const e of edges) {
      if (e.from === focus) s.add(e.to);
      if (e.to === focus) s.add(e.from);
    }
    return s;
  }, [focus, edges]);

  const toSvg = (dx: number, dy: number) => {
    const el = svg.current;
    if (!el) return { x: 0, y: 0 };
    const r = el.getBoundingClientRect();
    const s = Math.max(vb.w / r.width, vb.h / r.height);
    return { x: dx * s, y: dy * s };
  };
  const onWheel = (e: React.WheelEvent) => {
    const el = svg.current;
    if (!el) return;
    const r = el.getBoundingClientRect();
    const f = e.deltaY > 0 ? 1.15 : 1 / 1.15;
    const mx = vb.x + ((e.clientX - r.left) / r.width) * vb.w;
    const my = vb.y + ((e.clientY - r.top) / r.height) * vb.h;
    setVb({ x: mx - (mx - vb.x) * f, y: my - (my - vb.y) * f, w: vb.w * f, h: vb.h * f });
  };

  return (
    <div className="absolute inset-0">
      <svg
        ref={svg}
        className="h-full w-full cursor-grab select-none active:cursor-grabbing"
        viewBox={`${vb.x} ${vb.y} ${vb.w} ${vb.h}`}
        role="img"
        aria-label={t("deps.graphLabel", { nodes: nodes.length, edges: edges.length })}
        onWheel={onWheel}
        onPointerDown={(e) => {
          if ((e.target as Element).closest("[data-dep-node]")) return;
          drag.current = { x: e.clientX, y: e.clientY, vb };
          (e.currentTarget as Element).setPointerCapture(e.pointerId);
        }}
        onPointerMove={(e) => {
          const d = drag.current;
          if (!d) return;
          const o = toSvg(e.clientX - d.x, e.clientY - d.y);
          setVb({ ...d.vb, x: d.vb.x - o.x, y: d.vb.y - o.y });
        }}
        onPointerUp={(e) => {
          const d = drag.current;
          drag.current = null;
          if (d && Math.abs(e.clientX - d.x) + Math.abs(e.clientY - d.y) < 4) onSelect(null);
        }}
        data-deps-graph
      >
        <defs>
          {KINDS.map((k) => (
            <marker key={k} id={`dep-arrow-${k}`} viewBox="0 0 10 10" refX={10} refY={5} markerWidth={7} markerHeight={7} orient="auto-start-reverse">
              <path d="M0,0 L10,5 L0,10 z" fill={EDGE_COLOR[k]} />
            </marker>
          ))}
        </defs>
        <g>
          {edges.map((e, i) => {
            const a = pos[e.from];
            const b = pos[e.to];
            if (!a || !b) return null;
            const d = Math.hypot(b.x - a.x, b.y - a.y) || 1;
            const ux = (b.x - a.x) / d;
            const uy = (b.y - a.y) / d;
            const dim = near && !(near.has(e.from) && near.has(e.to) && (e.from === focus || e.to === focus));
            return (
              <line
                key={i}
                x1={a.x + ux * R}
                y1={a.y + uy * R}
                x2={b.x - ux * (R + 2)}
                y2={b.y - uy * (R + 2)}
                stroke={EDGE_COLOR[e.kind as EdgeKind]}
                strokeWidth={dim ? 1 : 1.6}
                strokeOpacity={dim ? 0.12 : 0.8}
                strokeDasharray={e.kind === "declared" ? "5 4" : undefined}
                markerEnd={`url(#dep-arrow-${e.kind})`}
              />
            );
          })}
        </g>
        <g>
          {nodes.map((n) => {
            const p = pos[n.id];
            if (!p) return null;
            const dim = near && !near.has(n.id);
            const hit = matches.has(n.id);
            const fill = n.outside ? "var(--color-surface)" : n.folder ? "var(--color-accent)" : "var(--color-accent-2)";
            return (
              <g
                key={n.id}
                transform={`translate(${p.x},${p.y})`}
                opacity={dim ? 0.25 : 1}
                className="cursor-pointer"
                onPointerEnter={() => onHover(n.id)}
                onPointerLeave={() => onHover(null)}
                onClick={() => onSelect(n.id)}
                onDoubleClick={() => onOpen(n)}
                data-dep-node={n.key}
              >
                <title>{`${n.key}\n${t("deps.inOut", { in: n.in, out: n.out })}`}</title>
                {(hit || sel === n.id) && <circle r={R + 5} fill="none" stroke={hit ? "var(--color-warning)" : "var(--color-fg)"} strokeWidth={2} />}
                <circle r={R} fill={fill} stroke={n.outside ? "var(--color-faint)" : "var(--color-bg)"} strokeWidth={n.outside ? 1.5 : 2} strokeDasharray={n.outside ? "3 2" : undefined} />
                <text x={R + 4} y={4} fontSize={12} fill="var(--color-fg)" className="font-mono" style={{ paintOrder: "stroke", stroke: "var(--color-bg)", strokeWidth: 3 }}>
                  {label(n.key, sep)}
                </text>
              </g>
            );
          })}
        </g>
      </svg>
      <div className="pointer-events-none absolute bottom-2 left-3 flex gap-3 rounded-lg bg-bg/80 px-2 py-1 text-2xs text-faint">
        <span className="flex items-center gap-1"><span className="h-2.5 w-2.5 rounded-full" style={{ background: "var(--color-accent-2)" }} />{t("deps.legendKey")}</span>
        <span className="flex items-center gap-1"><span className="h-2.5 w-2.5 rounded-full" style={{ background: "var(--color-accent)" }} />{t("deps.legendFolder")}</span>
        <span className="flex items-center gap-1"><span className="h-2.5 w-2.5 rounded-full border border-dashed border-faint" />{t("deps.legendOutside")}</span>
        <span>{t("deps.navHint")}</span>
      </div>
    </div>
  );
}

function ListView({ edges, byId, onSelect, sel, needle }: { edges: DepEdge[]; byId: Map<string, DepNode>; onSelect: (id: string) => void; sel: string | null; needle: string }) {
  const t = useT();
  const rows = edges
    .map((e) => ({ e, from: byId.get(e.from)?.key ?? "", to: byId.get(e.to)?.key ?? "" }))
    .filter((r) => !needle || r.from.toLowerCase().includes(needle) || r.to.toLowerCase().includes(needle))
    .sort((a, b) => a.from.localeCompare(b.from) || a.to.localeCompare(b.to));
  return (
    <div className="absolute inset-0 overflow-auto">
      <table className="w-full text-xs" data-deps-list>
        <thead className="sticky top-0 bg-panel text-left text-2xs text-faint">
          <tr>
            <th className="px-4 py-2 font-medium">{t("deps.col.from")}</th>
            <th className="px-2 py-2 font-medium">{t("deps.col.kind")}</th>
            <th className="px-2 py-2 font-medium">{t("deps.col.to")}</th>
            <th className="px-2 py-2 font-medium">{t("deps.col.evidence")}</th>
          </tr>
        </thead>
        <tbody>
          {rows.map(({ e, from, to }, i) => (
            <tr key={i} className={cn("border-t border-line hover:bg-surface-hover", (sel === e.from || sel === e.to) && "bg-surface-hover")}>
              <td className="px-4 py-1.5"><button type="button" className="font-mono text-fg hover:underline" onClick={() => onSelect(e.from)}>{from}</button></td>
              <td className="px-2 py-1.5"><span className="flex items-center gap-1.5"><span className="h-0.5 w-3 rounded" style={{ background: EDGE_COLOR[e.kind as EdgeKind] }} />{t(`deps.kind.${e.kind}` as MessageKey)}</span></td>
              <td className="px-2 py-1.5"><button type="button" className="font-mono text-fg hover:underline" onClick={() => onSelect(e.to)}>{to}</button></td>
              <td className="max-w-80 truncate px-2 py-1.5 font-mono text-faint" title={e.evidence}>{e.evidence}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function NodePanel({ node, edges, byId, onSelect, onOpen }: { node: DepNode; edges: DepEdge[]; byId: Map<string, DepNode>; onSelect: (id: string) => void; onOpen: (n: DepNode) => void }) {
  const t = useT();
  const out = edges.filter((e) => e.from === node.id);
  const inc = edges.filter((e) => e.to === node.id);
  const Row = ({ e, other }: { e: DepEdge; other: string }) => (
    <li>
      <button type="button" onClick={() => onSelect(other)} className="flex w-full flex-col gap-0.5 rounded-lg px-2 py-1.5 text-left hover:bg-surface-hover">
        <span className="truncate font-mono text-xs text-fg">{byId.get(other)?.key}</span>
        <span className="flex items-center gap-1.5 text-2xs text-faint">
          <span className="h-0.5 w-3 rounded" style={{ background: EDGE_COLOR[e.kind as EdgeKind] }} />
          {t(`deps.kind.${e.kind}` as MessageKey)} · <span className="truncate font-mono">{e.evidence}</span>
        </span>
      </button>
    </li>
  );
  return (
    <aside className="flex w-80 shrink-0 flex-col border-l border-line" data-deps-panel>
      <div className="flex flex-col gap-2 border-b border-line p-3">
        <div className="flex items-center gap-2">
          {node.folder ? <Folder className="h-4 w-4 text-accent" /> : <File className="h-4 w-4 text-accent-2-light" />}
          <span className="min-w-0 flex-1 truncate font-mono text-xs text-fg select-text" title={node.key}>{node.key}</span>
        </div>
        {node.outside && <p className="text-2xs text-warning">{t("deps.outsideHint")}</p>}
        <Button size="sm" variant="ghost" onClick={() => onOpen(node)} className="self-start">
          {t("deps.open")}
        </Button>
      </div>
      <div className="min-h-0 flex-1 overflow-auto p-2">
        <h4 className="flex items-center gap-1.5 px-2 py-1 text-2xs font-semibold tracking-wide text-faint uppercase"><ArrowUpRight className="h-3 w-3" />{t("deps.uses", { n: out.length })}</h4>
        <ul>{out.map((e, i) => <Row key={i} e={e} other={e.to} />)}</ul>
        <h4 className="mt-2 flex items-center gap-1.5 px-2 py-1 text-2xs font-semibold tracking-wide text-faint uppercase"><ArrowDownLeft className="h-3 w-3" />{t("deps.usedBy", { n: inc.length })}</h4>
        <ul>{inc.map((e, i) => <Row key={i} e={e} other={e.from} />)}</ul>
      </div>
    </aside>
  );
}
