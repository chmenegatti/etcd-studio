export function Kbd({ children }: { children: string }) {
  return (
    <kbd className="rounded-md border border-line-strong bg-bg/60 px-1.5 py-0.5 font-mono text-2xs text-muted">
      {children}
    </kbd>
  );
}
