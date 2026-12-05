import type { Metadata } from "next";

import { AppShell } from "@/components/app-shell";

export const metadata: Metadata = {
  title: "Routines",
};

export default function RoutinesLayout({ children }: LayoutProps<"/routines">) {
  return <AppShell>{children}</AppShell>;
}
