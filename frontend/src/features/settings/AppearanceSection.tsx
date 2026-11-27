import { Check, RotateCcw, TriangleAlert } from "lucide-react";
import type { Appearance } from "@bindings/settings/models";
import { Button } from "@/components/ui/button";
import { Segmented } from "@/components/ui/segmented";
import { AA, contrast, isHex } from "@/lib/contrast";
import { effectivePalette, themes, type Theme } from "@/lib/themes";
import type { MessageKey } from "@/lib/i18n";
import { cn } from "@/lib/utils";
import { useResolvedTheme, useSettings, useT } from "@/stores/settings";

export const defaultAppearance: Appearance = {
  accentColor: "",
  accent2Color: "",
  uiFont: "",
  monoFont: "",
  fontSize: 13,
  editorFontSize: 13,
  lineHeight: 1.55,
  density: "normal",
  iconSize: "normal",
  transparency: 25,
};

const uiFonts = ["Inter", "Noto Sans", "Ubuntu", "Cantarell", "DejaVu Sans", "Segoe UI", "Roboto", "Helvetica Neue"];
const monoFonts = ["JetBrains Mono", "Fira Code", "Cascadia Code", "Ubuntu Mono", "DejaVu Sans Mono", "Source Code Pro", "Consolas", "Menlo"];

/** Escolha de tema (cartões com amostra) e ajustes visuais por cima dele. */
export function AppearanceSection({ Row }: { Row: (p: { label: string; hint?: string; children: React.ReactNode }) => React.ReactNode }) {
  const t = useT();
  const settings = useSettings((s) => s.settings!);
  const update = useSettings((s) => s.update);
  const theme = useResolvedTheme();
  const a = settings.appearance;
  // lê do store na hora: duas mudanças seguidas sem re-render não se sobrescrevem
  const set = (patch: Partial<Appearance>) => update({ appearance: { ...useSettings.getState().settings!.appearance, ...patch } }, { quiet: true });

  return (
    <>
      <div>
        <div className="mb-2 font-medium">{t("settings.theme")}</div>
        <div role="radiogroup" aria-label={t("settings.theme")} className="grid grid-cols-[repeat(auto-fill,minmax(150px,1fr))] gap-2">
          <ThemeCard id="system" label={t("settings.theme.system")} selected={settings.theme === "system"} onSelect={() => update({ theme: "system" })} />
          {themes.map((th) => (
            <ThemeCard key={th.id} id={th.id} theme={th} label={t(`theme.${th.id}` as MessageKey)} selected={settings.theme === th.id} onSelect={() => update({ theme: th.id })} />
          ))}
        </div>
      </div>
      <Row label={t("settings.accent")} hint={t("settings.accent.hint")}>
        <div className="flex items-center gap-3">
          <ColorPick label={t("settings.accent1")} value={a.accentColor} fallback={theme.palette.accent} onChange={(accentColor) => set({ accentColor })} />
          <ColorPick label={t("settings.accent2")} value={a.accent2Color} fallback={theme.palette.accent2} onChange={(accent2Color) => set({ accent2Color })} />
        </div>
      </Row>
      <AccentWarning theme={theme} a={a} />
      <Row label={t("settings.uiFont")} hint={t("settings.font.hint")}>
        <FontInput id="ui-font" value={a.uiFont} placeholder="Inter" options={uiFonts} onChange={(uiFont) => set({ uiFont })} />
      </Row>
      <Row label={t("settings.monoFont")}>
        <FontInput id="mono-font" value={a.monoFont} placeholder="JetBrains Mono" options={monoFonts} onChange={(monoFont) => set({ monoFont })} mono />
      </Row>
      <Row label={t("settings.fontSize")}>
        <Range label={t("settings.fontSize")} min={11} max={18} step={1} value={a.fontSize} unit="px" onChange={(fontSize) => set({ fontSize })} />
      </Row>
      <Row label={t("settings.editorFontSize")}>
        <Range label={t("settings.editorFontSize")} min={10} max={24} step={1} value={a.editorFontSize} unit="px" onChange={(editorFontSize) => set({ editorFontSize })} />
      </Row>
      <Row label={t("settings.lineHeight")} hint={t("settings.lineHeight.hint")}>
        <Range label={t("settings.lineHeight")} min={1.2} max={2.2} step={0.05} value={a.lineHeight} onChange={(lineHeight) => set({ lineHeight })} />
      </Row>
      <Row label={t("settings.density")}>
        <Segmented
          label={t("settings.density")}
          value={a.density}
          onChange={(density) => set({ density })}
          options={(["compact", "normal", "comfortable"] as const).map((v) => ({ value: v, label: t(`settings.density.${v}`) }))}
        />
      </Row>
      <Row label={t("settings.iconSize")}>
        <Segmented
          label={t("settings.iconSize")}
          value={a.iconSize}
          onChange={(iconSize) => set({ iconSize })}
          options={(["small", "normal", "large"] as const).map((v) => ({ value: v, label: t(`settings.iconSize.${v}`) }))}
        />
      </Row>
      <Row label={t("settings.transparency")} hint={t("settings.transparency.hint")}>
        <Range label={t("settings.transparency")} min={0} max={60} step={5} value={a.transparency} unit="%" onChange={(transparency) => set({ transparency })} />
      </Row>
      <Row label={t("settings.appearance.reset")} hint={t("settings.appearance.resetHint")}>
        <Button variant="ghost" onClick={() => update({ appearance: { ...defaultAppearance } })}>
          <RotateCcw className="h-4 w-4" />
          {t("settings.appearance.reset")}
        </Button>
      </Row>
    </>
  );
}

function ThemeCard({ id, theme, label, selected, onSelect }: { id: string; theme?: Theme; label: string; selected: boolean; onSelect: () => void }) {
  const p = theme?.palette;
  return (
    <button
      type="button"
      role="radio"
      aria-checked={selected}
      data-theme-id={id}
      onClick={onSelect}
      className={cn(
        "flex flex-col overflow-hidden rounded-lg border text-left transition-ui",
        selected ? "border-accent shadow-glow" : "border-line hover:border-line-strong",
      )}
    >
      {p ? (
        <div className="flex h-12 flex-col justify-between p-2" style={{ background: p.bg }}>
          <div className="h-1.5 w-2/3 rounded-full" style={{ background: p.text }} />
          <div className="flex gap-1">
            {[p.accent, p.accent2, p.success, p.warning, p.danger].map((c) => (
              <span key={c} className="h-3 w-3 rounded-full" style={{ background: c }} />
            ))}
            <span className="ml-auto h-3 w-6 rounded" style={{ background: p.surface, border: `1px solid ${p.border}` }} />
          </div>
        </div>
      ) : (
        <div className="flex h-12">
          <div className="flex-1" style={{ background: themes[0].palette.bg }} />
          <div className="flex-1" style={{ background: themes[10].palette.bg }} />
        </div>
      )}
      <div className="flex items-center gap-1.5 bg-surface px-2 py-1.5 text-xs">
        <span className="flex-1 truncate">{label}</span>
        {selected && <Check className="h-3.5 w-3.5 text-accent" />}
      </div>
    </button>
  );
}

function ColorPick({ label, value, fallback, onChange }: { label: string; value: string; fallback: string; onChange: (v: string) => void }) {
  const t = useT();
  return (
    <div className="flex items-center gap-1.5">
      <label className="flex items-center gap-1.5 text-xs text-muted">
        <input
          type="color"
          aria-label={label}
          value={value || fallback}
          onChange={(e) => isHex(e.target.value) && onChange(e.target.value)}
          className="h-7 w-9 cursor-pointer rounded border border-line-strong bg-transparent p-0.5"
        />
        {label}
      </label>
      {value && (
        <button type="button" className="rounded p-0.5 text-faint hover:text-fg" onClick={() => onChange("")} title={t("settings.accent.resetOne")} aria-label={t("settings.accent.resetOne")}>
          <RotateCcw className="h-3 w-3" />
        </button>
      )}
    </div>
  );
}

/** Cor personalizada ilegível como texto sobre os fundos do tema: avisa (não bloqueia). */
function AccentWarning({ theme, a }: { theme: Theme; a: Appearance }) {
  const t = useT();
  if (!a.accentColor && !a.accent2Color) return null;
  const p = effectivePalette(theme, { accent: a.accentColor || undefined, accent2: a.accent2Color || undefined });
  const min = Math.min(...[p.bg, p.bgElevated, p.surface].flatMap((bg) => [contrast(p.accent, bg), contrast(p.accent2Light, bg)]));
  if (min >= AA) return null;
  return (
    <div role="status" className="-mt-2 flex items-center gap-2 rounded-lg border border-warning/50 bg-warning/10 px-3 py-1.5 text-xs">
      <TriangleAlert className="h-3.5 w-3.5 text-warning" />
      {t("settings.accent.lowContrast", { ratio: min.toFixed(1) })}
    </div>
  );
}

function FontInput({ id, value, placeholder, options, onChange, mono }: { id: string; value: string; placeholder: string; options: string[]; onChange: (v: string) => void; mono?: boolean }) {
  return (
    <>
      <input
        list={`${id}-list`}
        defaultValue={value}
        placeholder={placeholder}
        maxLength={64}
        aria-label={placeholder}
        // grava ao sair do campo: digitar letra a letra trocaria a fonte a cada tecla
        onBlur={(e) => {
          const v = e.target.value.trim().replace(/[^\p{L}\p{N} ._-]/gu, "");
          if (v !== value) onChange(v === placeholder ? "" : v);
        }}
        onKeyDown={(e) => e.key === "Enter" && (e.target as HTMLInputElement).blur()}
        className={cn("h-8 w-56 rounded-lg border border-line-strong bg-bg/60 px-3 text-ui text-fg placeholder:text-faint focus:border-accent-2 focus:outline-none", mono && "font-mono")}
      />
      <datalist id={`${id}-list`}>
        {options.map((o) => (
          <option key={o} value={o} />
        ))}
      </datalist>
    </>
  );
}

function Range({ label, min, max, step, value, unit = "", onChange }: { label: string; min: number; max: number; step: number; value: number; unit?: string; onChange: (v: number) => void }) {
  return (
    <div className="flex items-center gap-3">
      <input type="range" aria-label={label} min={min} max={max} step={step} value={value} onChange={(e) => onChange(Number(e.target.value))} className="w-40 accent-[var(--accent)]" />
      <span className="w-12 text-right font-mono text-xs text-muted">
        {step < 1 ? value.toFixed(2) : value}
        {unit}
      </span>
    </div>
  );
}
