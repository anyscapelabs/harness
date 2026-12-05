"use client";

import { useAuth, useUser } from "@clerk/react";
import { useMutation, useQuery } from "@tanstack/react-query";

import { apiRequest } from "@/lib/api";
import { getDeviceId, getDeviceName } from "@/lib/device";
import type {
  MeResponse,
  StartEmailResponse,
  VerifyEmailResponse,
} from "@/lib/auth-types";

type StartEmailInput = {
  email: string;
  deviceId: string;
  deviceName: string;
};

type VerifyEmailInput = {
  challengeId: string;
  code: string;
  deviceId: string;
  deviceName: string;
};

export function useStartEmail() {
  return useMutation({
    mutationFn: async (input: StartEmailInput) => {
      return apiRequest<StartEmailResponse>("/v1/auth/email/start", {
        method: "POST",
        body: JSON.stringify({
          email: input.email,
          device_id: input.deviceId,
          device_name: input.deviceName,
        }),
      });
    },
  });
}

export function useVerifyEmail() {
  return useMutation({
    mutationFn: async (input: VerifyEmailInput) => {
      return apiRequest<VerifyEmailResponse>("/v1/auth/email/verify", {
        method: "POST",
        body: JSON.stringify({
          challenge_id: input.challengeId,
          code: input.code,
          device_id: input.deviceId,
          device_name: input.deviceName,
        }),
      });
    },
  });
}

export function useMe(enabled: boolean, logLogin = false) {
  const { getToken, isSignedIn } = useAuth({ treatPendingAsSignedOut: false });
  return useQuery({
    queryKey: ["auth", "me", logLogin ? "login" : "session"],
    enabled: enabled && Boolean(isSignedIn),
    staleTime: 60_000,
    refetchOnWindowFocus: false,
    retry: 1,
    retryDelay: 300,
    queryFn: async () => {
      const token = await getToken({ skipCache: true });
      if (!token) {
        throw new Error("Session token not ready");
      }
      const params = new URLSearchParams({
        device_id: getDeviceId(),
        device_name: getDeviceName(),
      });
      if (logLogin) {
        params.set("event", "login");
      }
      return apiRequest<MeResponse>(`/v1/auth/me?${params.toString()}`, {
        token,
      });
    },
  });
}

export function useProfile() {
  const { isLoaded, isSignedIn } = useAuth({ treatPendingAsSignedOut: false });
  const { user, isLoaded: userLoaded } = useUser();
  const me = useMe(Boolean(isLoaded && isSignedIn));

  const email =
    me.data?.user.email ?? user?.primaryEmailAddress?.emailAddress ?? "";
  const fullName =
    user?.fullName?.trim() ||
    [user?.firstName, user?.lastName].filter(Boolean).join(" ").trim();
  const initials =
    [user?.firstName?.[0], user?.lastName?.[0]]
      .filter(Boolean)
      .join("")
      .toUpperCase() ||
    email[0]?.toUpperCase() ||
    "";

  return {
    isLoaded: isLoaded && userLoaded,
    email,
    fullName,
    initials,
    imageUrl: user?.hasImage ? user.imageUrl : null,
    label: fullName || email || "Profile",
  };
}
