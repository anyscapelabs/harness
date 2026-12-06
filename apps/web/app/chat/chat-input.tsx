"use client";

import { useRef, useState, type ChangeEvent } from "react";
import { motion } from "framer-motion";
import { IoMdAdd, IoMdArrowUp, IoMdClose } from "react-icons/io";

export function ChatInput({
  onSend,
}: {
  onSend?: (message: string, file?: File | null) => void;
}) {
  const [value, setValue] = useState("");
  const [expanded, setExpanded] = useState(false);
  const [attachment, setAttachment] = useState<File | null>(null);
  const textareaRef = useRef<HTMLTextAreaElement>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);

  const handleChange = (event: ChangeEvent<HTMLTextAreaElement>) => {
    const element = event.target;
    setValue(element.value);

    element.style.height = "auto";
    const nextHeight = Math.min(element.scrollHeight, 160);
    element.style.height = `${nextHeight}px`;
    setExpanded(nextHeight > 24 || Boolean(attachment));
  };

  const handleFileChange = (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0] ?? null;
    if (file) {
      setAttachment(file);
      setExpanded(true);
    }
    event.target.value = "";
  };

  const handleSend = () => {
    const message = value.trim();
    if (!message && !attachment) return;

    onSend?.(message, attachment);
    setValue("");
    setAttachment(null);
    setExpanded(false);
    if (textareaRef.current) textareaRef.current.style.height = "auto";
  };

  return (
    <div className="flex w-full items-end gap-2">
      <input
        ref={fileInputRef}
        type="file"
        accept="image/*,.pdf,.csv,.txt,.xls,.xlsx,application/pdf,text/csv,application/vnd.ms-excel,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
        onChange={handleFileChange}
        className="hidden"
      />
      <div className="group relative w-fit">
        <button
          type="button"
          aria-label="Upload file"
          onClick={() => fileInputRef.current?.click()}
          className="flex h-10 w-10 cursor-pointer items-center justify-center rounded-full border border-[var(--bg-quaternary)] bg-tertiary text-primary transition-colors hover:bg-quaternary"
        >
          <IoMdAdd size={20} />
        </button>
        <span className="pointer-events-none absolute bottom-full left-1/2 z-20 mb-2 -translate-x-1/2 whitespace-nowrap rounded-lg bg-secondary px-2 py-1 text-xs text-primary opacity-0 shadow-lg transition-opacity group-hover:opacity-100">
          Upload file
        </span>
      </div>
      <motion.div
        initial={false}
        animate={{ borderRadius: expanded || attachment ? 16 : 9999 }}
        transition={{ duration: 0.18, ease: "easeOut" }}
        className="flex min-h-10 flex-1 flex-wrap items-center gap-2 bg-tertiary px-4 py-2"
      >
        {attachment && (
          <span className="inline-flex max-w-full items-center gap-1 rounded-full bg-secondary px-2 py-0.5 text-xs text-primary">
            <span className="truncate">{attachment.name}</span>
            <button
              type="button"
              aria-label="Remove file"
              onClick={() => setAttachment(null)}
              className="cursor-pointer text-subtle hover:text-primary"
            >
              <IoMdClose size={12} />
            </button>
          </span>
        )}
        <textarea
          ref={textareaRef}
          value={value}
          onChange={handleChange}
          onKeyDown={(event) => {
            if (event.key === "Enter" && !event.shiftKey) {
              event.preventDefault();
              handleSend();
            }
          }}
          rows={1}
          placeholder="Message"
          className="block h-5 max-h-40 min-w-24 flex-1 resize-none overflow-y-auto bg-transparent py-0 text-sm leading-5 text-primary placeholder:text-subtle outline-none"
        />
      </motion.div>
        <button
          type="button"
          aria-label="Send"
          onClick={handleSend}
          className="flex h-10 w-10 cursor-pointer items-center justify-center rounded-full bg-foreground text-background transition-opacity hover:opacity-90"
        >
        <IoMdArrowUp size={20} />
      </button>
    </div>
  );
}
