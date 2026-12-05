"use client";

import { useAuth } from "@clerk/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { apiRequest } from "@/lib/api";
import type { MeResponse, OnboardingResponse } from "@/lib/auth-types";

type AboutInput = {
  firstName: string;
  surname: string;
  flow: string;
};

type BusinessInput = {
  businessName: string;
  category: string;
  customCategory: string;
  currencies: string[];
  country: string;
  flow: string;
};

type ContactInput = {
  phone: string;
  whatsapp: string;
  callConsent: boolean;
  whatsappConsent: boolean;
  timezone: string;
  quietHoursStart: string;
  quietHoursEnd: string;
  flow: string;
};

export function useOnboardingAbout() {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });
  return useMutation({
    mutationFn: async (input: AboutInput) => {
      const token = await getToken();
      return apiRequest<OnboardingResponse>("/v1/onboarding/about", {
        method: "POST",
        token,
        body: JSON.stringify({
          first_name: input.firstName,
          surname: input.surname,
          flow: input.flow,
        }),
      });
    },
  });
}

export function useOnboardingBusiness() {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });
  return useMutation({
    mutationFn: async (input: BusinessInput) => {
      const token = await getToken();
      return apiRequest<OnboardingResponse>("/v1/onboarding/business", {
        method: "POST",
        token,
        body: JSON.stringify({
          business_name: input.businessName,
          category: input.category,
          custom_category: input.customCategory,
          currencies: input.currencies,
          country: input.country,
          flow: input.flow,
        }),
      });
    },
  });
}

export function useOnboardingComplete() {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: async (flow: string) => {
      const token = await getToken();
      return apiRequest<OnboardingResponse>("/v1/onboarding/complete", {
        method: "POST",
        token,
        body: JSON.stringify({ flow }),
      });
    },
    onSuccess: (result) => {
      queryClient.setQueryData<MeResponse>(["auth", "me", "session"], (prev) =>
        prev ? { ...prev, next_path: result.next_path } : prev,
      );
      void queryClient.invalidateQueries({ queryKey: ["auth", "me"] });
    },
  });
}

export function useOnboardingContact() {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });
  return useMutation({
    mutationFn: async (input: ContactInput) => {
      const token = await getToken();
      return apiRequest<OnboardingResponse>("/v1/onboarding/contact", {
        method: "POST",
        token,
        body: JSON.stringify({
          phone: input.phone,
          whatsapp: input.whatsapp,
          call_consent: input.callConsent,
          whatsapp_consent: input.whatsappConsent,
          timezone: input.timezone,
          quiet_hours_start: input.quietHoursStart,
          quiet_hours_end: input.quietHoursEnd,
          flow: input.flow,
        }),
      });
    },
  });
}
