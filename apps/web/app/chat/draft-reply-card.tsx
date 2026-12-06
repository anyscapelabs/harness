"use client";

import { useEffect, useRef, useState } from "react";
import { motion } from "framer-motion";
import { IoCheckmark } from "react-icons/io5";

import { useToast } from "@/components/toast";
import { useSendDraft } from "@/hooks/use-chat";
import { AttachmentChip } from "./attachment-chip";

export type DraftReplyData = {
  draft_id?: string;
  to: string;
  subject: string;
  body: string;
  cc?: string;
  bcc?: string;
  attachment?: { name?: string; url?: string } | null;
  status?: "draft" | "sending" | "sent" | "failed";
  error?: string;
};

function Spinner() {
  return (
    <span className="h-3 w-3 animate-spin rounded-full border-2 border-current border-t-transparent" />
  );
}

function Tick() {
  return (
    <motion.span
      initial={{ scale: 0.5, opacity: 0 }}
      animate={{ scale: 1, opacity: 1 }}
      transition={{ type: "spring", stiffness: 320, damping: 22 }}
      className="flex items-center justify-center"
    >
      <IoCheckmark size={16} />
    </motion.span>
  );
}

export function DraftReplyCard({ data }: { data: DraftReplyData }) {
  const sendDraft = useSendDraft();
  const [open, setOpen] = useState(false);
  const [to, setTo] = useState(data.to);
  const [subject, setSubject] = useState(data.subject);
  const [body, setBody] = useState(data.body);
  const [cc, setCc] = useState(data.cc ?? "");
  const [bcc, setBcc] = useState(data.bcc ?? "");
  const { showToast } = useToast();
  const bodyRef = useRef<HTMLTextAreaElement>(null);
  const sendingRef = useRef(false);

  const errorRef = useRef<string | null>(null);

  useEffect(() => {
    if (!data.error) {
      errorRef.current = null;
      return;
    }
    if (errorRef.current === data.error) {
      return;
    }
    errorRef.current = data.error;
    showToast(data.error);
  }, [data.error, showToast]);

  const sending = sendDraft.isPending || data.status === "sending";
  const sent = data.status === "sent";
  useEffect(() => {
    const el = bodyRef.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${el.scrollHeight}px`;
  }, [body, open]);

  useEffect(() => {
    if (!sent) return;
    const timer = window.setTimeout(() => setOpen(false), 1400);
    return () => window.clearTimeout(timer);
  }, [sent]);

  const handleSend = async () => {
    if (sendingRef.current || sending || sent) return;
    if (!data.draft_id) {
      showToast("This draft cannot be sent.");
      return;
    }
    sendingRef.current = true;
    try {
      await sendDraft.mutateAsync({
        draftId: data.draft_id,
        to,
        subject,
        body,
        cc,
        bcc,
      });
    } catch (err) {
      showToast(
        err instanceof Error ? err.message : "Unable to send this email.",
      );
    } finally {
      sendingRef.current = false;
    }
  };

  const closeModal = () => {
    setOpen(false);
  };

  return (
    <>
      <div className="w-full max-w-md rounded-2xl bg-secondary p-4">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0">
            <p className="truncate text-sm font-medium text-primary">
              Email to {data.to}
            </p>
            <span
              className={`text-xs ${
                data.status === "failed" ? "text-accent-danger" : "text-secondary"
              }`}
            >
              {sent
                ? "Sent"
                : sending
                  ? "Sending"
                  : data.status === "failed"
                    ? "Failed — try again"
                    : "Draft"}
            </span>
          </div>
          <div className="flex shrink-0 items-center gap-2">
            <button
              type="button"
              onClick={() => setOpen(true)}
              disabled={sending || sent}
              className="cursor-pointer rounded-full bg-tertiary px-3 py-1.5 text-xs font-medium text-primary transition-colors hover:bg-quaternary disabled:cursor-default disabled:opacity-60"
            >
              Edit
            </button>
            <button
              type="button"
              onClick={handleSend}
              disabled={sending || sent}
              className={`inline-flex min-w-14 cursor-pointer items-center justify-center gap-1.5 rounded-full px-3 py-1.5 text-xs font-medium transition-colors disabled:cursor-default ${
                sent
                  ? "bg-tertiary text-accent-green"
                  : "bg-foreground text-background hover:opacity-90 disabled:opacity-70"
              }`}
            >
              {sent ? (
                <Tick />
              ) : sending ? (
                <>
                  <Spinner />
                  Sending
                </>
              ) : (
                "Send"
              )}
            </button>
          </div>
        </div>
        <div className="mt-3 h-px w-full bg-[var(--bg-quaternary)]" />
        <div className="mt-3">
          <p className="text-xs font-medium text-secondary">{subject}</p>
          <p className="mt-1 whitespace-pre-wrap text-sm leading-6 text-secondary">
            {body}
          </p>
          {data.attachment?.url && (
            <div className="mt-2">
              <AttachmentChip
                name={data.attachment.name || "Document"}
                url={data.attachment.url}
              />
            </div>
          )}
        </div>
      </div>

      {open && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Edit draft"
          className="fixed inset-0 z-50 flex items-center justify-center p-4"
        >
          <div
            className="absolute inset-0 bg-black/30 backdrop-blur-sm"
            onClick={closeModal}
          />
          <div className="relative w-full max-w-md overflow-hidden rounded-2xl bg-secondary shadow-xl">
            <motion.div
              initial={{ opacity: 0, y: 4 }}
              animate={{ opacity: 1, y: 0 }}
              className="p-4"
            >
              <div className="grid grid-cols-3 items-center gap-3 border-b border-[var(--bg-quaternary)] pb-3">
                <button
                  type="button"
                  onClick={closeModal}
                  className="justify-self-start cursor-pointer rounded-full bg-tertiary px-3 py-1.5 text-xs font-medium text-primary transition-colors hover:bg-quaternary"
                >
                  Cancel
                </button>
                <span className="justify-self-center text-xs font-medium text-secondary">
                  Edit Draft
                </span>
                <button
                  type="button"
                  onClick={handleSend}
                  disabled={sending || sent}
                  className={`inline-flex min-w-14 cursor-pointer items-center justify-center gap-1.5 justify-self-end rounded-full px-3 py-1.5 text-xs font-medium transition-colors disabled:cursor-default ${
                    sent
                      ? "bg-tertiary text-accent-green"
                      : "bg-foreground text-background hover:opacity-90 disabled:opacity-70"
                  }`}
                >
                  {sent ? (
                    <Tick />
                  ) : sending ? (
                    <>
                      <Spinner />
                      Sending
                    </>
                  ) : (
                    "Send"
                  )}
                </button>
              </div>
              <div className="flex flex-col divide-y divide-[var(--bg-quaternary)]">
                <input
                  value={to}
                  onChange={(event) => setTo(event.target.value)}
                  aria-label="To"
                  className="w-full bg-transparent py-3 text-sm text-primary outline-none"
                />
                <input
                  value={subject}
                  onChange={(event) => setSubject(event.target.value)}
                  aria-label="Subject"
                  className="w-full bg-transparent py-3 text-sm text-primary outline-none"
                />
                <input
                  value={cc}
                  onChange={(event) => setCc(event.target.value)}
                  aria-label="CC"
                  placeholder="CC (optional)"
                  className="w-full bg-transparent py-3 text-sm text-primary outline-none placeholder:text-subtle"
                />
                <input
                  value={bcc}
                  onChange={(event) => setBcc(event.target.value)}
                  aria-label="BCC"
                  placeholder="BCC (optional)"
                  className="w-full bg-transparent py-3 text-sm text-primary outline-none placeholder:text-subtle"
                />
                <textarea
                  ref={bodyRef}
                  value={body}
                  onChange={(event) => setBody(event.target.value)}
                  aria-label="Body"
                  rows={1}
                  className="block w-full resize-none overflow-hidden bg-transparent py-3 text-sm leading-6 text-primary outline-none"
                />
              </div>
            </motion.div>
          </div>
        </div>
      )}
    </>
  );
}
