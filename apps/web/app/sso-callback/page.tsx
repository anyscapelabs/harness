"use client";

import { HandleSSOCallback, useAuth } from "@clerk/react";
import { useQueryClient } from "@tanstack/react-query";
import { useRouter } from "next/navigation";

import { IosSpinner } from "@/components/ios-spinner";
import { apiRequest } from "@/lib/api";
import type { MeResponse } from "@/lib/auth-types";
import { getDeviceId, getDeviceName } from "@/lib/device";

export default function SsoCallbackPage() {
  const router = useRouter();
  const queryClient = useQueryClient();
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });

  const goToAuth = () => router.replace("/auth?oauth=1");

  return (
    <main className="flex min-h-screen items-center justify-center bg-primary">
      <HandleSSOCallback
        navigateToApp={async ({ session, decorateUrl }) => {
          try {
            let token: string | null = null;
            const sessionToken = await session?.getToken?.();
            if (typeof sessionToken === "string") {
              token = sessionToken;
            } else if (sessionToken != null && typeof sessionToken === "object" && "jwt" in sessionToken) {
              token = (sessionToken as { jwt?: string }).jwt ?? null;
            }
            if (!token) {
              token = await getToken({ skipCache: true });
            }
            if (!token) {
              goToAuth();
              return;
            }
            const params = new URLSearchParams({
              device_id: getDeviceId(),
              device_name: getDeviceName(),
              event: "login",
            });
            const me = await apiRequest<MeResponse>(`/v1/auth/me?${params.toString()}`, {
              token,
            });
            queryClient.setQueryData(["auth", "me", "session"], me);
            const destination = decorateUrl(me.next_path);
            if (destination.startsWith("http")) {
              window.location.href = destination;
              return;
            }
            router.replace(destination);
            return;
          } catch {
            goToAuth();
          }
        }}
        navigateToSignIn={goToAuth}
        navigateToSignUp={goToAuth}
      />
      <IosSpinner size={28} className="text-accent-blue" />
    </main>
  );
}
