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
  useUploadAsset,
} from "@/hooks/use-chat";
import { useToast } from "@/components/toast";
import { ApprovalCard, type ApprovalData } from "./approval-card";
import { AttachmentChip, MessageContent } from "./attachment-chip";
import { CallCard, type CallData } from "./call-card";
import { ChannelSourceCard } from "./channel-source-card";
import { ChatInput } from "./chat-input";
import { ConnectionCard, type ConnectionCardData } from "./connection-card";
import { DocumentCard, type DocumentData } from "./document-card";
import { DraftReplyCard, type DraftReplyData } from "./draft-reply-card";
import { MessageBubble } from "./message-bubble";
import { ThinkingIndicator } from "./thinking-indicator";
import { WhatsAppDraftCard, type WhatsAppDraftData } from "./whatsapp-draft-card";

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

function parseDraftReplyPayload(raw: string): DraftReplyData {
  try {
    const parsed = JSON.parse(raw) as Partial<DraftReplyData>;
    return {
      draft_id: parsed.draft_id,
      to: parsed.to || "",
      subject: parsed.subject || "",
      body: parsed.body || "",
      cc: parsed.cc,
      bcc: parsed.bcc,
      attachment: parsed.attachment || null,
      status:
        parsed.status === "sent" ||
        parsed.status === "sending" ||
        parsed.status === "failed" ||
        parsed.status === "draft"
          ? parsed.status
          : "draft",
      error: parsed.error,
    };
  } catch {
    return { to: "", subject: "", body: "" };
  }
}

function parseWhatsAppDraftPayload(raw: string): WhatsAppDraftData {
  try {
    const parsed = JSON.parse(raw) as Partial<WhatsAppDraftData>;
    return {
      draft_id: parsed.draft_id,
      to: parsed.to || "",
      body: parsed.body || "",
      thread_id: parsed.thread_id,
      template_name: parsed.template_name,
      window_expires_at: parsed.window_expires_at,
      status:
        parsed.status === "sent" ||
        parsed.status === "sending" ||
        parsed.status === "failed" ||
        parsed.status === "draft"
          ? parsed.status
          : "draft",
      error: parsed.error,
    };
  } catch {
    return { to: "", body: "" };
  }
}

function parseCallPayload(raw: string): CallData {
  try {
    const parsed = JSON.parse(raw) as Omit<Partial<CallData>, "status"> & { status?: string };
    const rawStatus = parsed.status || "";
    const status: CallData["status"] =
      rawStatus === "in-progress"
        ? "in_progress"
        : rawStatus === "busy" ||
            rawStatus === "no-answer" ||
            rawStatus === "canceled" ||
            rawStatus === "failed"
          ? "failed"
          : rawStatus === "ringing" ||
              rawStatus === "completed" ||
              rawStatus === "queued" ||
              rawStatus === "in_progress"
            ? rawStatus
            : "queued";
    return {
      status,
      reason: parsed.reason,
      urgency: parsed.urgency,
      message: parsed.message,
      sid: parsed.sid,
      error: parsed.error,
    };
  } catch {
    return {};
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
  const uploadAsset = useUploadAsset();
  const { showToast } = useToast();
  const errorShownRef = useRef<string | null>(null);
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
        showToast(
          err instanceof Error ? err.message : "Unable to confirm connection",
        );
      });
  }, [connectedProvider, confirmIntegration, activateIntegration, showToast]);

  const messages = chatState.data?.messages ?? [];
  const justSeeded = Boolean(chatState.data?.just_seeded);
  const [revealedCount, setRevealedCount] = useState(0);
  const [initialLoadedIds, setInitialLoadedIds] = useState<Set<string> | null>(null);
  const [pendingAttachment, setPendingAttachment] = useState<{
    name: string;
  } | null>(null);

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
  }, [visibleMessages.length, chatState.data?.job_active, pendingAttachment]);

  const handleConnect = async (provider: string) => {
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
      showToast(
        err instanceof Error ? err.message : "Unable to start connection",
      );
    }
  };

  const handleSend = async (text: string, file?: File | null) => {
    if (!text && !file) {
      return;
    }
    // Optimistic upload: the bubble with an uploading chip appears
    // immediately; the persisted message then carries the file as a chip
    // marker instead of a raw URL.
    let content = text;
    try {
      if (file) {
        setPendingAttachment({ name: file.name });
        if (file.type.startsWith("image/")) {
          const uploaded = await uploadLogo.mutateAsync(file);
          const name = file.name.replace(/[[\]|]/g, "").trim() || "logo";
          const marker = `[file: ${name} | ${uploaded.logo_url}]`;
          content = content
            ? `${content}\n${marker}`
            : `Uploaded my business logo ${marker}`;
        } else {
          const uploaded = await uploadAsset.mutateAsync(file);
          const name = (uploaded.name || file.name).replace(/[[\]|]/g, "").trim();
          const marker = `[file: ${name} | ${uploaded.url}]`;
          content = content
            ? `${content}\n${marker}`
            : `Uploaded a file ${marker}`;
        }
        setPendingAttachment(null);
      }
      if (content) {
        await sendMessage.mutateAsync(content);
      }
    } catch (err) {
      setPendingAttachment(null);
      showToast(
        err instanceof Error ? err.message : "Unable to send message",
      );
    }
  };

  useEffect(() => {
    if (!chatState.isError) {
      errorShownRef.current = null;
      return;
    }
    const message =
      chatState.error instanceof Error
        ? chatState.error.message
        : "Unable to load chat";
    if (errorShownRef.current === message) {
      return;
    }
    errorShownRef.current = message;
    showToast(message);
  }, [chatState.isError, chatState.error, showToast]);

  const thinking =
    Boolean(chatState.data?.job_active) ||
    sendMessage.isPending ||
    confirmIntegration.isPending ||
    activateIntegration.isPending ||
    resolveApproval.isPending;

  const thinkingActivity = chatState.data?.activity;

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
          <div className="mx-auto flex w-full max-w-2xl flex-1 flex-col gap-3 px-4 pt-2 pb-8">
            {!chatState.data && !chatState.isError && (
              <div aria-hidden="true" className="flex flex-col gap-3">
                <div className="h-16 w-3/4 animate-pulse rounded-2xl bg-tertiary" />
                <div className="h-10 w-1/2 animate-pulse rounded-2xl bg-tertiary" />
                <div className="h-16 w-2/3 animate-pulse rounded-2xl bg-tertiary" />
              </div>
            )}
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
              if (message.kind === "draft_reply_card") {
                const draft = parseDraftReplyPayload(message.payload);
                return <DraftReplyCard key={message.id} data={draft} />;
              }
              if (message.kind === "whatsapp_draft_card") {
                const draft = parseWhatsAppDraftPayload(message.payload);
                return <WhatsAppDraftCard key={message.id} data={draft} />;
              }
              if (message.kind === "call_card") {
                const call = parseCallPayload(message.payload);
                return <CallCard key={message.id} data={call} />;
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
                  <MessageContent content={message.content} />
                </MessageBubble>
              );
            })}
            {pendingAttachment && (
              <MessageBubble role="user" animate={false}>
                <AttachmentChip name={pendingAttachment.name} uploading />
              </MessageBubble>
            )}
            {thinking && !chatState.isError && (
              <ThinkingIndicator activity={thinkingActivity} />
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
