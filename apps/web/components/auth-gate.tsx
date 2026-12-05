"use client";

import { useAuth } from "@clerk/react";
import { useRouter } from "next/navigation";
import { useEffect, type ReactNode } from "react";

import { useMe } from "@/hooks/use-auth";
import { IosSpinner } from "./ios-spinner";

type AuthGateProps = {
  children: ReactNode;
  mode: "app" | "onboarding";
};

function isOnboardingPath(path: string) {
  return path.startsWith("/setup");
}

export function AuthGate({ children, mode }: AuthGateProps) {
  const { isLoaded, isSignedIn } = useAuth({ treatPendingAsSignedOut: false });
  const router = useRouter();
  const signedIn = isLoaded && Boolean(isSignedIn);
  const me = useMe(signedIn);
  const resolved = signedIn && (me.isSuccess || me.isError);

  useEffect(() => {
    if (!isLoaded) {
      return;
    }
    if (!isSignedIn) {
      const timeout = window.setTimeout(() => {
        router.replace("/auth");
      }, 800);
      return () => window.clearTimeout(timeout);
    }
    if (me.isError && !me.data) {
      router.replace("/auth");
      return;
    }
    if (!me.data) {
      return;
    }
    const onboarding = isOnboardingPath(me.data.next_path);
    if (mode === "app" && onboarding) {
      router.replace(me.data.next_path);
      return;
    }
    if (mode === "onboarding" && !onboarding) {
      router.replace(me.data.next_path);
    }
  }, [isLoaded, isSignedIn, me.isError, me.data, mode, router]);

  if (!resolved || (me.isError && !me.data)) {
    return (
      <div className="flex h-dvh w-full items-center justify-center bg-primary">
        <IosSpinner size={22} className="text-subtle" />
      </div>
    );
  }

  return <>{children}</>;
}
