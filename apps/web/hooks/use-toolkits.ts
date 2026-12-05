"use client";

import { useAuth } from "@clerk/react";
import { useQuery } from "@tanstack/react-query";

import { apiRequest } from "@/lib/api";
import type { ToolkitItem } from "@/lib/auth-types";

export function useToolkits() {
  const { isLoaded, isSignedIn, getToken } = useAuth({
    treatPendingAsSignedOut: false,
  });

  return useQuery({
    queryKey: ["toolkits"],
    enabled: Boolean(isLoaded && isSignedIn),
    staleTime: 10 * 60_000,
    refetchOnWindowFocus: false,
    queryFn: async () => {
      const token = await getToken();
      return apiRequest<{ toolkits: ToolkitItem[] }>("/v1/toolkits", { token });
    },
  });
}
