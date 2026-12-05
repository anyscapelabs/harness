import type { Metadata } from "next";

export const metadata: Metadata = {
  title: "Auth",
};

export default function AuthLayout({ children }: LayoutProps<"/auth">) {
  return children;
}
