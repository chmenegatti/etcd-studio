export function Kbd({ children }: { children: string }) {
  return (
    <kbd className="rounded-md border border-line-strong bg-bg/60 px-1.5 py-0.5 font-mono text-[11px] text-muted">
      {children}
    </kbd>
  );
}
