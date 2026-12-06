"use client";

import { useAuth } from "@clerk/react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiRequest } from "@/lib/api";
import type {
  ChatMessage,
  ChatStateResponse,
  ConnectIntegrationResponse,
  ToolPermission,
} from "@/lib/auth-types";

export function useChatState() {
  const { isLoaded, isSignedIn, getToken } = useAuth({
    treatPendingAsSignedOut: false,
  });

  return useQuery({
    queryKey: ["chat", "state"],
    enabled: Boolean(isLoaded && isSignedIn),
    staleTime: 0,
    refetchOnWindowFocus: true,
    // Always poll so background work (Gmail watchers, routines, WhatsApp) lands
    // in the chat without a manual refresh; poll faster while a job is running.
    refetchInterval: (query) => (query.state.data?.job_active ? 1000 : 3000),
    queryFn: async () => {
      const token = await getToken();
      return apiRequest<ChatStateResponse>("/v1/chat/state", { token });
    },
  });
}

export function useSendChatMessage() {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (content: string) => {
      const token = await getToken();
      return apiRequest<ChatStateResponse>("/v1/chat/messages", {
        method: "POST",
        token,
        body: JSON.stringify({ content }),
      });
    },
    onMutate: async (content) => {
      await queryClient.cancelQueries({ queryKey: ["chat", "state"] });
      const previous =
        queryClient.getQueryData<ChatStateResponse>(["chat", "state"]);

      if (previous) {
        const optimisticMessage: ChatMessage = {
          id: `optimistic-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
          role: "user",
          kind: "text",
          content,
          payload: "",
          created_at: new Date().toISOString(),
        };
        queryClient.setQueryData<ChatStateResponse>(["chat", "state"], {
          ...previous,
          job_active: true,
          messages: [...previous.messages, optimisticMessage],
        });
      }

      return { previous };
    },
    onError: (_error, _content, context) => {
      if (context?.previous) {
        queryClient.setQueryData(["chat", "state"], context.previous);
      }
    },
    onSuccess: (data) => {
      queryClient.setQueryData(["chat", "state"], data);
      void queryClient.invalidateQueries({ queryKey: ["chat", "state"] });
    },
  });
}

export function useConnectIntegration() {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });

  return useMutation({
    mutationFn: async (input: { provider: string; redirectUrl: string }) => {
      const token = await getToken();
      return apiRequest<ConnectIntegrationResponse>("/v1/integrations/connect", {
        method: "POST",
        token,
        body: JSON.stringify({
          provider: input.provider,
          redirect_url: input.redirectUrl,
        }),
      });
    },
  });
}

export function useConfirmIntegration() {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (provider: string) => {
      const token = await getToken();
      return apiRequest<ChatStateResponse>("/v1/integrations/confirm", {
        method: "POST",
        token,
        body: JSON.stringify({ provider }),
      });
    },
    onSuccess: (data) => {
      queryClient.setQueryData(["chat", "state"], data);
    },
  });
}

export function useActivateIntegration() {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (provider: string) => {
      const token = await getToken();
      return apiRequest<ChatStateResponse>("/v1/integrations/activate", {
        method: "POST",
        token,
        body: JSON.stringify({ provider }),
      });
    },
    onSuccess: (data) => {
      queryClient.setQueryData(["chat", "state"], data);
    },
  });
}

export function useResolveApproval() {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (input: {
      approvalId: string;
      decision: "approve" | "decline";
    }) => {
      const token = await getToken();
      return apiRequest<ChatStateResponse>(
        `/v1/chat/approvals/${input.approvalId}/resolve`,
        {
          method: "POST",
          token,
          body: JSON.stringify({ decision: input.decision }),
        },
      );
    },
    onSuccess: (data) => {
      queryClient.setQueryData(["chat", "state"], data);
    },
  });
}

export function useSendDraft() {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (input: {
      draftId: string;
      to: string;
      subject: string;
      body: string;
      cc?: string;
      bcc?: string;
    }) => {
      const token = await getToken();
      return apiRequest<ChatStateResponse>(
        `/v1/chat/drafts/${input.draftId}/send`,
        {
          method: "POST",
          token,
          body: JSON.stringify({
            to: input.to,
            subject: input.subject,
            body: input.body,
            cc: input.cc ?? "",
            bcc: input.bcc ?? "",
          }),
        },
      );
    },
    onSuccess: (data) => {
      queryClient.setQueryData(["chat", "state"], data);
    },
  });
}

export function useSendWhatsAppDraft() {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (input: {
      draftId: string;
      to: string;
      body: string;
      threadId?: string;
    }) => {
      const token = await getToken();
      return apiRequest<ChatStateResponse>(
        `/v1/chat/whatsapp-drafts/${input.draftId}/send`,
        {
          method: "POST",
          token,
          body: JSON.stringify({
            to: input.to,
            body: input.body,
            thread_id: input.threadId ?? "",
          }),
        },
      );
    },
    onSuccess: (data) => {
      queryClient.setQueryData(["chat", "state"], data);
    },
  });
}

export function useToolPermissions() {
  const { isLoaded, isSignedIn, getToken } = useAuth({
    treatPendingAsSignedOut: false,
  });

  return useQuery({
    queryKey: ["permissions"],
    enabled: Boolean(isLoaded && isSignedIn),
    queryFn: async () => {
      const token = await getToken();
      return apiRequest<{ permissions: ToolPermission[] }>("/v1/permissions", {
        token,
      });
    },
  });
}

export function useUpdateToolPermission() {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });
  const queryClient = useQueryClient();

  return useMutation({
    mutationFn: async (input: {
      action: string;
      mode: "ask_always" | "never_ask";
    }) => {
      const token = await getToken();
      return apiRequest<{ permissions: ToolPermission[] }>("/v1/permissions", {
        method: "PUT",
        token,
        body: JSON.stringify(input),
      });
    },
    onSuccess: (data) => {
      queryClient.setQueryData(["permissions"], data);
    },
  });
}

export function useUploadLogo() {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });

  return useMutation({
    mutationFn: async (file: File) => {
      const baseUrl = process.env.NEXT_PUBLIC_API_URL;
      if (!baseUrl) {
        throw new Error("NEXT_PUBLIC_API_URL is not configured");
      }
      const token = await getToken();
      const form = new FormData();
      form.append("file", file);
      const headers = new Headers();
      if (token) {
        headers.set("Authorization", `Bearer ${token}`);
      }
      const response = await fetch(`${baseUrl}/v1/assets/logo`, {
        method: "POST",
        headers,
        body: form,
      });
      if (!response.ok) {
        const body = (await response.json().catch(() => null)) as {
          error?: string;
        } | null;
        throw new Error(
          body?.error || `Request failed with status ${response.status}`,
        );
      }
      return (await response.json()) as { logo_url: string };
    },
  });
}

export type UploadedAsset = {
  url: string;
  name: string;
  content_type: string;
  size: number;
};

export function useUploadAsset() {
  const { getToken } = useAuth({ treatPendingAsSignedOut: false });

  return useMutation({
    mutationFn: async (file: File) => {
      const baseUrl = process.env.NEXT_PUBLIC_API_URL;
      if (!baseUrl) {
        throw new Error("NEXT_PUBLIC_API_URL is not configured");
      }
      const token = await getToken();
      const form = new FormData();
      form.append("file", file);
      const headers = new Headers();
      if (token) {
        headers.set("Authorization", `Bearer ${token}`);
      }
      const response = await fetch(`${baseUrl}/v1/assets`, {
        method: "POST",
        headers,
        body: form,
      });
      if (!response.ok) {
        const body = (await response.json().catch(() => null)) as {
          error?: string;
        } | null;
        throw new Error(
          body?.error || `Request failed with status ${response.status}`,
        );
      }
      return (await response.json()) as UploadedAsset;
    },
  });
}
