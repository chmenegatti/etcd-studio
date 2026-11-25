import { useEffect, useRef, useState, type ReactNode } from "react";
import { Dialogs } from "@wailsio/runtime";
import type { CancellablePromise } from "@wailsio/runtime";
import { Box, CheckCircle2, FolderOpen, KeyRound, Loader2, Lock, PlugZap, ShieldAlert, XCircle } from "lucide-react";
import * as ConnectionService from "@bindings/service/connectionservice";
import type { Connection, Environment, Kind, SSHAuth } from "@bindings/domain/models";
import type { HostEntry } from "@bindings/sshtunnel/models";
import type { ClusterInfo } from "@bindings/etcd/models";
import type { Container } from "@bindings/discovery/models";
import { Dialog } from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Field, Input, Textarea } from "@/components/ui/input";
import { Segmented } from "@/components/ui/segmented";
import { Switch } from "@/components/ui/switch";
import { envLabel, envs, type Env } from "@/lib/env";
import { errorCode, errorDetail, errorDetails, errorField, errorKey } from "@/lib/errors";
import { cn } from "@/lib/utils";
import { useConnections } from "@/stores/connections";
import { useDialogs } from "@/stores/dialogs";
import { useT } from "@/stores/settings";

type Section = "general" | "security" | "auth" | "ssh" | "advanced";
type KeyMode = "file" | "vault";

function blank(): Connection {
  return {
    id: "", name: "", kind: "local" as Kind, environment: "" as Environment, group: "", favorite: false, readOnly: false,
    endpoints: ["localhost:2379"],
    tls: { enabled: false, caPath: "", certPath: "", keyPath: "", keyStored: false, serverName: "" },
    ssh: { enabled: false, host: "", port: 22, user: "", auth: "agent" as SSHAuth, keyPath: "", keyStored: false, hasPassword: false, hasPassphrase: false, jumpHosts: [] },
    username: "", hasPassword: false, dialTimeoutSec: 5, requestTimeoutSec: 10, keepAliveTimeSec: 30,
    keepAliveTimeoutSec: 10, separator: "/", order: 0, createdAt: 0, lastUsedAt: 0,
  };
}

/** Cadastro e edição de conexão. */
export function ConnectionEditor() {
  const editor = useDialogs((s) => s.editor);
  const close = useDialogs((s) => s.closeEditor);
  if (!editor) return null;
  return <EditorForm key={editor.connection?.id ?? "new"} initial={editor.connection} onClose={close} />;
}

function EditorForm({ initial, onClose }: { initial: Connection | null; onClose: () => void }) {
  const t = useT();
  const save = useConnections((s) => s.save);
  const groups = useConnections((s) => s.groups);
  const secretsAvailable = useConnections((s) => s.secretsAvailable);
  const isNew = !initial?.id;
  const [c, setC] = useState<Connection>(() => (initial ? structuredClone(initial) : blank()));
  const [section, setSection] = useState<Section>("general");
  const [password, setPassword] = useState("");
  const [clearPassword, setClearPassword] = useState(false);
  const [keyMode, setKeyMode] = useState<KeyMode>(initial?.tls.keyStored ? "vault" : "file");
  const [importKeyPath, setImportKeyPath] = useState("");
  const [sshPassword, setSshPassword] = useState("");
  const [sshPassphrase, setSshPassphrase] = useState("");
  const [clearSshPassword, setClearSshPassword] = useState(false);
  const [clearSshPassphrase, setClearSshPassphrase] = useState(false);
  const [sshKeyMode, setSshKeyMode] = useState<KeyMode>(initial?.ssh.keyStored ? "vault" : "file");
  const [importSshKeyPath, setImportSshKeyPath] = useState("");
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<{ field?: string; message: string; detail: string } | null>(null);
  const [test, setTest] = useState<{ state: "idle" | "running" | "ok" | "fail"; info?: ClusterInfo; message?: string; detail?: string }>({ state: "idle" });
  const testCall = useRef<CancellablePromise<ClusterInfo> | null>(null);

  useEffect(() => () => void testCall.current?.cancel(), []);

  const set = <K extends keyof Connection>(k: K, v: Connection[K]) => setC((p) => ({ ...p, [k]: v }));
  const setTLS = <K extends keyof Connection["tls"]>(k: K, v: Connection["tls"][K]) => setC((p) => ({ ...p, tls: { ...p.tls, [k]: v } }));
  const setSSH = <K extends keyof Connection["ssh"]>(k: K, v: Connection["ssh"][K]) => setC((p) => ({ ...p, ssh: { ...p.ssh, [k]: v } }));
  const askHostKey = useDialogs((s) => s.askHostKey);

  const setEnv = (env: Env) =>
    setC((p) => ({ ...p, environment: env as Environment, readOnly: env === "prod" && p.environment !== "prod" ? true : p.readOnly }));

  const secrets = () => ({
    password: password ? password : null,
    clearPassword,
    importKeyPath: c.tls.enabled && keyMode === "vault" ? importKeyPath : "",
    sshPassword: sshPassword ? sshPassword : null,
    clearSshPassword,
    sshPassphrase: sshPassphrase ? sshPassphrase : null,
    clearSshPassphrase,
    importSshKeyPath: c.ssh.enabled && c.ssh.auth === "key" && sshKeyMode === "vault" ? importSshKeyPath : "",
  });

  const payload = (): Connection => {
    const tls = { ...c.tls };
    if (keyMode === "vault") tls.keyPath = "";
    if (keyMode === "file") tls.keyStored = false;
    const ssh = { ...c.ssh, jumpHosts: (c.ssh.jumpHosts ?? []).map((j) => j.trim()).filter(Boolean) };
    if (sshKeyMode === "vault") ssh.keyPath = "";
    if (sshKeyMode === "file") ssh.keyStored = false;
    return { ...c, tls, ssh, endpoints: (c.endpoints ?? []).map((e) => e.trim()).filter(Boolean) };
  };

  const runTest = async () => {
    setTest({ state: "running" });
    const call = ConnectionService.Test(payload(), secrets());
    testCall.current = call;
    try {
      const info = await call;
      setTest({ state: "ok", info });
    } catch (err) {
      if (errorCode(err) === "ssh_host_unknown") {
        const d = errorDetails(err);
        setTest({ state: "idle" });
        askHostKey({ host: d.host, keyType: d.keyType, fingerprint: d.fingerprint, key: d.key, onTrusted: () => void runTest() });
        return;
      }
      setTest({ state: "fail", message: t(errorKey(err)), detail: errorDetail(err) });
    } finally {
      testCall.current = null;
    }
  };

  const submit = async () => {
    setSaving(true);
    setError(null);
    try {
      await save(payload(), secrets());
      onClose();
    } catch (err) {
      const field = errorField(err);
      setError({ field, message: t(errorKey(err)), detail: errorDetail(err) });
      if (field === "tls") setSection("security");
      else if (field === "ssh") setSection("ssh");
      else if (field && ["timeout", "separator"].includes(field)) setSection("advanced");
      else if (field) setSection("general");
    } finally {
      setSaving(false);
    }
  };

  const pickFile = async (title: string, apply: (p: string) => void) => {
    try {
      const path = (await Dialogs.OpenFile({ Title: title, CanChooseFiles: true })) as string;
      if (path) apply(path);
    } catch {
      /* diálogo cancelado */
    }
  };

  const fieldErr = (f: string) => (error?.field === f ? error.detail : undefined);

  return (
    <Dialog
      open
      onOpenChange={(o) => !o && onClose()}
      title={isNew ? t("editor.titleNew") : t("editor.titleEdit", { name: initial!.name })}
      closeLabel={t("common.close")}
      className="w-[min(760px,94vw)]"
      footer={
        <>
          {test.state === "running" ? (
            <Button onClick={() => testCall.current?.cancel()}>
              <Loader2 className="h-4 w-4 animate-spin" />
              {t("editor.cancelTest")}
            </Button>
          ) : (
            <Button onClick={runTest}>
              <PlugZap className="h-4 w-4" />
              {t("editor.test")}
            </Button>
          )}
          <div className="flex-1" />
          <Button variant="ghost" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button variant="selected" onClick={submit} disabled={saving}>
            {saving && <Loader2 className="h-4 w-4 animate-spin" />}
            {t("common.save")}
          </Button>
        </>
      }
    >
      <div className="mb-4">
        <Segmented<Section>
          label={t("editor.sections")}
          value={section}
          onChange={setSection}
          options={(["general", "security", "auth", "ssh", "advanced"] as const).map((v) => ({ value: v, label: t(`editor.section.${v}`) }))}
        />
      </div>

      {error && !error.field && (
        <Banner tone="danger" icon={<XCircle className="h-4 w-4" />} title={error.message} detail={error.detail} />
      )}

      {section === "general" && (
        <div className="grid grid-cols-2 gap-4">
          <Field label={t("editor.name")} htmlFor="c-name" error={fieldErr("name")} className="col-span-2">
            <Input id="c-name" autoFocus value={c.name} onChange={(e) => set("name", e.target.value)} placeholder={t("editor.namePlaceholder")} aria-invalid={!!fieldErr("name")} />
          </Field>
          <Field label={t("editor.environment")} error={fieldErr("environment")} className="col-span-2">
            <div className="flex flex-wrap items-center gap-3">
              <Segmented<Env> label={t("editor.environment")} value={c.environment as Env} onChange={setEnv} options={envs.map((e) => ({ value: e, label: t(envLabel[e]) }))} />
              {c.environment === "prod" && <span className="text-xs text-danger">{t("editor.prodHint")}</span>}
            </div>
          </Field>
          <Field label={t("editor.kind")} className="col-span-2">
            <Segmented<"local" | "remote" | "container">
              label={t("editor.kind")}
              value={c.kind as "local" | "remote" | "container"}
              onChange={(k) => set("kind", k as Kind)}
              options={(["local", "remote", "container"] as const).map((k) => ({ value: k, label: t(`editor.kind.${k}`) }))}
            />
          </Field>
          {c.kind === "container" && <ContainerPicker onPick={(ct) => setC((p) => ({ ...p, endpoints: ct.endpoints ?? [], name: p.name || ct.name }))} />}
          <Field label={t("editor.endpoints")} htmlFor="c-eps" hint={t("editor.endpointsHint")} error={fieldErr("endpoints")} className="col-span-2">
            <Textarea id="c-eps" rows={3} value={(c.endpoints ?? []).join("\n")} onChange={(e) => set("endpoints", e.target.value.split("\n"))} placeholder={c.kind === "remote" ? "etcd-1.empresa.internal:2379" : "localhost:2379"} aria-invalid={!!fieldErr("endpoints")} />
          </Field>
          <Field label={t("editor.group")} htmlFor="c-group" hint={t("editor.groupHint")}>
            <Input id="c-group" value={c.group} onChange={(e) => set("group", e.target.value)} list="c-groups" />
            <datalist id="c-groups">
              {groups.map((g) => (
                <option key={g} value={g} />
              ))}
            </datalist>
          </Field>
          <div className="flex flex-col gap-3 pt-5">
            <ToggleRow label={t("editor.readOnly")} hint={t("editor.readOnlyHint")} checked={c.readOnly} onChange={(v) => set("readOnly", v)} />
            <ToggleRow label={t("editor.favorite")} checked={c.favorite} onChange={(v) => set("favorite", v)} />
          </div>
        </div>
      )}

      {section === "security" && (
        <div className="flex flex-col gap-4">
          <ToggleRow label={t("editor.tls")} hint={t("editor.tlsHint")} checked={c.tls.enabled} onChange={(v) => setTLS("enabled", v)} />
          {error?.field === "tls" && <p className="text-xs text-danger">{error.detail}</p>}
          {c.tls.enabled && (
            <>
              <PathField id="c-ca" label={t("editor.ca")} hint={t("editor.caHint")} value={c.tls.caPath} onChange={(v) => setTLS("caPath", v)} onPick={() => pickFile(t("editor.ca"), (p) => setTLS("caPath", p))} pickLabel={t("common.choose")} />
              <PathField id="c-cert" label={t("editor.cert")} value={c.tls.certPath} onChange={(v) => setTLS("certPath", v)} onPick={() => pickFile(t("editor.cert"), (p) => setTLS("certPath", p))} pickLabel={t("common.choose")} />
              <Field label={t("editor.key")}>
                <Segmented<KeyMode>
                  label={t("editor.key")}
                  value={keyMode}
                  onChange={setKeyMode}
                  options={[
                    { value: "file", label: t("editor.keyFile") },
                    { value: "vault", label: t("editor.keyVault") },
                  ]}
                />
              </Field>
              {keyMode === "file" ? (
                <PathField id="c-key" label={t("editor.keyPath")} hint={t("editor.keyFileHint")} value={c.tls.keyPath} onChange={(v) => setTLS("keyPath", v)} onPick={() => pickFile(t("editor.key"), (p) => setTLS("keyPath", p))} pickLabel={t("common.choose")} />
              ) : !secretsAvailable ? (
                <Banner tone="warning" icon={<ShieldAlert className="h-4 w-4" />} title={t("editor.vaultUnavailable")} />
              ) : (
                <>
                  {initial?.tls.keyStored && !importKeyPath && (
                    <Banner tone="ok" icon={<KeyRound className="h-4 w-4" />} title={t("editor.keyStored")} />
                  )}
                  <PathField id="c-import" label={initial?.tls.keyStored ? t("editor.keyReplace") : t("editor.keyImport")} hint={t("editor.keyVaultHint")} value={importKeyPath} onChange={setImportKeyPath} onPick={() => pickFile(t("editor.key"), setImportKeyPath)} pickLabel={t("common.choose")} />
                </>
              )}
              <Field label={t("editor.serverName")} htmlFor="c-sn" hint={t("editor.serverNameHint")}>
                <Input id="c-sn" value={c.tls.serverName} onChange={(e) => setTLS("serverName", e.target.value)} />
              </Field>
            </>
          )}
        </div>
      )}

      {section === "auth" && (
        <div className="grid grid-cols-2 gap-4">
          <Field label={t("editor.username")} htmlFor="c-user" hint={t("editor.usernameHint")}>
            <Input id="c-user" value={c.username} onChange={(e) => set("username", e.target.value)} autoComplete="off" />
          </Field>
          <Field label={t("editor.password")} htmlFor="c-pass" hint={c.hasPassword && !clearPassword ? t("editor.passwordKept") : undefined}>
            <Input id="c-pass" type="password" value={password} onChange={(e) => { setPassword(e.target.value); setClearPassword(false); }} placeholder={c.hasPassword && !clearPassword ? "••••••••" : ""} autoComplete="new-password" disabled={!c.username} />
          </Field>
          {c.hasPassword && (
            <div className="col-span-2">
              <Button size="sm" variant="ghost" onClick={() => { setClearPassword(true); setPassword(""); }} disabled={clearPassword}>
                <Lock className="h-3.5 w-3.5" />
                {clearPassword ? t("editor.passwordWillClear") : t("editor.passwordClear")}
              </Button>
            </div>
          )}
          <div className="col-span-2">
            {secretsAvailable ? (
              <Banner tone="ok" icon={<KeyRound className="h-4 w-4" />} title={t("editor.passwordSecure")} />
            ) : (
              <Banner tone="warning" icon={<ShieldAlert className="h-4 w-4" />} title={t("editor.passwordSessionWarn")} />
            )}
          </div>
        </div>
      )}

      {section === "ssh" && (
        <SSHSection
          c={c}
          setSSH={setSSH}
          secretsAvailable={secretsAvailable}
          error={error?.field === "ssh" ? error.detail : undefined}
          password={sshPassword}
          setPassword={(v) => { setSshPassword(v); setClearSshPassword(false); }}
          clearPassword={clearSshPassword}
          onClearPassword={() => { setClearSshPassword(true); setSshPassword(""); }}
          passphrase={sshPassphrase}
          setPassphrase={(v) => { setSshPassphrase(v); setClearSshPassphrase(false); }}
          clearPassphrase={clearSshPassphrase}
          onClearPassphrase={() => { setClearSshPassphrase(true); setSshPassphrase(""); }}
          keyMode={sshKeyMode}
          setKeyMode={setSshKeyMode}
          importKeyPath={importSshKeyPath}
          setImportKeyPath={setImportSshKeyPath}
          initialKeyStored={!!initial?.ssh.keyStored}
          pickFile={pickFile}
          applyHost={(h) =>
            setC((p) => ({
              ...p,
              ssh: { ...p.ssh, enabled: true, host: h.hostName, port: h.port, user: h.user || p.ssh.user, jumpHosts: h.proxyJump ?? [],
                ...(h.identityFile ? { auth: "key" as SSHAuth, keyPath: h.identityFile } : {}) },
            }))
          }
        />
      )}

      {section === "advanced" && (
        <div className="grid grid-cols-2 gap-4">
          <NumberField id="c-dt" label={t("editor.dialTimeout")} value={c.dialTimeoutSec} onChange={(v) => set("dialTimeoutSec", v)} error={fieldErr("timeout")} />
          <NumberField id="c-rt" label={t("editor.requestTimeout")} value={c.requestTimeoutSec} onChange={(v) => set("requestTimeoutSec", v)} />
          <NumberField id="c-ka" label={t("editor.keepAliveTime")} value={c.keepAliveTimeSec} onChange={(v) => set("keepAliveTimeSec", v)} />
          <NumberField id="c-kt" label={t("editor.keepAliveTimeout")} value={c.keepAliveTimeoutSec} onChange={(v) => set("keepAliveTimeoutSec", v)} />
          <Field label={t("editor.separator")} htmlFor="c-sep" hint={t("editor.separatorHint")} error={fieldErr("separator")}>
            <Input id="c-sep" value={c.separator} maxLength={1} onChange={(e) => set("separator", e.target.value)} className="w-16 text-center font-mono" />
          </Field>
        </div>
      )}

      {test.state !== "idle" && <TestResult test={test} />}
    </Dialog>
  );
}

interface SSHProps {
  c: Connection;
  setSSH: <K extends keyof Connection["ssh"]>(k: K, v: Connection["ssh"][K]) => void;
  secretsAvailable: boolean;
  error?: string;
  password: string;
  setPassword: (v: string) => void;
  clearPassword: boolean;
  onClearPassword: () => void;
  passphrase: string;
  setPassphrase: (v: string) => void;
  clearPassphrase: boolean;
  onClearPassphrase: () => void;
  keyMode: KeyMode;
  setKeyMode: (m: KeyMode) => void;
  importKeyPath: string;
  setImportKeyPath: (v: string) => void;
  initialKeyStored: boolean;
  pickFile: (title: string, apply: (p: string) => void) => void;
  applyHost: (h: HostEntry) => void;
}

function SSHSection(p: SSHProps) {
  const t = useT();
  const ssh = p.c.ssh;
  const [hosts, setHosts] = useState<HostEntry[] | null>(null);
  const loadHosts = async () => {
    try {
      setHosts((await ConnectionService.SSHConfigHosts()) ?? []);
    } catch {
      setHosts([]);
    }
  };
  return (
    <div className="flex flex-col gap-4">
      <ToggleRow label={t("ssh.enable")} hint={t("ssh.enableHint")} checked={ssh.enabled} onChange={(v) => p.setSSH("enabled", v)} />
      {p.error && <p className="text-xs text-danger">{p.error}</p>}
      {ssh.enabled && (
        <>
          <div className="flex items-center gap-2 rounded-xl border border-line bg-surface/50 p-3">
            <span className="flex-1 text-xs text-muted">{t("ssh.configHint")}</span>
            {hosts === null ? (
              <Button size="sm" onClick={loadHosts}>{t("ssh.fromConfig")}</Button>
            ) : hosts.length === 0 ? (
              <span className="text-xs text-faint">{t("ssh.configEmpty")}</span>
            ) : (
              <div className="flex max-w-md flex-wrap justify-end gap-1">
                {hosts.map((h) => (
                  <Button key={h.alias} size="sm" variant="ghost" onClick={() => p.applyHost(h)} title={`${h.user ? h.user + "@" : ""}${h.hostName}:${h.port}`}>
                    {h.alias}
                  </Button>
                ))}
              </div>
            )}
          </div>
          <div className="grid grid-cols-[1fr_100px_1fr] gap-4">
            <Field label={t("ssh.host")} htmlFor="s-host">
              <Input id="s-host" value={ssh.host} onChange={(e) => p.setSSH("host", e.target.value)} placeholder="bastion.empresa.com" />
            </Field>
            <Field label={t("ssh.port")} htmlFor="s-port">
              <Input id="s-port" type="number" min={1} max={65535} value={ssh.port} onChange={(e) => p.setSSH("port", Number(e.target.value) || 0)} />
            </Field>
            <Field label={t("ssh.user")} htmlFor="s-user">
              <Input id="s-user" value={ssh.user} onChange={(e) => p.setSSH("user", e.target.value)} autoComplete="off" />
            </Field>
          </div>
          <Field label={t("ssh.auth")}>
            <Segmented<"agent" | "key" | "password">
              label={t("ssh.auth")}
              value={ssh.auth as "agent" | "key" | "password"}
              onChange={(a) => p.setSSH("auth", a as SSHAuth)}
              options={(["agent", "key", "password"] as const).map((a) => ({ value: a, label: t(`ssh.auth.${a}`) }))}
            />
          </Field>
          {ssh.auth === "agent" && <p className="text-xs text-muted">{t("ssh.agentHint")}</p>}
          {ssh.auth === "password" && (
            <Field label={t("ssh.password")} htmlFor="s-pass" hint={ssh.hasPassword && !p.clearPassword ? t("editor.passwordKept") : undefined}>
              <div className="flex gap-2">
                <Input id="s-pass" type="password" value={p.password} onChange={(e) => p.setPassword(e.target.value)} placeholder={ssh.hasPassword && !p.clearPassword ? "••••••••" : ""} autoComplete="new-password" />
                {ssh.hasPassword && (
                  <Button size="sm" variant="ghost" onClick={p.onClearPassword} disabled={p.clearPassword}>
                    {p.clearPassword ? t("editor.passwordWillClear") : t("editor.passwordClear")}
                  </Button>
                )}
              </div>
            </Field>
          )}
          {ssh.auth === "key" && (
            <>
              <Segmented<KeyMode> label={t("ssh.key")} value={p.keyMode} onChange={p.setKeyMode} options={[{ value: "file", label: t("editor.keyFile") }, { value: "vault", label: t("editor.keyVault") }]} />
              {p.keyMode === "file" ? (
                <PathField id="s-key" label={t("ssh.key")} hint={t("editor.keyFileHint")} value={ssh.keyPath} onChange={(v) => p.setSSH("keyPath", v)} onPick={() => p.pickFile(t("ssh.key"), (f) => p.setSSH("keyPath", f))} pickLabel={t("common.choose")} />
              ) : !p.secretsAvailable ? (
                <Banner tone="warning" icon={<ShieldAlert className="h-4 w-4" />} title={t("editor.vaultUnavailable")} />
              ) : (
                <>
                  {p.initialKeyStored && !p.importKeyPath && <Banner tone="ok" icon={<KeyRound className="h-4 w-4" />} title={t("ssh.keyStored")} />}
                  <PathField id="s-import" label={p.initialKeyStored ? t("editor.keyReplace") : t("editor.keyImport")} hint={t("editor.keyVaultHint")} value={p.importKeyPath} onChange={p.setImportKeyPath} onPick={() => p.pickFile(t("ssh.key"), p.setImportKeyPath)} pickLabel={t("common.choose")} />
                </>
              )}
              <Field label={t("ssh.passphrase")} htmlFor="s-phrase" hint={ssh.hasPassphrase && !p.clearPassphrase ? t("editor.passwordKept") : t("ssh.passphraseHint")}>
                <div className="flex gap-2">
                  <Input id="s-phrase" type="password" value={p.passphrase} onChange={(e) => p.setPassphrase(e.target.value)} placeholder={ssh.hasPassphrase && !p.clearPassphrase ? "••••••••" : ""} autoComplete="new-password" />
                  {ssh.hasPassphrase && (
                    <Button size="sm" variant="ghost" onClick={p.onClearPassphrase} disabled={p.clearPassphrase}>
                      {p.clearPassphrase ? t("editor.passwordWillClear") : t("ssh.passphraseClear")}
                    </Button>
                  )}
                </div>
              </Field>
            </>
          )}
          <Field label={t("ssh.jumps")} htmlFor="s-jumps" hint={t("ssh.jumpsHint")}>
            <Textarea id="s-jumps" rows={2} value={(ssh.jumpHosts ?? []).join("\n")} onChange={(e) => p.setSSH("jumpHosts", e.target.value.split("\n"))} placeholder="ops@jump.empresa.com:22" />
          </Field>
          <Banner tone="info" icon={<ShieldAlert className="h-4 w-4" />} title={t("ssh.endpointsNote")} />
        </>
      )}
    </div>
  );
}

function TestResult({ test }: { test: { state: string; info?: ClusterInfo; message?: string; detail?: string } }) {
  const t = useT();
  if (test.state === "running")
    return <Banner tone="info" icon={<Loader2 className="h-4 w-4 animate-spin" />} title={t("editor.testing")} className="mt-4" />;
  if (test.state === "fail")
    return <Banner tone="danger" icon={<XCircle className="h-4 w-4" />} title={t("editor.testFail", { reason: test.message ?? "" })} detail={test.detail} className="mt-4" />;
  const info = test.info!;
  return (
    <Banner tone="ok" icon={<CheckCircle2 className="h-4 w-4" />} title={t("editor.testOk", { version: info.version, members: info.members?.length ?? 0 })} className="mt-4">
      <ul className="mt-2 flex flex-col gap-1 font-mono text-xs">
        {(info.endpoints ?? []).map((e) => (
          <li key={e.endpoint} className="flex items-center gap-2">
            {e.ok ? <CheckCircle2 className="h-3.5 w-3.5 text-success" /> : <XCircle className="h-3.5 w-3.5 text-danger" />}
            <span>{e.endpoint}</span>
            <span className="text-faint">{e.ok ? `${e.latencyMs} ms` : t(errorKey({ cause: { code: e.errorCode } }))}</span>
          </li>
        ))}
      </ul>
    </Banner>
  );
}

function ContainerPicker({ onPick }: { onPick: (c: Container) => void }) {
  const t = useT();
  const [state, setState] = useState<{ loading: boolean; list?: Container[]; error?: string }>({ loading: false });
  const find = async () => {
    setState({ loading: true });
    try {
      setState({ loading: false, list: (await ConnectionService.DiscoverContainers()) ?? [] });
    } catch (err) {
      setState({ loading: false, error: errorDetail(err) });
    }
  };
  return (
    <div className="col-span-2 rounded-xl border border-line bg-surface/50 p-3">
      <div className="flex items-center gap-2">
        <Box className="h-4 w-4 text-accent" />
        <span className="flex-1 text-xs text-muted">{t("editor.discoverHint")}</span>
        <Button size="sm" onClick={find} disabled={state.loading}>
          {state.loading && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
          {t("editor.discover")}
        </Button>
      </div>
      {state.error && <p className="mt-2 text-xs text-warning">{state.error}</p>}
      {state.list && state.list.length === 0 && <p className="mt-2 text-xs text-muted">{t("editor.discoverNone")}</p>}
      {state.list && state.list.length > 0 && (
        <ul className="mt-2 flex flex-col gap-1">
          {state.list.map((ct) => (
            <li key={ct.id} className="flex items-center gap-2 rounded-lg px-2 py-1 hover:bg-surface-hover">
              <span className="font-medium">{ct.name}</span>
              <span className="truncate text-xs text-faint">{ct.image}</span>
              <span className="flex-1" />
              {ct.endpoints?.length ? (
                <Button size="sm" variant="ghost" onClick={() => onPick(ct)}>
                  {ct.endpoints.join(", ")}
                </Button>
              ) : (
                <span className="text-xs text-warning">{t("editor.discoverNoPort")}</span>
              )}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function ToggleRow({ label, hint, checked, onChange }: { label: string; hint?: string; checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <div className="flex items-center justify-between gap-4">
      <div>
        <div className="font-medium">{label}</div>
        {hint && <div className="text-xs text-muted">{hint}</div>}
      </div>
      <Switch label={label} checked={checked} onCheckedChange={onChange} />
    </div>
  );
}

function PathField(p: { id: string; label: string; hint?: string; value: string; onChange: (v: string) => void; onPick: () => void; pickLabel: string }) {
  return (
    <Field label={p.label} htmlFor={p.id} hint={p.hint}>
      <div className="flex gap-2">
        <Input id={p.id} value={p.value} onChange={(e) => p.onChange(e.target.value)} className="font-mono text-xs" />
        <Button onClick={p.onPick}>
          <FolderOpen className="h-4 w-4" />
          {p.pickLabel}
        </Button>
      </div>
    </Field>
  );
}

function NumberField({ id, label, value, onChange, error }: { id: string; label: string; value: number; onChange: (v: number) => void; error?: string }) {
  return (
    <Field label={label} htmlFor={id} error={error}>
      <Input id={id} type="number" min={1} value={value} onChange={(e) => onChange(Number(e.target.value) || 0)} className="w-28" />
    </Field>
  );
}

export function Banner({ tone, icon, title, detail, children, className }: { tone: "ok" | "danger" | "warning" | "info"; icon: ReactNode; title: string; detail?: string; children?: ReactNode; className?: string }) {
  const tones = {
    ok: "border-success/40 bg-success/10 text-success",
    danger: "border-danger/40 bg-danger/10 text-danger",
    warning: "border-warning/40 bg-warning/10 text-warning",
    info: "border-accent-2/40 bg-accent-2/10 text-accent-2-light",
  };
  return (
    <div className={cn("rounded-xl border px-3 py-2.5", tones[tone], className)}>
      <div className="flex items-start gap-2">
        <span className="mt-0.5">{icon}</span>
        <div className="min-w-0 flex-1">
          <p className="text-[13px] font-medium">{title}</p>
          {detail && <p className="mt-0.5 font-mono text-xs break-all text-muted select-text">{detail}</p>}
          {children && <div className="text-fg">{children}</div>}
        </div>
      </div>
    </div>
  );
}
