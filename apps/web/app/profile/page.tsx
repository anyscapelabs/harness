"use client";

import { useEffect, useRef } from "react";
import { useRouter } from "next/navigation";
import {
  IoCallOutline,
  IoChevronForwardOutline,
  IoCloseOutline,
  IoColorPaletteOutline,
  IoInformationCircleOutline,
  IoLockClosedOutline,
  IoLogOutOutline,
  IoPaperPlaneOutline,
  IoPeopleOutline,
  IoPersonOutline,
} from "react-icons/io5";

import { useAuth } from "@clerk/react";

import { useArrowScroll } from "@/hooks/use-arrow-scroll";
import { useProfile } from "@/hooks/use-auth";

export default function ProfilePage() {
  const router = useRouter();
  const profile = useProfile();
  const { signOut } = useAuth({ treatPendingAsSignedOut: false });
  const scrollRef = useRef<HTMLDivElement>(null);
  useArrowScroll(scrollRef);

  const handleSignOut = async () => {
    await signOut();
    router.push("/auth");
  };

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
      className="fixed inset-0 z-50 flex items-center justify-center overflow-y-auto bg-primary/60 p-4 backdrop-blur-md [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
    >
      <button
        type="button"
        aria-label="Close profile"
        onClick={() => router.back()}
        className="absolute top-4 right-4 cursor-pointer rounded-full border border-[var(--bg-quaternary)] p-2 text-primary"
      >
        <IoCloseOutline size={20} />
      </button>
      <div
        ref={scrollRef}
        className="mx-auto max-h-full w-full max-w-xl overflow-y-auto pt-8 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
        onClick={(event) => event.stopPropagation()}
      >
        <div className="flex items-center gap-3">
          {profile.imageUrl ? (
            // eslint-disable-next-line @next/next/no-img-element
            <img
              src={profile.imageUrl}
              alt={profile.label}
              className="h-12 w-12 shrink-0 rounded-full object-cover"
            />
          ) : (
            <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-secondary text-sm font-medium text-primary">
              {profile.initials}
            </span>
          )}
          <div className="min-w-0">
            <h1 className="text-2xl font-medium text-primary">{profile.label}</h1>
            <p className="truncate text-sm text-subtle">{profile.email}</p>
          </div>
        </div>
        <div className="mt-4 rounded-2xl bg-secondary p-5">
          <div className="flex items-center justify-between">
            <div className="flex items-baseline gap-2">
              <span className="text-base font-medium text-primary">Harness</span>
              <span className="font-mono text-sm text-subtle">Beta</span>
            </div>
            <span className="rounded-full bg-foreground px-3 py-1 text-xs font-medium text-background">
              Beta
            </span>
          </div>
          <div className="my-4 border-t border-[var(--bg-quaternary)]" />
          <button
            type="button"
            onClick={() => router.push("/profile/usage-and-plan")}
            className="flex w-full cursor-pointer items-center justify-between text-sm font-medium text-primary"
          >
            <span>Usage and plan</span>
            <IoChevronForwardOutline size={18} className="text-subtle" />
          </button>
        </div>
        <div className="mt-4 rounded-2xl bg-secondary p-5">
          <div
            onClick={() => router.push("/profile/profile")}
            className="flex cursor-pointer items-center justify-between px-3 py-2"
          >
            <div className="flex items-center gap-3">
              <IoPersonOutline size={18} className="shrink-0 text-subtle" />
              <span className="text-sm text-primary">Profile</span>
            </div>
            <IoChevronForwardOutline size={18} className="text-subtle" />
          </div>
          <div className="my-3 border-t border-[var(--bg-quaternary)]" />
          <div
            onClick={() => router.push("/profile/accounts")}
            className="flex cursor-pointer items-center justify-between px-3 py-2"
          >
            <div className="flex items-center gap-3">
              <IoPeopleOutline size={18} className="shrink-0 text-subtle" />
              <span className="text-sm text-primary">Accounts</span>
            </div>
            <IoChevronForwardOutline size={18} className="text-subtle" />
          </div>
          <div className="my-3 border-t border-[var(--bg-quaternary)]" />
          <div
            onClick={() => router.push("/profile/appearance")}
            className="flex cursor-pointer items-center justify-between px-3 py-2"
          >
            <div className="flex items-center gap-3">
              <IoColorPaletteOutline size={18} className="shrink-0 text-subtle" />
              <span className="text-sm text-primary">Appearance</span>
            </div>
            <IoChevronForwardOutline size={18} className="text-subtle" />
          </div>
          <div className="my-3 border-t border-[var(--bg-quaternary)]" />
          <div
            onClick={() => router.push("/profile/contact")}
            className="flex cursor-pointer items-center justify-between px-3 py-2"
          >
            <div className="flex items-center gap-3">
              <IoCallOutline size={18} className="shrink-0 text-subtle" />
              <span className="text-sm text-primary">Contact settings</span>
            </div>
            <IoChevronForwardOutline size={18} className="text-subtle" />
          </div>
        </div>
        <div className="mt-4 rounded-2xl bg-secondary p-5">
          <div className="flex cursor-pointer items-center justify-between px-3 py-2">
            <div className="flex items-center gap-3">
              <IoLockClosedOutline size={18} className="shrink-0 text-subtle" />
              <span className="text-sm text-primary">Security</span>
            </div>
            <IoChevronForwardOutline size={18} className="text-subtle" />
          </div>
          <div className="my-3 border-t border-[var(--bg-quaternary)]" />
          <div className="flex cursor-pointer items-center justify-between px-3 py-2">
            <div className="flex items-center gap-3">
              <IoPaperPlaneOutline size={18} className="shrink-0 text-subtle" />
              <span className="text-sm text-primary">Submit feedback</span>
            </div>
            <IoChevronForwardOutline size={18} className="text-subtle" />
          </div>
          <div className="my-3 border-t border-[var(--bg-quaternary)]" />
          <div className="flex cursor-pointer items-center justify-between px-3 py-2">
            <div className="flex items-center gap-3">
              <IoInformationCircleOutline size={18} className="shrink-0 text-subtle" />
              <span className="text-sm text-primary">About</span>
            </div>
            <IoChevronForwardOutline size={18} className="text-subtle" />
          </div>
        </div>
        <div className="mt-4 rounded-2xl bg-secondary p-5">
          <div
            onClick={() => void handleSignOut()}
            className="flex cursor-pointer items-center gap-3 px-3 py-2"
          >
            <IoLogOutOutline size={18} className="shrink-0 text-accent-danger" />
            <span className="text-sm text-accent-danger">Sign out</span>
          </div>
        </div>
      </div>
    </main>
  );
}
