"use client";

import { useAuth } from "@clerk/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiRequest } from "@/lib/api";
import type { ContactStatus } from "@/lib/auth-types";

export function useContact() {
  const { isLoaded, isSignedIn, getToken } = useAuth({
    treatPendingAsSignedOut: false,
  });

  return useQuery({
    queryKey: ["contact"],
    enabled: Boolean(isLoaded && isSignedIn),
    queryFn: async () => {
      const token = await getToken();
      return apiRequest<ContactStatus>("/v1/contact", { token });
    },
  });
}

function useContactMutation<TInput, TOutput>(
  path: string,
  method: "POST" | "PUT",
  body: (input: TInput) => unknown,
) {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (input: TInput) => {
      const token = await getToken();
      return apiRequest<TOutput>(path, {
        method,
        token,
        body: JSON.stringify(body(input)),
      });
    },
    onSuccess: (data) => {
      queryClient.setQueryData(["contact"], data);
      void queryClient.invalidateQueries({ queryKey: ["contact"] });
    },
  });
}

export function useSaveContact() {
  return useContactMutation<
    {
      phone: string;
      whatsapp: string;
      callConsent: boolean;
      whatsappConsent: boolean;
      timezone: string;
      quietHoursStart: string;
      quietHoursEnd: string;
    },
    ContactStatus
  >("/v1/contact", "PUT", (input) => ({
    phone: input.phone,
    whatsapp: input.whatsapp,
    call_consent: input.callConsent,
    whatsapp_consent: input.whatsappConsent,
    timezone: input.timezone,
    quiet_hours_start: input.quietHoursStart,
    quiet_hours_end: input.quietHoursEnd,
  }));
}

export function useStartVerification() {
  return useContactMutation<void, ContactStatus>(
    "/v1/contact/verify/start",
    "POST",
    () => ({}),
  );
}

export function useCheckVerification() {
  return useContactMutation<string, ContactStatus>(
    "/v1/contact/verify/check",
    "POST",
    (code) => ({ code }),
  );
}

export function useWhatsAppOptIn() {
  return useContactMutation<void, ContactStatus>(
    "/v1/contact/whatsapp/opt-in",
    "POST",
    () => ({}),
  );
}

export function useWhatsAppDisconnect() {
  return useContactMutation<void, ContactStatus>(
    "/v1/contact/whatsapp/disconnect",
    "POST",
    () => ({}),
  );
}

export function useSetCallEnabled() {
  return useContactMutation<boolean, ContactStatus>(
    "/v1/contact/call-enabled",
    "POST",
    (enabled) => ({ enabled }),
  );
}

export function useTestCall() {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });
  return useMutation({
    mutationFn: async () => {
      const token = await getToken();
      return apiRequest<{ status: string; sid?: string; reason?: string }>(
        "/v1/contact/test-call",
        { method: "POST", token, body: JSON.stringify({}) },
      );
    },
  });
}

export function useTestWhatsApp() {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async () => {
      const token = await getToken();
      return apiRequest<ContactStatus>("/v1/contact/test-whatsapp", {
        method: "POST",
        token,
        body: JSON.stringify({}),
      });
    },
    onSuccess: (data) => {
      queryClient.setQueryData(["contact"], data);
    },
  });
}
