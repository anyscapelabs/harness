"use client";

import { useEffect, useRef } from "react";
import { useAuth } from "@clerk/react";
import { useQuery } from "@tanstack/react-query";
import { useRouter } from "next/navigation";
import { IoChevronBackOutline } from "react-icons/io5";

import { apiRequest } from "@/lib/api";
import { useArrowScroll } from "@/hooks/use-arrow-scroll";

type TokenUsage = {
  daily_used: number;
  daily_limit: number;
  daily_percent: number;
  daily_reset_at: string;
  monthly_used: number;
  monthly_limit: number;
  monthly_percent: number;
  monthly_reset_at: string;
  timezone: string;
};

export default function ProfileUsageAndPlanPage() {
  const router = useRouter();
  const scrollRef = useRef<HTMLDivElement>(null);
  useArrowScroll(scrollRef);
  const { isLoaded, isSignedIn, getToken } = useAuth({ treatPendingAsSignedOut: false });
  const usageQuery = useQuery({
    queryKey: ["usage"],
    enabled: isLoaded && isSignedIn,
    refetchInterval: 15000,
    queryFn: async () => {
      const token = await getToken();
      return apiRequest<TokenUsage>("/v1/usage", { token });
    },
  });
  const usage = usageQuery.data;
  const dailyPercent = usage?.daily_percent ?? 0;
  const monthlyPercent = usage?.monthly_percent ?? 0;
  const monthlyResetLabel = usage?.monthly_reset_at
    ? new Date(usage.monthly_reset_at).toLocaleString([], { month: "short", day: "numeric", hour: "numeric", minute: "2-digit" })
    : "First use + 1 month";

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        router.back();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [router]);

  return (
    <main
      aria-label="Usage and plan"
      className="fixed inset-0 z-50 flex justify-center overflow-y-auto bg-primary/60 p-4 backdrop-blur-md [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
    >
      <div
        ref={scrollRef}
        className="mt-6 max-h-full w-full max-w-xl overflow-y-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
      >
        <div className="flex items-center gap-3">
          <button
            type="button"
            aria-label="Back to profile"
            onClick={() => router.back()}
            className="shrink-0 cursor-pointer rounded-full border border-[var(--bg-quaternary)] p-2 text-primary"
          >
            <IoChevronBackOutline size={20} />
          </button>
          <h1 className="text-2xl font-medium text-primary">Usage and plan</h1>
        </div>
        <div className="mt-4 rounded-2xl bg-secondary p-5">
          <div className="flex items-center justify-between">
            <div className="flex items-baseline gap-2">
              <span className="text-base font-medium text-primary">Harness</span>
              <span className="font-mono text-sm text-subtle">Beta</span>
            </div>
            <button
              type="button"
              className="cursor-pointer rounded-full bg-foreground px-4 py-1.5 text-sm font-medium text-background"
            >
              Upgrade
            </button>
          </div>
          <div className="mt-4 grid grid-cols-2 gap-4">
            <div>
              <span className="text-sm text-primary">{dailyPercent.toFixed(1)}% of daily usage used</span>
              <div className="mt-2 h-2 w-full overflow-hidden rounded-full bg-tertiary" aria-label={`${dailyPercent.toFixed(1)}% daily usage used`}>
                <div className="h-full rounded-full bg-foreground transition-[width]" style={{ width: `${dailyPercent}%` }} />
              </div>
            </div>
            <div className="text-right">
              <span className="text-sm text-primary">{monthlyPercent.toFixed(1)}% of monthly usage used</span>
              <div className="mt-2 h-2 w-full overflow-hidden rounded-full bg-tertiary" aria-label={`${monthlyPercent.toFixed(1)}% monthly usage used`}>
                <div className="h-full rounded-full bg-foreground transition-[width]" style={{ width: `${monthlyPercent}%` }} />
              </div>
            </div>
          </div>
          {usageQuery.isError && <p className="mt-3 text-xs text-subtle">Unable to load usage.</p>}
          <div className="mt-3 flex items-center justify-between text-sm">
            <span className="text-primary">Daily Limit · {(usage?.daily_limit ?? 3_000_000).toLocaleString()} tokens</span>
            <span className="text-subtle">Resets {usage?.daily_reset_at ? new Date(usage.daily_reset_at).toLocaleString([], { month: "short", day: "numeric", hour: "numeric", minute: "2-digit" }) : "after first use + 1 day"}</span>
          </div>
          <div className="mt-2 flex items-center justify-between text-sm">
            <span className="text-primary">Monthly Limit · {(usage?.monthly_limit ?? 60_000_000).toLocaleString()} tokens</span>
            <span className="text-subtle">
              Resets {monthlyResetLabel}
            </span>
          </div>
        </div>
      </div>
    </main>
  );
}
