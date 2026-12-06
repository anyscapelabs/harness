"use client";

import { useAuth } from "@clerk/react";
import { useQuery } from "@tanstack/react-query";

import { apiRequest } from "@/lib/api";

export type Watcher = {
  user_id: string;
  provider: string;
  trigger_slug: string;
  trigger_id: string;
  status: "watching" | "not_watching";
  error: string;
  updated_at: string;
};

export function useWatchers(provider: string, enabled = true) {
  const { isLoaded, isSignedIn, getToken } = useAuth({ treatPendingAsSignedOut: false });
  return useQuery({
    queryKey: ["watchers", provider],
    enabled: enabled && isLoaded && isSignedIn && Boolean(provider),
    // Real-time updates arrive via SSE (useEventStream); no polling needed.
    queryFn: async () => {
      const token = await getToken();
      return apiRequest<{ watchers: Watcher[] }>(`/v1/triggers/watchers?provider=${encodeURIComponent(provider)}`, { token });
    },
  });
}
