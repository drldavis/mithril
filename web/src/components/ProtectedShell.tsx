interface ProtectedShellProps {
  readonly tenantName: string;
  readonly onSignOut: () => Promise<void>;
}

export function ProtectedShell({ tenantName, onSignOut }: ProtectedShellProps) {
  return (
    <main className="app-shell">
      <p className="eyebrow">Pineapple Attribution</p>
      <h1>{tenantName}</h1>
      <p>Your attribution workspace is ready.</p>
      <button type="button" onClick={() => void onSignOut()}>
        Sign out
      </button>
    </main>
  );
}
