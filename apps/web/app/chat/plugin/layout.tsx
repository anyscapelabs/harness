import type { Metadata } from "next";

export const metadata: Metadata = {
  title: "Plugin",
};

export default function PluginLayout({ children }: LayoutProps<"/chat/plugin">) {
  return children;
}
