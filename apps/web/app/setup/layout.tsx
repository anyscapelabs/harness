import type { Metadata } from "next";
import { AuthGate } from "@/components/auth-gate";

export const metadata: Metadata = {
  title: "Setup",
};

export default function SetupLayout({ children }: LayoutProps<"/setup">) {
  return <AuthGate mode="onboarding">{children}</AuthGate>;
}
