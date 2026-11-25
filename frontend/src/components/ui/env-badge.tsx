import { envColor, envLabel, type Env } from "@/lib/env";
import { useT } from "@/stores/settings";
import { cn } from "@/lib/utils";

/** Rótulo do ambiente: cor + texto (cor nunca é a única pista). */
export function EnvBadge({ env, className }: { env: string; className?: string }) {
  const t = useT();
  if (!env) return null;
  return (
    <span
      className={cn("inline-flex h-4.5 items-center rounded px-1.5 text-[10px] font-bold tracking-wider", className)}
      style={{ color: envColor(env), backgroundColor: `color-mix(in srgb, ${envColor(env)} 16%, transparent)`, border: `1px solid color-mix(in srgb, ${envColor(env)} 45%, transparent)` }}
    >
      {t(envLabel[env as Env])}
    </span>
  );
}
