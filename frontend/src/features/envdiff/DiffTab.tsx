import { useEffect, useMemo, useRef, useState } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { useShallow } from "zustand/react/shallow";
import { AlertTriangle, ArrowLeftRight, Download, EyeOff, FileArchive, GitCompare, Loader2, Plus, Send, Square, Trash2, X } from "lucide-react";
import type { Change, Rule } from "@bindings/envdiff/models";
import type { DiffRow, DiffSideInfo, SideValue } from "@bindings/service/models";
import { Button } from "@/components/ui/button";
import { EnvBadge } from "@/components/ui/env-badge";
import { DropdownMenu } from "@/components/ui/menu";
import { Segmented } from "@/components/ui/segmented";
import { cn } from "@/lib/utils";
import type { MessageKey } from "@/lib/i18n";
import { connState, useConnections } from "@/stores/connections";
import { useContributeCommands } from "@/stores/commands";
import { currentLocale, useT } from "@/stores/settings";
import { canStart, MAX_SIDES, useEnvDiff, type DiffView, type ExportKind, type StatusFilter } from "@/stores/envdiff";
import { openKey } from "@/features/explorer/actions";
import { DiffView as SplitDiff } from "@/features/editor/DiffView";
import { EDIT_FORMATS, type EditFormat } from "@/features/editor/codemirror";
import { InlineDiff } from "./InlineDiff";

const ROW = 30;
const fmtN = (n: number) => n.toLocaleString(currentLocale());

/** Environment Diff (E9): compara pastas ou chaves entre ambientes e backups. */
export function DiffTab() {
  const t = useT();
  const st = useEnvDiff(useShallow((s) => ({ loadRules: s.loadRules, diffId: s.diffId, exportAs: s.exportAs, mode: s.mode, sides: s.sides, rules: s.rules, selected: s.selected, setMode: s.setMode, start: s.start, state: s.state })));
  const [showRules, setShowRules] = useState(false);
  useEffect(() => {
    void st.loadRules();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const exportItems = (only: boolean) =>
    (["html", "json", "csv", "md"] as ExportKind[]).map((k) => ({
      id: `diff.export.${only ? "changes" : "all"}.${k}`,
      title: `${t(only ? "diff.exportChanges" : "diff.exportAll")} (${k.toUpperCase()})`,
      category: t("diff.title"),
      disabled: !st.diffId || st.state !== "done",
      run: () => void st.exportAs(k, only),
    }));
  const targets = useSyncTargets();
  useContributeCommands("diff", true, () => [
    { id: "diff.start", title: t("diff.compare"), category: t("diff.title"), disabled: !canStart(st), run: () => void st.start() },
    ...targets.map((tg) => ({
      id: `diff.sync.${tg.index}`,
      title: t("diff.syncFilteredCmd", { name: tg.name }),
      category: t("diff.title"),
      disabled: !st.diffId || st.state !== "done" || tg.readOnly,
      run: () => useEnvDiff.getState().sync(tg.index, {}),
    })),
    ...exportItems(true),
    ...exportItems(false),
  ]);

  return (
    <div className="flex h-full min-h-0 flex-col gap-3 p-4">
      <header className="flex flex-wrap items-center gap-3">
        <GitCompare className="h-5 w-5 text-accent" />
        <h1 className="text-lg font-semibold">{t("diff.title")}</h1>
        <Segmented
          label={t("diff.mode")}
          value={st.mode}
          onChange={st.setMode}
          options={[
            { value: "prefix", label: t("diff.mode.prefix") },
            { value: "keys", label: t("diff.mode.keys") },
          ]}
        />
        <div className="flex-1" />
        {st.mode === "prefix" && (
          <Button size="sm" variant="ghost" onClick={() => setShowRules((v) => !v)} aria-expanded={showRules}>
            <EyeOff className="h-3.5 w-3.5" />
            {t("diff.ignored", { n: st.rules.length })}
          </Button>
        )}
      </header>
      <SidesForm />
      {showRules && st.mode === "prefix" && <RulesPanel onClose={() => setShowRules(false)} />}
      <StatusLine />
      {st.mode === "prefix" ? <Results /> : st.selected === "keys" && <Detail onClose={() => useEnvDiff.setState({ selected: null, compare: null })} />}
    </div>
  );
}

function SidesForm() {
  const t = useT();
  const { mode, sides, setSide, addSide, removeSide, swap, pickFile, start, cancel, state } = useEnvDiff(useShallow((s) => ({ mode: s.mode, sides: s.sides, setSide: s.setSide, addSide: s.addSide, removeSide: s.removeSide, swap: s.swap, pickFile: s.pickFile, start: s.start, cancel: s.cancel, state: s.state })));
  const connections = useConnections((s) => s.connections);
  const statuses = useConnections((s) => s.statuses);
  const online = connections.filter((c) => ["connected", "reconnecting"].includes(connState(statuses[c.id])));
  const running = state === "running";
  return (
    <form
      className="flex flex-col gap-2 rounded-xl border border-line bg-surface/60 p-3"
      onSubmit={(e) => {
        e.preventDefault();
        void start();
      }}
    >
      {sides.map((side, i) => {
        const conn = connections.find((c) => c.id === side.connId);
        return (
          <div key={i} className="flex flex-wrap items-center gap-2" data-side={i}>
            <span className="w-20 shrink-0 text-xs font-medium text-muted">{i === 0 ? t("diff.source") : t("diff.target", { n: sides.length > 2 ? i : "" }).trim()}</span>
            <select
              aria-label={t("diff.sideSource", { n: i + 1 })}
              value={side.source === "file" ? "__file" : side.connId}
              onChange={(e) => (e.target.value === "__file" ? void pickFile(i) : setSide(i, { source: "conn", connId: e.target.value }))}
              className="h-8 min-w-48 rounded-lg border border-line-strong bg-bg/60 px-2 text-ui text-fg focus:border-accent-2 focus:outline-none"
            >
              <option value="">{t("diff.chooseConn")}</option>
              {online.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                  {c.environment ? ` (${c.environment.toUpperCase()})` : ""}
                </option>
              ))}
              {mode === "prefix" && <option value="__file">{side.source === "file" ? fileName(side.file) : t("diff.backupFile")}</option>}
            </select>
            {side.source === "conn" && conn && <EnvBadge env={conn.environment} />}
            {side.source === "file" && (
              <Button type="button" size="sm" variant="ghost" onClick={() => void pickFile(i)} title={side.file}>
                <FileArchive className="h-3.5 w-3.5" />
                {t("diff.changeFile")}
              </Button>
            )}
            <input
              value={side.path}
              onChange={(e) => setSide(i, { path: e.target.value })}
              placeholder={mode === "prefix" ? t("diff.prefixPlaceholder") : t("diff.keyPlaceholder")}
              aria-label={t(mode === "prefix" ? "diff.sidePrefix" : "diff.sideKey", { n: i + 1 })}
              className="h-8 min-w-56 flex-1 rounded-lg border border-line-strong bg-bg/60 px-3 font-mono text-ui text-fg placeholder:text-faint focus:border-accent-2 focus:outline-none"
            />
            {sides.length > 2 && (
              <Button type="button" size="icon" variant="ghost" onClick={() => removeSide(i)} title={t("diff.removeSide")} aria-label={t("diff.removeSide")}>
                <Trash2 className="h-3.5 w-3.5" />
              </Button>
            )}
          </div>
        );
      })}
      <div className="flex flex-wrap items-center gap-2 pt-1">
        <Button type="button" size="sm" variant="ghost" disabled={sides.length >= MAX_SIDES} onClick={addSide}>
          <Plus className="h-3.5 w-3.5" />
          {t("diff.addSide")}
        </Button>
        <Button type="button" size="sm" variant="ghost" onClick={swap}>
          <ArrowLeftRight className="h-3.5 w-3.5" />
          {t("diff.swap")}
        </Button>
        <span className="text-xs text-faint">{t(mode === "prefix" ? "diff.prefixHint" : "diff.keysHint")}</span>
        <div className="flex-1" />
        {running ? (
          <Button type="button" variant="ghost" onClick={cancel}>
            <Square className="h-3.5 w-3.5" />
            {t("common.cancel")}
          </Button>
        ) : (
          <Button type="submit" disabled={!canStart({ mode, sides })}>
            <GitCompare className="h-4 w-4" />
            {t("diff.compare")}
          </Button>
        )}
      </div>
    </form>
  );
}

const fileName = (p: string) => p.split(/[\\/]/).pop() ?? p;

function StatusLine() {
  const t = useT();
  const { state, progress, info, error, mode } = useEnvDiff(useShallow((s) => ({ state: s.state, progress: s.progress, info: s.info, error: s.error, mode: s.mode })));
  if (state === "idle" || mode === "keys" && state !== "error") return null;
  return (
    <div role="status" className="flex flex-wrap items-center gap-3 text-xs text-muted">
      {state === "running" && <Loader2 className="h-3.5 w-3.5 animate-spin text-accent" />}
      {state === "error" && <AlertTriangle className="h-3.5 w-3.5 text-danger" />}
      <span>{t(`diff.state.${state}` as MessageKey)}</span>
      {progress?.scanned?.map((n, i) => (
        <span key={i}>
          {info[i]?.name ?? `#${i + 1}`}: {t("diff.scanned", { n: fmtN(n) })}
          {progress.revisions?.[i] ? ` · rev ${progress.revisions[i]}` : ""}
        </span>
      ))}
      {progress?.truncated && <span className="text-warning">{t("diff.truncated")}</span>}
      {error && <span className="text-danger">{t(error.code as MessageKey)} {error.message}</span>}
    </div>
  );
}

const STATUS_FILTERS: StatusFilter[] = ["changes", "different", "onlySource", "onlyTarget", "identical", ""];

function Results() {
  const t = useT();
  const { state, progress, filter, setFilter, rows, total, loadRows, loadingRows, info, selected, select, exportAs, diffId } = useEnvDiff(useShallow((s) => ({ state: s.state, progress: s.progress, filter: s.filter, setFilter: s.setFilter, rows: s.rows, total: s.total, loadRows: s.loadRows, loadingRows: s.loadingRows, info: s.info, selected: s.selected, select: s.select, exportAs: s.exportAs, diffId: s.diffId })));
  const { checked, toggleCheck, setChecked, sync, syncCounts } = useEnvDiff(useShallow((s) => ({ checked: s.checked, toggleCheck: s.toggleCheck, setChecked: s.setChecked, sync: s.sync, syncCounts: s.targets })));
  const targets = useSyncTargets();
  const [onlyChanges, setOnlyChanges] = useState(true);
  const parent = useRef<HTMLDivElement>(null);
  const v = useVirtualizer({ count: rows.length, getScrollElement: () => parent.current, estimateSize: () => ROW, overscan: 12, initialRect: { width: 800, height: 600 } });
  if (state !== "done" || !progress) return null;
  const c = progress.counts;
  const count: Record<StatusFilter, number> = {
    "": c.identical + c.different + c.onlySource + c.onlyTarget,
    changes: c.different + c.onlySource + c.onlyTarget,
    different: c.different,
    onlySource: c.onlySource,
    onlyTarget: c.onlyTarget,
    identical: c.identical,
  };
  const n = info.length;
  const grid = { gridTemplateColumns: `32px minmax(220px,2fr) 130px repeat(${n}, minmax(120px,1fr))` };
  const checkedIds = Object.keys(checked);
  const allLoaded = rows.length > 0 && rows.every((r) => checked[r.relId]);
  return (
    <div className="flex min-h-0 flex-1 flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <div role="radiogroup" aria-label={t("diff.filter")} className="flex flex-wrap gap-1">
          {STATUS_FILTERS.map((f) => (
            <button
              key={f || "all"}
              role="radio"
              aria-checked={filter.status === f}
              onClick={() => setFilter({ status: f })}
              className={cn(
                "flex h-7 items-center gap-1.5 rounded-full border px-3 text-xs transition-ui",
                filter.status === f ? "border-accent bg-accent/15 text-fg" : "border-line text-muted hover:text-fg",
              )}
            >
              {f === "onlySource" && n > 2 ? t("diff.status.missingSome") : t(`diff.filter.${f || "all"}` as MessageKey)}
              <span className="font-mono text-2xs">{fmtN(count[f])}</span>
            </button>
          ))}
        </div>
        {c.ignored > 0 && <span className="text-xs text-muted">{t("diff.ignoredCount", { n: fmtN(c.ignored) })}</span>}
        <div className="flex-1" />
        <input
          value={filter.text}
          onChange={(e) => setFilter({ text: e.target.value })}
          placeholder={t("diff.filterText")}
          aria-label={t("diff.filterText")}
          className="h-8 w-56 rounded-lg border border-line-strong bg-bg/60 px-3 text-ui text-fg placeholder:text-faint focus:border-accent-2 focus:outline-none"
        />
        <DropdownMenu
          trigger={
            <Button size="sm" variant="ghost" disabled={!diffId}>
              <Download className="h-3.5 w-3.5" />
              {t("diff.export")}
            </Button>
          }
          header={
            <label className="flex items-center gap-2 px-2.5 py-1.5 text-xs text-muted">
              <input type="checkbox" checked={onlyChanges} onChange={(e) => setOnlyChanges(e.target.checked)} />
              {t("diff.exportOnlyChanges")}
            </label>
          }
          items={(["html", "json", "csv", "md"] as ExportKind[]).map((k) => ({ label: t(`diff.export.${k}` as MessageKey), onSelect: () => void exportAs(k, onlyChanges) }))}
        />
        {targets.length > 0 && (
          <DropdownMenu
            trigger={
              <Button size="sm" variant="ghost" disabled={!diffId}>
                <Send className="h-3.5 w-3.5" />
                {t("diff.sync")}
              </Button>
            }
            items={targets.flatMap((tg) => [
              {
                label: t("diff.syncChecked", { n: fmtN(checkedIds.length), name: tg.name }),
                disabled: checkedIds.length === 0 || tg.readOnly,
                onSelect: () => sync(tg.index, { relIds: checkedIds }),
              },
              {
                label:
                  t("diff.syncFiltered", { n: fmtN(syncCounts[tg.index]?.writes ?? 0), name: tg.name }) +
                  (syncCounts[tg.index]?.extra ? ` (${t("diff.syncExtra", { n: fmtN(syncCounts[tg.index].extra) })})` : ""),
                disabled: tg.readOnly || !(syncCounts[tg.index]?.writes || syncCounts[tg.index]?.extra),
                onSelect: () => sync(tg.index, {}),
              },
            ])}
            header={targets.some((tg) => tg.readOnly) ? <p className="px-2.5 py-1.5 text-xs text-warning">{t("diff.syncReadOnly", { name: targets.filter((tg) => tg.readOnly).map((tg) => tg.name).join(", ") })}</p> : undefined}
          />
        )}
      </div>
      <div className={cn("flex min-h-0 flex-col overflow-hidden rounded-xl border border-line", selected ? "basis-[42%]" : "flex-1")}>
        <div className="grid shrink-0 border-b border-line bg-surface text-xs font-medium text-muted" style={grid}>
          <span className="flex items-center justify-center">
            <input type="checkbox" aria-label={t("diff.checkAll")} title={t("diff.checkAll")} checked={allLoaded} onChange={(e) => setChecked(rows.map((r) => r.relId), e.target.checked)} />
          </span>
          <span className="px-3 py-1.5">{t("diff.key")}</span>
          <span className="px-2 py-1.5">{t("diff.status")}</span>
          {info.map((s, i) => (
            <span key={i} className="flex min-w-0 items-center gap-1.5 border-l border-line px-2 py-1.5" title={`${s.name} ${s.prefix}`}>
              <span className="truncate">{s.name}</span>
              <EnvBadge env={s.environment} />
            </span>
          ))}
        </div>
        {rows.length === 0 ? (
          <div className="grid flex-1 place-items-center p-6 text-sm text-muted">{loadingRows ? t("common.loading") : t("diff.noRows")}</div>
        ) : (
          <div ref={parent} className="min-h-0 flex-1 overflow-auto" role="grid" aria-label={t("diff.results")} aria-rowcount={total}>
            <div style={{ height: v.getTotalSize() + (rows.length < total ? 40 : 0), position: "relative" }}>
              {v.getVirtualItems().map((it) => (
                <RowView
                  key={it.key}
                  row={rows[it.index]}
                  top={it.start}
                  grid={grid}
                  info={info}
                  active={selected === rows[it.index].relId}
                  checked={!!checked[rows[it.index].relId]}
                  onCheck={() => toggleCheck(rows[it.index].relId)}
                  onSelect={() => void select(rows[it.index].relId)}
                />
              ))}
              {rows.length < total && (
                <div className="absolute inset-x-0 flex justify-center py-1.5" style={{ top: v.getTotalSize() }}>
                  <Button size="sm" variant="ghost" disabled={loadingRows} onClick={() => void loadRows(false)}>
                    {t("diff.more", { shown: fmtN(rows.length), total: fmtN(total) })}
                  </Button>
                </div>
              )}
            </div>
          </div>
        )}
      </div>
      {selected && <Detail onClose={() => void select(null)} />}
    </div>
  );
}

const cellStyle: Record<string, string> = {
  base: "text-muted",
  same: "text-success",
  differs: "text-warning font-medium",
  missing: "text-danger",
  only: "text-accent font-medium",
};
const statusStyle: Record<string, string> = {
  identical: "text-success",
  different: "text-warning",
  onlySource: "text-danger",
  onlyTarget: "text-accent",
};

function RowView({
  row,
  top,
  grid,
  info,
  active,
  checked,
  onCheck,
  onSelect,
}: {
  row: DiffRow;
  top: number;
  grid: React.CSSProperties;
  info: DiffSideInfo[];
  active: boolean;
  checked: boolean;
  onCheck: () => void;
  onSelect: () => void;
}) {
  const t = useT();
  const statusText = row.status === "onlySource" && info.length > 2 ? t("diff.status.missingSome") : t(`diff.status.${row.status}` as MessageKey);
  return (
    <div
      role="row"
      aria-selected={active}
      tabIndex={0}
      data-rel={row.key}
      onClick={onSelect}
      onKeyDown={(e) => (e.key === "Enter" || e.key === " ") && (e.preventDefault(), onSelect())}
      className={cn("absolute inset-x-0 grid cursor-default items-center border-b border-line/40 text-ui hover:bg-surface-hover", active && "bg-accent/12")}
      style={{ ...grid, top, height: ROW }}
    >
      <span className="flex items-center justify-center" onClick={(e) => e.stopPropagation()} onKeyDown={(e) => e.stopPropagation()}>
        <input type="checkbox" aria-label={t("diff.checkRow", { key: row.key || t("diff.rootKey") })} checked={checked} onChange={onCheck} />
      </span>
      <span className="truncate px-3 font-mono" title={row.key}>
        {row.key || t("diff.rootKey")}
      </span>
      <span className={cn("truncate px-2 text-xs", statusStyle[row.status])} title={row.ignored ? t("diff.ignoredOnly") : undefined}>
        {statusText}
        {row.ignored && " *"}
      </span>
      {(row.cells ?? []).map((c, i) => (
        <span key={i} className={cn("truncate border-l border-line/40 px-2 text-xs", cellStyle[c.state])} title={c.state === "missing" ? undefined : `rev ${c.modRevision} · ${c.size} B · sha256 ${c.hash}…`}>
          {t(`diff.cell.${c.state}` as MessageKey)}
          {c.state !== "missing" && <span className="ml-1.5 font-mono text-2xs text-faint">r{c.modRevision}</span>}
        </span>
      ))}
    </div>
  );
}

const editFormat = (f?: string): EditFormat => (EDIT_FORMATS.includes(f as EditFormat) ? (f as EditFormat) : "text");

/** Valores da linha aberta: lado a lado, inline ou estrutural (origem × destino escolhido). */
function Detail({ onClose }: { onClose: () => void }) {
  const t = useT();
  const { compare, loadingValues, view, setView, target, setTarget, info, rows, selected, mode, ignoreField } = useEnvDiff(useShallow((s) => ({ compare: s.compare, loadingValues: s.loadingValues, view: s.view, setView: s.setView, target: s.target, setTarget: s.setTarget, info: s.info, rows: s.rows, selected: s.selected, mode: s.mode, ignoreField: s.ignoreField })));
  const row = rows.find((r) => r.relId === selected);
  const sync = useEnvDiff((s) => s.sync);
  const syncTarget = useSyncTargets().find((tg) => tg.index === target);
  const values = compare?.values ?? [];
  const a = values[0];
  const b = values[target];
  const keyLabel = mode === "keys" ? info.map((s) => s.prefix).join(" × ") : row?.key || t("diff.rootKey");
  const format = editFormat(a?.present ? a.format : b?.format);
  return (
    <section aria-label={t("diff.detail")} className="flex min-h-0 flex-1 flex-col gap-2 rounded-xl border border-line bg-surface/40 p-3">
      <div className="flex flex-wrap items-center gap-2">
        <span className="min-w-0 truncate font-mono text-sm font-medium" title={keyLabel}>
          {keyLabel}
        </span>
        {info.length > 2 && (
          <label className="flex items-center gap-1.5 text-xs text-muted">
            {t("diff.compareWith")}
            <select value={target} onChange={(e) => setTarget(Number(e.target.value))} className="h-7 rounded-lg border border-line-strong bg-bg/60 px-2 text-xs text-fg">
              {info.slice(1).map((s, i) => (
                <option key={i + 1} value={i + 1}>
                  {s.name}
                </option>
              ))}
            </select>
          </label>
        )}
        <div className="flex-1" />
        {mode === "prefix" && row && syncTarget && (
          <Button
            size="sm"
            variant="ghost"
            disabled={syncTarget.readOnly}
            title={syncTarget.readOnly ? t("diff.syncReadOnly", { name: syncTarget.name }) : undefined}
            onClick={() => sync(target, { relIds: [row.relId] })}
          >
            <Send className="h-3.5 w-3.5" />
            {t("diff.syncRow", { name: syncTarget.name })}
          </Button>
        )}
        <Segmented<DiffView>
          label={t("diff.view")}
          value={view}
          onChange={setView}
          options={[
            { value: "split", label: t("diff.view.split") },
            { value: "inline", label: t("diff.view.inline") },
            { value: "structural", label: t("diff.view.structural") },
          ]}
        />
        <Button size="icon" variant="ghost" onClick={onClose} aria-label={t("common.close")} title={t("common.close")}>
          <X className="h-4 w-4" />
        </Button>
      </div>
      {loadingValues || !compare ? (
        <div className="grid flex-1 place-items-center text-sm text-muted">{t("common.loading")}</div>
      ) : (
        <>
          <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs">
            {[0, target].map((i) => (
              <SideNote key={i} side={info[i]} value={values[i]} keyId={mode === "keys" ? info[i]?.prefixId : row?.cells?.[i]?.keyId} />
            ))}
          </div>
          {view === "structural" ? (
            <StructuralView
              changes={compare.structural?.[target]?.changes ?? []}
              ok={!!compare.structural?.[target]?.ok}
              truncated={!!compare.structural?.[target]?.truncated}
              formattingOnly={!!a?.present && !!b?.present && (a.text !== b.text || a.size !== b.size)}
              scopes={mode === "keys" ? [] : ignoreScopes(row?.key ?? "", sepOfSide(info[0]), t)}
              onIgnore={(p, prefix) => void ignoreField(p, prefix)}
            />
          ) : a?.binary || b?.binary ? (
            <div className="grid flex-1 place-items-center text-sm text-muted">{t("diff.binary")}</div>
          ) : view === "split" ? (
            <SplitDiff className="min-h-0 flex-1" a={a?.text ?? ""} b={b?.text ?? ""} aLabel={info[0]?.name ?? ""} bLabel={info[target]?.name ?? ""} format={format} />
          ) : (
            <InlineDiff className="min-h-0 flex-1" a={a?.text ?? ""} b={b?.text ?? ""} format={format} />
          )}
        </>
      )}
    </section>
  );
}

/** Destinos que podem receber a sincronização (conexões; backup não recebe escrita). */
function useSyncTargets(): { index: number; name: string; readOnly: boolean }[] {
  const info = useEnvDiff((s) => s.info);
  const connections = useConnections((s) => s.connections);
  return useMemo(
    () =>
      info.flatMap((side, i) =>
        i === 0 || !side.connId ? [] : [{ index: i, name: side.name, readOnly: !!connections.find((c) => c.id === side.connId)?.readOnly }],
      ),
    [info, connections],
  );
}

/** Separador da conexão do lado (arquivo: "/"). */
function sepOfSide(side?: DiffSideInfo): string {
  if (!side?.connId) return "/";
  return useConnections.getState().connections.find((c) => c.id === side.connId)?.separator || "/";
}

/** Onde vale o campo ignorado: todas as chaves, a pasta da chave ou só ela. */
function ignoreScopes(key: string, sep: string, t: ReturnType<typeof useT>): { label: string; prefix: string }[] {
  if (!key) return [];
  const i = key.lastIndexOf(sep, key.length - sep.length - 1);
  const folder = i > 0 ? key.slice(0, i + sep.length) : "";
  return [
    { label: t("diff.ignoreAll"), prefix: "" },
    ...(folder ? [{ label: t("diff.ignoreFolder", { p: folder }), prefix: folder }] : []),
    { label: t("diff.ignoreKey", { k: key }), prefix: key },
  ];
}

function SideNote({ side, value, keyId }: { side?: DiffSideInfo; value?: SideValue; keyId?: string }) {
  const t = useT();
  if (!side || !value) return null;
  const notes: string[] = [];
  if (!value.present) notes.push(t("diff.absent"));
  else notes.push(`${fmtN(value.size)} B`, value.modRevision ? `rev ${value.modRevision}` : "");
  if (value.truncated) notes.push(t("diff.valueTruncated"));
  if (value.error) notes.push(t(value.error as MessageKey));
  return (
    <span className="flex items-center gap-1.5 text-muted">
      <span className="font-medium text-fg">{side.name}</span>
      <EnvBadge env={side.environment} />
      {notes.filter(Boolean).join(" · ")}
      {value.changed && (
        <span className="flex items-center gap-1 text-warning">
          <AlertTriangle className="h-3 w-3" />
          {t("diff.changedSince")}
        </span>
      )}
      {keyId && side.connId && value.present && (
        <button type="button" className="text-accent hover:underline" onClick={() => openKey(side.connId, keyId)}>
          {t("diff.openKey")}
        </button>
      )}
    </span>
  );
}

export function StructuralView({
  changes,
  ok,
  truncated,
  formattingOnly,
  scopes,
  onIgnore,
  labels,
}: {
  changes: Change[];
  ok: boolean;
  truncated: boolean;
  /** Os textos diferem: sem mudança de conteúdo, a diferença é de formatação. */
  formattingOnly: boolean;
  /** Onde o campo ignorado vale (vazio: só em todas as chaves). */
  scopes: { label: string; prefix: string }[];
  /** Sem ele (linha do tempo da chave), não há botão de ignorar campo. */
  onIgnore?: (pointer: string, prefix: string) => void;
  /** Cabeçalhos das colunas de valor (padrão: origem e destino). */
  labels?: [string, string];
}) {
  const t = useT();
  if (!ok) return <div className="grid flex-1 place-items-center text-sm text-muted">{t("diff.notStructured")}</div>;
  const formatting = formattingOnly && !changes.some((c) => !c.ignored) && <div className="p-2 text-xs text-muted">{t("diff.formattingOnly")}</div>;
  if (changes.length === 0)
    return <div className={cn("grid flex-1 place-items-center p-4 text-center text-sm", formattingOnly ? "text-muted" : "text-success")}>{formattingOnly ? t("diff.formattingOnly") : t("diff.noStructuralChanges")}</div>;
  const ignoreBtn = (
    <Button size="icon" variant="ghost" title={t("diff.ignoreThis")} aria-label={t("diff.ignoreThis")}>
      <EyeOff className="h-3.5 w-3.5" />
    </Button>
  );
  return (
    <div className="min-h-0 flex-1 overflow-auto rounded-xl border border-line">
      <table className="w-full text-ui">
        <thead className="sticky top-0 bg-surface text-left text-xs text-muted">
          <tr>
            <th className="px-3 py-1.5 font-medium">{t("diff.field")}</th>
            <th className="px-2 py-1.5 font-medium">{t("diff.change")}</th>
            <th className="px-2 py-1.5 font-medium">{labels?.[0] ?? t("diff.source")}</th>
            <th className="px-2 py-1.5 font-medium">{labels?.[1] ?? t("diff.targetValue")}</th>
            <th className="w-10" />
          </tr>
        </thead>
        <tbody>
          {changes.map((c) => (
            <tr key={c.path + c.kind} className={cn("border-t border-line/40 align-top", c.ignored && "opacity-55")}>
              <td className="px-3 py-1 font-mono break-all">
                {c.path || "/"}
                {c.ignored && <span className="ml-2 rounded bg-surface-hover px-1 text-2xs text-muted">{t("diff.ignoredTag")}</span>}
              </td>
              <td className="px-2 py-1 text-xs">{t(`diff.kind.${c.kind}` as MessageKey)}</td>
              <td className="px-2 py-1 font-mono text-xs break-all text-danger">{c.left}</td>
              <td className="px-2 py-1 font-mono text-xs break-all text-success">{c.right}</td>
              <td className="px-1 py-0.5">
                {onIgnore &&
                  !c.ignored &&
                  c.path &&
                  (scopes.length > 1 ? (
                    <DropdownMenu trigger={ignoreBtn} items={scopes.map((sc) => ({ label: sc.label, onSelect: () => onIgnore(c.path, sc.prefix) }))} />
                  ) : (
                    <Button size="icon" variant="ghost" title={t("diff.ignoreThis")} aria-label={t("diff.ignoreThis")} onClick={() => onIgnore(c.path, "")}>
                      <EyeOff className="h-3.5 w-3.5" />
                    </Button>
                  ))}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {formatting}
      {truncated && <div className="p-2 text-xs text-warning">{t("diff.changesTruncated")}</div>}
    </div>
  );
}

/** Campos ignorados (JSON Pointer com curingas), por prefixo da chave relativa. */
function RulesPanel({ onClose }: { onClose: () => void }) {
  const t = useT();
  const { rules, saveRules } = useEnvDiff(useShallow((s) => ({ rules: s.rules, saveRules: s.saveRules })));
  const [draft, setDraft] = useState<Rule[]>(() => (rules.length ? rules : [{ prefix: "", pattern: "" }]));
  const dirty = useMemo(() => JSON.stringify(draft.filter((r) => r.pattern.trim())) !== JSON.stringify(rules), [draft, rules]);
  const set = (i: number, patch: Partial<Rule>) => setDraft((d) => d.map((r, j) => (j === i ? { ...r, ...patch } : r)));
  return (
    <section aria-label={t("diff.rulesTitle")} className="flex flex-col gap-2 rounded-xl border border-line bg-surface/40 p-3">
      <div className="flex items-center gap-2">
        <EyeOff className="h-4 w-4 text-muted" />
        <span className="font-medium">{t("diff.rulesTitle")}</span>
        <span className="text-xs text-muted">{t("diff.rulesHint")}</span>
        <div className="flex-1" />
        <Button size="icon" variant="ghost" onClick={onClose} aria-label={t("common.close")}>
          <X className="h-4 w-4" />
        </Button>
      </div>
      {draft.map((r, i) => (
        <div key={i} className="flex items-center gap-2" data-rule={i}>
          <input
            value={r.prefix}
            onChange={(e) => set(i, { prefix: e.target.value })}
            placeholder={t("diff.rulePrefix")}
            aria-label={t("diff.rulePrefix")}
            className="h-8 w-56 rounded-lg border border-line-strong bg-bg/60 px-3 font-mono text-ui text-fg placeholder:text-faint focus:border-accent-2 focus:outline-none"
          />
          <input
            value={r.pattern}
            onChange={(e) => set(i, { pattern: e.target.value })}
            placeholder="/metadata/updatedAt"
            aria-label={t("diff.rulePattern")}
            className="h-8 flex-1 rounded-lg border border-line-strong bg-bg/60 px-3 font-mono text-ui text-fg placeholder:text-faint focus:border-accent-2 focus:outline-none"
          />
          <Button size="icon" variant="ghost" onClick={() => setDraft((d) => d.filter((_, j) => j !== i))} aria-label={t("diff.removeRule")} title={t("diff.removeRule")}>
            <Trash2 className="h-3.5 w-3.5" />
          </Button>
        </div>
      ))}
      <div className="flex items-center gap-2">
        <Button size="sm" variant="ghost" onClick={() => setDraft((d) => [...d, { prefix: "", pattern: "" }])}>
          <Plus className="h-3.5 w-3.5" />
          {t("diff.addRule")}
        </Button>
        <span className="text-xs text-faint">{t("diff.rulesExamples")}</span>
        <div className="flex-1" />
        <Button size="sm" disabled={!dirty} onClick={() => void saveRules(draft.filter((r) => r.pattern.trim()))}>
          {t("common.save")}
        </Button>
      </div>
    </section>
  );
}

/** Só para testes. */
export const StructuralViewForTest = StructuralView;
