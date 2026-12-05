import type { Metadata } from "next";

import { AppShell } from "@/components/app-shell";

export const metadata: Metadata = {
  title: "Plugin",
};

export default function PluginLayout({ children }: LayoutProps<"/plugin">) {
  return <AppShell>{children}</AppShell>;
}
