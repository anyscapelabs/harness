"use client";

import { useEffect, useRef } from "react";
import { useRouter } from "next/navigation";
import { IoChevronBackOutline } from "react-icons/io5";

import { useArrowScroll } from "@/hooks/use-arrow-scroll";
import { useProfile } from "@/hooks/use-auth";

export default function ProfileDetailsPage() {
  const router = useRouter();
  const profile = useProfile();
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
      aria-label="Profile"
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
          <h1 className="text-2xl font-medium text-primary">Profile</h1>
        </div>

        <div className="mt-4 rounded-2xl bg-secondary p-5">
          <div className="flex items-center gap-3">
            {profile.imageUrl ? (
              // eslint-disable-next-line @next/next/no-img-element
              <img
                src={profile.imageUrl}
                alt={profile.label}
                className="h-14 w-14 shrink-0 rounded-full object-cover"
              />
            ) : (
              <span className="flex h-14 w-14 shrink-0 items-center justify-center rounded-full bg-tertiary text-base font-medium text-primary">
                {profile.initials}
              </span>
            )}
            <div className="min-w-0">
              <p className="truncate text-lg font-medium text-primary">
                {profile.label}
              </p>
              <p className="truncate text-sm text-subtle">{profile.email}</p>
            </div>
          </div>

          <div className="my-4 border-t border-[var(--bg-quaternary)]" />

          <div className="flex flex-col gap-3">
            <div className="flex items-center justify-between px-3 py-2">
              <span className="text-sm text-subtle">Name</span>
              <span className="text-sm text-primary">
                {profile.fullName || profile.label}
              </span>
            </div>
            <div className="flex items-center justify-between px-3 py-2">
              <span className="text-sm text-subtle">Email</span>
              <span className="truncate text-sm text-primary">
                {profile.email || "—"}
              </span>
            </div>
          </div>
        </div>
      </div>
    </main>
  );
}
