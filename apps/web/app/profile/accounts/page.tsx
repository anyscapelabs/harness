"use client";

import { useEffect, useRef } from "react";
import { useRouter } from "next/navigation";
import { useUser } from "@clerk/react";
import { IoChevronBackOutline, IoMailOutline } from "react-icons/io5";
import { FcGoogle } from "react-icons/fc";

import { useArrowScroll } from "@/hooks/use-arrow-scroll";
import { useProfile } from "@/hooks/use-auth";

export default function ProfileAccountsPage() {
  const router = useRouter();
  const profile = useProfile();
  const scrollRef = useRef<HTMLDivElement>(null);
  useArrowScroll(scrollRef);
  const { user } = useUser();

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        router.back();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [router]);

  const googleAccount = user?.externalAccounts?.find(
    (account) => account.provider === "google",
  );
  const email = googleAccount?.emailAddress ?? profile.email;

  return (
    <main
      aria-label="Accounts"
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
          <h1 className="text-2xl font-medium text-primary">Accounts</h1>
        </div>

        <div className="mt-4 rounded-2xl bg-secondary p-5">
          <div className="flex items-center gap-3 px-3 py-2">
            <span className="flex h-11 w-11 shrink-0 items-center justify-center rounded-full border border-[var(--bg-quaternary)] bg-tertiary">
              {googleAccount ? (
                <FcGoogle size={22} />
              ) : (
                <IoMailOutline size={20} className="text-primary" />
              )}
            </span>
            <span className="min-w-0 truncate text-sm text-primary">{email}</span>
          </div>
        </div>
      </div>
    </main>
  );
}
