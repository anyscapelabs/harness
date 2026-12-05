import type { Metadata } from "next";

import { AppShell } from "@/components/app-shell";

export const metadata: Metadata = {
  title: "Chat",
};

export default function ChatLayout({ children }: LayoutProps<"/chat">) {
  return <AppShell>{children}</AppShell>;
}
