"use client";

import { useAuth } from "@clerk/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiRequest } from "@/lib/api";
import type { InboxItem } from "@/lib/auth-types";

export function useInbox(filter: "open" | "done" | "all") {
  const { isLoaded, isSignedIn, getToken } = useAuth({
    treatPendingAsSignedOut: false,
  });

  return useQuery({
    queryKey: ["inbox", filter],
    enabled: Boolean(isLoaded && isSignedIn),
    // Real-time updates arrive via SSE (useEventStream); no polling needed.
    queryFn: async () => {
      const token = await getToken();
      return apiRequest<{ items: InboxItem[] }>(`/v1/inbox?filter=${filter}`, {
        token,
      });
    },
  });
}

export function useInboxAction() {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (input: {
      id: string;
      action: "ask" | "done" | "dismissed";
    }) => {
      const token = await getToken();
      return apiRequest<{ items: InboxItem[] }>(`/v1/inbox/${input.id}/action`, {
        method: "POST",
        token,
        body: JSON.stringify({ action: input.action }),
      });
    },
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["inbox"] });
    },
  });
}
