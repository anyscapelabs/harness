"use client";

import { useEffect, useRef, type ReactNode } from "react";
import { useRouter } from "next/navigation";
import { IoChevronBackOutline } from "react-icons/io5";

import { IosSpinner } from "@/components/ios-spinner";
import { useArrowScroll } from "@/hooks/use-arrow-scroll";
import type { ContactStatus } from "@/lib/auth-types";

export const defaultContact: ContactStatus = {
  phone: "",
  phone_verified: false,
  call_consent: false,
  call_enabled: false,
  whatsapp: "",
  whatsapp_opted_in: false,
  whatsapp_consent: false,
  whatsapp_pending: false,
  timezone: "Africa/Johannesburg",
  quiet_hours_start: "22:00",
  quiet_hours_end: "07:00",
  calls_available: false,
  whatsapp_available: false,
};

export function ContactLoading() {
  return (
    <main className="fixed inset-0 z-50 flex items-center justify-center bg-primary/60 backdrop-blur-md">
      <IosSpinner size={22} className="text-subtle" />
    </main>
  );
}

export function ContactShell({
  title,
  backLabel,
  children,
}: {
  title: string;
  backLabel: string;
  children: ReactNode;
}) {
  const router = useRouter();
  const scrollRef = useRef<HTMLDivElement>(null);
  useArrowScroll(scrollRef);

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
      aria-label={title}
      className="fixed inset-0 z-50 flex justify-center overflow-y-auto bg-primary/60 p-4 backdrop-blur-md [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
    >
      <div
        ref={scrollRef}
        className="mt-6 max-h-full w-full max-w-xl overflow-y-auto pb-6 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
      >
        <div className="flex items-center gap-3">
          <button
            type="button"
            aria-label={backLabel}
            onClick={() => router.back()}
            className="shrink-0 cursor-pointer rounded-full border border-[var(--bg-quaternary)] p-2 text-primary"
          >
            <IoChevronBackOutline size={20} />
          </button>
          <h1 className="text-2xl font-medium text-primary">{title}</h1>
        </div>
        {children}
      </div>
    </main>
  );
}
