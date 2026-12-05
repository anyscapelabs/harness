import type { ReactNode } from "react";

import { AuthGate } from "@/components/auth-gate";
import { Sidebar } from "@/components/sidebar";

export function AppShell({ children }: { children: ReactNode }) {
  return (
    <AuthGate mode="app">
      <div className="flex h-dvh overflow-hidden bg-tertiary">
        <Sidebar />
        <div className="flex min-h-0 flex-1 flex-col p-1">
          <div className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-2xl bg-primary">
            {children}
          </div>
        </div>
      </div>
    </AuthGate>
  );
}
