"use client";

import { useEffect, useRef, useState } from "react";
import { useSearchParams } from "next/navigation";
import {
  useActivateIntegration,
  useChatState,
  useConfirmIntegration,
  useConnectIntegration,
  useResolveApproval,
  useSendChatMessage,
  useUploadLogo,
} from "@/hooks/use-chat";
import { IosSpinner } from "@/components/ios-spinner";
import { ApprovalCard, type ApprovalData } from "./approval-card";
import { ChannelSourceCard } from "./channel-source-card";
import { ChatInput } from "./chat-input";
import { ConnectionCard, type ConnectionCardData } from "./connection-card";
import { DocumentCard, type DocumentData } from "./document-card";
import { MessageBubble } from "./message-bubble";

function formatTime(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return "";
  }
  return date.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
}

function parseConnectionPayload(raw: string): ConnectionCardData {
  try {
    const parsed = JSON.parse(raw) as Partial<ConnectionCardData>;
    return {
      name: parsed.name || "Google Super",
      icon: parsed.icon || "googlesuper",
      logo: parsed.logo || undefined,
      provider: parsed.provider || "googlesuper",
      status: parsed.status || "disconnected",
    };
  } catch {
    return { name: "Google Super", icon: "googlesuper", provider: "googlesuper", status: "disconnected" };
  }
}

function parseApprovalPayload(raw: string): ApprovalData {
  try {
    return JSON.parse(raw) as ApprovalData;
  } catch {
    return { title: "Approve action" };
  }
}

function parseChannelSourcePayload(raw: string): {
  channel: "email" | "whatsapp";
  summary: string;
} {
  try {
    const parsed = JSON.parse(raw) as { channel?: string; summary?: string };
    return {
      channel: parsed.channel === "whatsapp" ? "whatsapp" : "email",
      summary: parsed.summary || "",
    };
  } catch {
    return { channel: "email", summary: "" };
  }
}

function parseDocumentPayload(raw: string): DocumentData {
  try {
    const parsed = JSON.parse(raw) as Omit<Partial<DocumentData>, "kind"> & {
      kind?: string;
    };
    const rawKind = parsed.kind || "quotation";
    const kind =
      rawKind === "quote"
        ? "quotation"
        : rawKind === "invoice" ||
            rawKind === "receipt" ||
            rawKind === "payment_proof" ||
            rawKind === "bill" ||
            rawKind === "quotation"
          ? rawKind
          : "quotation";
    return {
      kind,
      number: parsed.number || "",
      pdf_url: parsed.pdf_url,
      meta: parsed.meta,
      items: parsed.items,
      subtotal: parsed.subtotal,
      tax: parsed.tax,
      total: parsed.total || "",
      note: parsed.note,
    };
  } catch {
    return { kind: "quotation", number: "", total: "" };
  }
}

export default function ChatClient() {
  const searchParams = useSearchParams();
  const chatState = useChatState();
  const sendMessage = useSendChatMessage();
  const connectIntegration = useConnectIntegration();
  const confirmIntegration = useConfirmIntegration();
  const activateIntegration = useActivateIntegration();
  const resolveApproval = useResolveApproval();
  const uploadLogo = useUploadLogo();
  const [connectError, setConnectError] = useState<string | null>(null);
  const confirmedRef = useRef(false);
  const bottomRef = useRef<HTMLDivElement>(null);

  const connectedProvider = searchParams.get("connected");

  useEffect(() => {
    if (!connectedProvider || confirmedRef.current) {
      return;
    }
    confirmedRef.current = true;
    confirmIntegration
      .mutateAsync(connectedProvider)
      .then(() => {
        const url = new URL(window.location.href);
        url.searchParams.delete("connected");
        window.history.replaceState(null, "", url.pathname + url.search);
        return activateIntegration.mutateAsync(connectedProvider);
      })
      .catch((err) => {
        setConnectError(
          err instanceof Error ? err.message : "Unable to confirm connection",
        );
      });
  }, [connectedProvider, confirmIntegration, activateIntegration]);

  const messages = chatState.data?.messages ?? [];
  const justSeeded = Boolean(chatState.data?.just_seeded);
  const [revealedCount, setRevealedCount] = useState(0);
  const [initialLoadedIds, setInitialLoadedIds] = useState<Set<string> | null>(null);

  if (chatState.isSuccess && initialLoadedIds === null) {
    setInitialLoadedIds(
      justSeeded ? new Set() : new Set(messages.map((m) => m.id)),
    );
  }

  useEffect(() => {
    if (!justSeeded || messages.length === 0 || revealedCount >= messages.length) {
      return;
    }
    const delay = revealedCount === 0 ? 80 : 300;
    const timeout = window.setTimeout(() => {
      setRevealedCount((current) => Math.min(current + 1, messages.length));
    }, delay);
    return () => window.clearTimeout(timeout);
  }, [justSeeded, messages.length, revealedCount]);

  const visibleMessages = justSeeded
    ? messages.slice(0, revealedCount)
    : messages;

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: "smooth" });
  }, [visibleMessages.length, chatState.data?.job_active]);

  const handleConnect = async (provider: string) => {
    setConnectError(null);
    try {
      const url = new URL(window.location.href);
      url.searchParams.set("connected", provider);
      const result = await connectIntegration.mutateAsync({
        provider,
        redirectUrl: url.toString(),
      });
      if (result.auth_url) {
        window.location.assign(result.auth_url);
      }
    } catch (err) {
      setConnectError(
        err instanceof Error ? err.message : "Unable to start connection",
      );
    }
  };

  const handleSend = async (text: string, image?: File | null) => {
    setConnectError(null);
    try {
      let content = text;
      if (image) {
        const uploaded = await uploadLogo.mutateAsync(image);
        content = content
          ? `${content}\n[Uploaded logo: ${uploaded.logo_url}]`
          : `Uploaded my business logo: ${uploaded.logo_url}`;
      }
      if (content) {
        await sendMessage.mutateAsync(content);
      }
    } catch (err) {
      setConnectError(
        err instanceof Error ? err.message : "Unable to send message",
      );
    }
  };

  const thinking =
    Boolean(chatState.data?.job_active) ||
    sendMessage.isPending ||
    confirmIntegration.isPending ||
    activateIntegration.isPending ||
    resolveApproval.isPending ||
    uploadLogo.isPending;

  if (!chatState.data && !chatState.isError) {
    return (
      <main className="flex min-h-0 flex-1 items-center justify-center">
        <IosSpinner size={22} className="text-subtle" />
      </main>
    );
  }

  return (
    <main className="flex min-h-0 flex-1 flex-col overflow-hidden">
      <div
        tabIndex={0}
        className="min-h-0 flex-1 overflow-y-auto outline-none [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
      >
        <div className="flex min-h-full w-full flex-col">
          <div className="sticky top-0 z-10">
            <div className="relative">
              <div className="pointer-events-none absolute inset-0 bg-primary/40 backdrop-blur-md [mask-image:linear-gradient(to_bottom,black_35%,transparent)]" />
              <div className="relative flex flex-col items-center gap-1 px-4 pt-2 pb-2">
                {/* eslint-disable-next-line @next/next/no-img-element */}
                <img
                  src="/avatr.png"
                  alt="Argus"
                  className="h-16 w-16 object-contain"
                />
                <div className="flex flex-col items-center rounded-full border border-[var(--bg-quaternary)] bg-tertiary px-4 py-1.5 shadow-md shadow-black/10 transition-all duration-200 hover:shadow-lg">
                  <span className="text-sm font-medium text-primary">Argus</span>
                </div>
              </div>
            </div>
          </div>
          <div className="mx-auto flex w-full max-w-2xl flex-1 flex-col gap-3 px-4 pt-2">
            {visibleMessages.map((message) => {
              const shouldAnimate =
                initialLoadedIds === null || !initialLoadedIds.has(message.id);
              if (message.kind === "connection_card") {
                const card = parseConnectionPayload(message.payload);
                const provider = card.provider || "googlesuper";
                return (
                  <ConnectionCard
                    key={message.id}
                    data={card}
                    animate={shouldAnimate}
                    pending={connectIntegration.isPending}
                    onConnect={() => handleConnect(provider)}
                  />
                );
              }
              if (message.kind === "approval_card") {
                const card = parseApprovalPayload(message.payload);
                const approvalId = card.approval_id;
                return (
                  <ApprovalCard
                    key={message.id}
                    data={card}
                    onApprove={
                      approvalId
                        ? () =>
                            void resolveApproval.mutateAsync({
                              approvalId,
                              decision: "approve",
                            })
                        : undefined
                    }
                    onDecline={
                      approvalId
                        ? () =>
                            void resolveApproval.mutateAsync({
                              approvalId,
                              decision: "decline",
                            })
                        : undefined
                    }
                  />
                );
              }
              if (message.kind === "channel_source_card") {
                const source = parseChannelSourcePayload(message.payload);
                return <ChannelSourceCard key={message.id} source={source} />;
              }
              if (message.kind === "document_card") {
                const doc = parseDocumentPayload(message.payload);
                return <DocumentCard key={message.id} data={doc} />;
              }
              return (
                <MessageBubble
                  key={message.id}
                  role={message.role === "user" ? "user" : "agent"}
                  time={formatTime(message.created_at)}
                  animate={shouldAnimate}
                >
                  {message.content}
                </MessageBubble>
              );
            })}
            {thinking && !chatState.isError && (
              <MessageBubble role="agent" animate>
                <span
                  role="status"
                  aria-label="Argus is thinking"
                  className="flex items-center gap-1 py-0.5"
                >
                  <span className="h-1.5 w-1.5 animate-bounce rounded-full bg-current" />
                  <span className="h-1.5 w-1.5 animate-bounce rounded-full bg-current [animation-delay:150ms]" />
                  <span className="h-1.5 w-1.5 animate-bounce rounded-full bg-current [animation-delay:300ms]" />
                </span>
              </MessageBubble>
            )}
            {chatState.isError && (
              <div className="flex items-center gap-3 text-xs text-red-500">
                <span>
                  {chatState.error instanceof Error
                    ? chatState.error.message
                    : "Unable to load chat"}
                </span>
                <button
                  type="button"
                  onClick={() => chatState.refetch()}
                  className="cursor-pointer underline underline-offset-2"
                >
                  Retry
                </button>
              </div>
            )}
            {connectError && (
              <p role="alert" className="text-xs text-red-500">
                {connectError}
              </p>
            )}
            <div ref={bottomRef} />
          </div>
          <div className="sticky bottom-0 z-10">
            <div className="relative">
              <div className="pointer-events-none absolute inset-0 bg-primary/40 backdrop-blur-md [mask-image:linear-gradient(to_top,black_35%,transparent)]" />
              <div className="relative mx-auto w-full max-w-2xl px-4 pt-10 pb-4">
                <ChatInput onSend={handleSend} />
              </div>
            </div>
          </div>
        </div>
      </div>
    </main>
  );
}
