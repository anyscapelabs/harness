"use client";

import { useEffect, useState } from "react";
import { useRouter } from "next/navigation";

import { IosSpinner } from "@/components/ios-spinner";
import { useToast } from "@/components/toast";
import { useInbox, useInboxAction } from "@/hooks/use-inbox";
import type { InboxItem } from "@/lib/auth-types";

type Tab = "open" | "done";

function formatTime(iso: string): string {
  if (!iso) {
    return "";
  }
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) {
    return "";
  }
  const now = new Date();
  const sameDay =
    date.getFullYear() === now.getFullYear() &&
    date.getMonth() === now.getMonth() &&
    date.getDate() === now.getDate();
  if (sameDay) {
    return date.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  }
  return date.toLocaleDateString([], { month: "short", day: "numeric" });
}

export default function InboxClient() {
  const router = useRouter();
  const [tab, setTab] = useState<Tab>("open");
  const [selected, setSelected] = useState<InboxItem | null>(null);
  const { showToast } = useToast();
  const inbox = useInbox(tab);
  const action = useInboxAction();
  const items = inbox.data?.items ?? [];

  useEffect(() => {
    if (!selected) {
      return;
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        setSelected(null);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [selected]);

  const runAction = async (item: InboxItem, next: "ask" | "done" | "dismissed") => {
    try {
      await action.mutateAsync({ id: item.id, action: next });
      setSelected(null);
      if (next === "ask") {
        router.push("/chat");
      }
    } catch (err) {
      showToast(err instanceof Error ? err.message : "Unable to update this task.");
    }
  };

  return (
    <>
      <main
        tabIndex={0}
        className="flex min-h-0 flex-1 flex-col overflow-y-auto outline-none [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
      >
        <div className="flex min-h-full w-full flex-col">
          <div className="sticky top-0 z-10">
            <div className="relative">
              <div className="pointer-events-none absolute inset-0 bg-primary/40 backdrop-blur-md [mask-image:linear-gradient(to_bottom,black_35%,transparent)]" />
              <header className="relative mx-auto flex w-full max-w-2xl justify-center px-4 py-4">
                <div
                  role="tablist"
                  aria-label="Inbox filter"
                  className="inline-flex w-fit rounded-full border border-[var(--bg-quaternary)] bg-tertiary p-0.5"
                >
                  {(["open", "done"] as const).map((value) => (
                    <button
                      key={value}
                      type="button"
                      role="tab"
                      aria-selected={tab === value}
                      onClick={() => setTab(value)}
                      className={`cursor-pointer rounded-full px-4 py-1 text-sm font-medium transition-colors ${
                        tab === value
                          ? "bg-foreground text-background shadow-sm"
                          : "text-subtle hover:text-primary"
                      }`}
                    >
                      {value === "open" ? "All" : "Read"}
                    </button>
                  ))}
                </div>
              </header>
            </div>
          </div>

          <div className="mx-auto w-full max-w-2xl px-4 pb-6">
            {inbox.isLoading ? (
              <div className="flex items-center justify-center py-16">
                <IosSpinner size={22} className="text-subtle" />
              </div>
            ) : inbox.isError ? (
              <div className="flex items-center justify-center gap-2 py-16 text-sm text-secondary">
                Unable to load inbox.
                <button
                  type="button"
                  onClick={() => inbox.refetch()}
                  className="cursor-pointer underline underline-offset-2"
                >
                  Retry
                </button>
              </div>
            ) : items.length === 0 ? (
              <p className="mx-auto max-w-xl py-12 text-center text-sm text-subtle">
                {tab === "open" ? "You are all caught up" : "Nothing here yet"}
              </p>
            ) : (
              <ul className="flex flex-col gap-3">
                {items.map((item) => (
                  <li
                    key={item.id}
                    role="button"
                    tabIndex={0}
                    onClick={() => setSelected(item)}
                    onKeyDown={(event) => {
                      if (event.key === "Enter" || event.key === " ") {
                        event.preventDefault();
                        setSelected(item);
                      }
                    }}
                    className="mx-auto flex w-full max-w-xl cursor-pointer items-center gap-3 rounded-3xl bg-secondary p-5 outline-none focus-visible:ring-2 focus-visible:ring-[var(--accent-primary)]"
                  >
                    <span
                      className={`shrink-0 rounded-full border px-4 py-2 text-xs font-medium ${
                        item.urgency === "urgent"
                          ? "border-accent-danger/30 bg-accent-danger/10 text-accent-danger"
                          : "border-[var(--bg-quaternary)] bg-tertiary text-primary"
                      }`}
                    >
                      {item.action}
                    </span>
                    <div className="min-w-0 flex-1">
                      <p className="truncate text-sm leading-relaxed text-primary">
                        {item.title}
                      </p>
                      {(item.source || item.created_at) && (
                        <p className="mt-0.5 text-xs text-subtle">
                          {[item.source, formatTime(item.created_at)]
                            .filter(Boolean)
                            .join(" · ")}
                        </p>
                      )}
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </div>
      </main>

      {selected && (
        <div
          className="fixed inset-0 z-50 flex items-center justify-center bg-primary/60 p-4 backdrop-blur-md"
          onClick={() => setSelected(null)}
        >
          <div
            className="w-full max-w-xl"
            onClick={(event) => event.stopPropagation()}
          >
            <div
              role="dialog"
              aria-modal="true"
              aria-label={`${selected.action} inbox item`}
              className="rounded-3xl bg-secondary p-6 shadow-xl ring-1 ring-[var(--bg-quaternary)]"
            >
              <div className="flex items-start gap-3">
                <span
                  className={`shrink-0 rounded-full border px-4 py-2 text-xs font-medium ${
                    selected.urgency === "urgent"
                      ? "border-accent-danger/30 bg-accent-danger/10 text-accent-danger"
                      : "border-[var(--bg-quaternary)] bg-tertiary text-primary"
                  }`}
                >
                  {selected.action}
                </span>
                <div className="min-w-0">
                  <h2 className="text-base font-medium text-primary">
                    {selected.title}
                  </h2>
                  {selected.body && (
                    <p className="mt-2 whitespace-pre-wrap text-sm leading-relaxed text-secondary">
                      {selected.body}
                    </p>
                  )}
                  <p className="mt-2 text-xs text-subtle">
                    {[selected.source, formatTime(selected.created_at)]
                      .filter(Boolean)
                      .join(" · ")}
                  </p>
                  {selected.status === "in_progress" && (
                    <p className="mt-2 text-xs text-accent-blue">
                      Argus is working on this.
                    </p>
                  )}
                </div>
              </div>
            </div>
            {selected.status !== "done" && selected.status !== "dismissed" && (
              <div className="mt-3 flex justify-start">
                <div className="inline-flex rounded-full border border-[var(--bg-quaternary)] bg-secondary p-1">
                  <button
                    type="button"
                    onClick={() => void runAction(selected, "ask")}
                    disabled={action.isPending}
                    className="cursor-pointer rounded-full px-4 py-1.5 text-sm text-primary disabled:cursor-default disabled:opacity-60"
                  >
                    Ask Argus
                  </button>
                  <button
                    type="button"
                    onClick={() => void runAction(selected, "done")}
                    disabled={action.isPending}
                    className="cursor-pointer rounded-full px-4 py-1.5 text-sm text-primary disabled:cursor-default disabled:opacity-60"
                  >
                    Done
                  </button>
                  <button
                    type="button"
                    onClick={() => void runAction(selected, "dismissed")}
                    disabled={action.isPending}
                    className="cursor-pointer rounded-full px-4 py-1.5 text-sm text-subtle disabled:cursor-default disabled:opacity-60"
                  >
                    Dismiss
                  </button>
                </div>
              </div>
            )}
          </div>
        </div>
      )}
    </>
  );
}
