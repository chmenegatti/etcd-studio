import type { MessageKey } from "./i18n";

export type Env = "" | "dev" | "hml" | "qa" | "prod";
export const envs: Env[] = ["", "dev", "hml", "qa", "prod"];

export const envLabel: Record<Env, MessageKey> = {
  "": "env.none",
  dev: "env.dev",
  hml: "env.hml",
  qa: "env.qa",
  prod: "env.prod",
};

/** Cor do ambiente (tokens --env-*); sem ambiente usa o tom neutro. */
export function envColor(env: string): string {
  return env ? `var(--env-${env})` : "var(--text-faint)";
}
