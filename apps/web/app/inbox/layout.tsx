import type { Metadata } from "next";

import { AppShell } from "@/components/app-shell";

export const metadata: Metadata = {
  title: "Inbox",
};

export const instant = false;

export default function InboxLayout({ children }: LayoutProps<"/inbox">) {
  return <AppShell>{children}</AppShell>;
}
