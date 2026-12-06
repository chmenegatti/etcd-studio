import { useEffect, useState } from "react";
import { BookText, MessageSquarePlus, Pencil, Save, Trash2, X } from "lucide-react";
import * as KeyDocsService from "@bindings/service/keydocsservice";
import type { KeyDoc } from "@bindings/store/models";
import { Button } from "@/components/ui/button";
import { Dialog } from "@/components/ui/dialog";
import { Field, Input, Textarea } from "@/components/ui/input";
import { errorCode, errorDetail, errorDetails, errorKey } from "@/lib/errors";
import type { MessageKey } from "@/lib/i18n";
import { relativeTime } from "@/lib/format";
import { displayOf } from "@/lib/keys";
import { cn } from "@/lib/utils";
import { useKeyDocs } from "@/stores/keydocs";
import { currentLocale, t as tr, useT } from "@/stores/settings";

const emptyDoc = (): KeyDoc => ({ description: "", owner: "", tags: [], comments: [], links: [], updatedAt: 0 });

/** Erro de documentação com o motivo traduzido. */
function docErrorText(err: unknown): string {
  const d = errorDetails(err);
  if (errorCode(err) === "invalid_argument" && d.reason?.startsWith("doc_")) return tr(`doc.err.${d.reason}` as MessageKey, d);
  return `${tr(errorKey(err))} — ${errorDetail(err)}`;
}

const splitTags = (s: string) => s.split(",").map((x) => x.trim()).filter(Boolean);
const splitLines = (s: string) => s.split("\n").map((x) => x.trim()).filter(Boolean);

/**
 * Documentação local de uma chave ou pasta: descrição, dono, tags e
 * comentários. Guardada no workspace, nunca no etcd.
 */
export function KeyDocPanel({ connId, keyId, compact }: { connId: string; keyId: string; compact?: boolean }) {
  const t = useT();
  const [doc, setDoc] = useState<KeyDoc | null>(null);
  const [editing, setEditing] = useState(false);
  const [desc, setDesc] = useState("");
  const [owner, setOwner] = useState("");
  const [tags, setTags] = useState("");
  const [links, setLinks] = useState("");
  const [comment, setComment] = useState("");
  const [err, setErr] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let live = true;
    setDoc(null);
    setEditing(false);
    setErr("");
    KeyDocsService.Get(connId, keyId)
      .then((d) => live && setDoc(d ?? emptyDoc()))
      .catch((e) => live && (setDoc(emptyDoc()), setErr(docErrorText(e))));
    return () => {
      live = false;
    };
  }, [connId, keyId]);

  const changed = (d: KeyDoc) => {
    setDoc(d);
    void useKeyDocs.getState().load(connId).catch(() => {});
  };
  const startEdit = () => {
    if (!doc) return;
    setDesc(doc.description);
    setOwner(doc.owner);
    setTags((doc.tags ?? []).join(", "));
    setLinks((doc.links ?? []).join("\n"));
    setEditing(true);
    setErr("");
  };
  const save = async () => {
    setBusy(true);
    setErr("");
    try {
      changed(await KeyDocsService.Save(connId, keyId, desc, owner, splitTags(tags), splitLines(links)));
      setEditing(false);
    } catch (e) {
      setErr(docErrorText(e));
    } finally {
      setBusy(false);
    }
  };
  const addComment = async () => {
    if (!comment.trim()) return;
    setBusy(true);
    setErr("");
    try {
      changed(await KeyDocsService.AddComment(connId, keyId, comment));
      setComment("");
    } catch (e) {
      setErr(docErrorText(e));
    } finally {
      setBusy(false);
    }
  };
  const removeComment = async (id: string) => {
    try {
      changed(await KeyDocsService.DeleteComment(connId, keyId, id));
    } catch (e) {
      setErr(docErrorText(e));
    }
  };

  if (!doc) return null;
  const empty = !doc.description && !doc.owner && !(doc.tags ?? []).length && !(doc.links ?? []).length;
  const locale = currentLocale();

  return (
    <div className={cn("flex flex-col gap-3", !compact && "rounded-xl border border-line bg-panel/60 p-3")} data-keydoc>
      <div className="flex items-center gap-2">
        <BookText className="h-4 w-4 text-accent" />
        <h3 className="flex-1 text-xs font-semibold text-muted">{t("doc.title")}</h3>
        <span className="text-2xs text-faint">{t("doc.localOnly")}</span>
        {!editing && (
          <Button size="sm" variant="ghost" onClick={startEdit} data-keydoc-edit>
            <Pencil className="h-3.5 w-3.5" />
            {empty ? t("doc.add") : t("doc.edit")}
          </Button>
        )}
      </div>

      {editing ? (
        <form
          className="flex flex-col gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            void save();
          }}
        >
          <Field label={t("doc.description")} htmlFor={`kd-desc-${keyId}`}>
            <Textarea id={`kd-desc-${keyId}`} rows={4} value={desc} onChange={(e) => setDesc(e.target.value)} className="font-sans text-ui" autoFocus data-keydoc-description />
          </Field>
          <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
            <Field label={t("doc.owner")} htmlFor={`kd-owner-${keyId}`}>
              <Input id={`kd-owner-${keyId}`} value={owner} onChange={(e) => setOwner(e.target.value)} maxLength={200} data-keydoc-owner />
            </Field>
            <Field label={t("doc.tags")} htmlFor={`kd-tags-${keyId}`} hint={t("doc.tagsHint")}>
              <Input id={`kd-tags-${keyId}`} value={tags} onChange={(e) => setTags(e.target.value)} data-keydoc-tags />
            </Field>
          </div>
          <Field label={t("doc.links")} htmlFor={`kd-links-${keyId}`} hint={t("doc.linksHint")}>
            <Textarea id={`kd-links-${keyId}`} rows={3} value={links} onChange={(e) => setLinks(e.target.value)} className="font-mono text-xs" placeholder="/services/banco/url" data-keydoc-links />
          </Field>
          <div className="flex items-center justify-end gap-2">
            <Button type="button" variant="ghost" onClick={() => setEditing(false)}>
              <X className="h-3.5 w-3.5" />
              {t("common.cancel")}
            </Button>
            <Button type="submit" disabled={busy} data-keydoc-save>
              <Save className="h-3.5 w-3.5" />
              {t("common.save")}
            </Button>
          </div>
        </form>
      ) : empty ? (
        <p className="text-xs text-faint">{t("doc.empty")}</p>
      ) : (
        <div className="flex flex-col gap-1.5">
          {doc.description && <p className="text-ui whitespace-pre-wrap text-fg select-text">{doc.description}</p>}
          <div className="flex flex-wrap items-center gap-1.5 text-xs">
            {doc.owner && (
              <span className="text-muted">
                {t("doc.owner")}: <span className="text-fg">{doc.owner}</span>
              </span>
            )}
            {(doc.tags ?? []).map((tag) => (
              <span key={tag} className="rounded-full bg-accent/15 px-2 py-0.5 text-2xs text-accent">
                {tag}
              </span>
            ))}
          </div>
          {(doc.links ?? []).length > 0 && (
            <div className="flex flex-wrap items-center gap-1.5 text-xs" data-keydoc-linklist>
              <span className="text-muted">{t("doc.dependsOn")}:</span>
              {(doc.links ?? []).map((l) => (
                <span key={l} className="rounded-md bg-surface-hover px-1.5 py-0.5 font-mono text-2xs text-fg">
                  {l}
                </span>
              ))}
            </div>
          )}
        </div>
      )}

      <div className="flex flex-col gap-2 border-t border-line pt-2">
        <span className="text-2xs font-semibold tracking-wide text-faint uppercase">{t("doc.comments", { n: (doc.comments ?? []).length })}</span>
        {(doc.comments ?? []).map((c) => (
          <div key={c.id} className="group flex gap-2 text-xs" data-keydoc-comment>
            <p className="min-w-0 flex-1 whitespace-pre-wrap text-fg select-text">{c.text}</p>
            <span className="shrink-0 text-2xs text-faint" title={new Date(c.at).toLocaleString(locale)}>
              {relativeTime(c.at, locale)}
            </span>
            <button type="button" className="shrink-0 text-faint opacity-0 group-hover:opacity-100 hover:text-danger focus:opacity-100" aria-label={t("doc.deleteComment")} title={t("doc.deleteComment")} onClick={() => void removeComment(c.id)}>
              <Trash2 className="h-3.5 w-3.5" />
            </button>
          </div>
        ))}
        <form
          className="flex gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            void addComment();
          }}
        >
          <Input value={comment} onChange={(e) => setComment(e.target.value)} placeholder={t("doc.commentPlaceholder")} aria-label={t("doc.commentPlaceholder")} maxLength={5000} data-keydoc-comment-input />
          <Button type="submit" size="sm" variant="ghost" disabled={busy || !comment.trim()}>
            <MessageSquarePlus className="h-3.5 w-3.5" />
            {t("doc.addComment")}
          </Button>
        </form>
      </div>
      {err && <p className="text-xs text-danger" role="alert">{err}</p>}
    </div>
  );
}

/** Diálogo de documentação de uma pasta (pedido pelo menu da árvore). */
export function KeyDocDialog() {
  const t = useT();
  const target = useKeyDocs((s) => s.dialog);
  if (!target) return null;
  return (
    <Dialog
      open
      onOpenChange={(o) => !o && useKeyDocs.getState().openDialog(null)}
      title={t("doc.dialogTitle", { key: displayOf(target.keyId) })}
      closeLabel={t("common.close")}
      className="w-[min(640px,92vw)]"
    >
      <KeyDocPanel connId={target.connId} keyId={target.keyId} compact />
    </Dialog>
  );
}
