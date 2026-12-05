"use client";

import { CiClock1 } from "react-icons/ci";
import {
  IoAtOutline,
  IoChatbubblesOutline,
  IoFileTrayOutline,
} from "react-icons/io5";
import { usePathname, useRouter } from "next/navigation";

import { useProfile } from "@/hooks/use-auth";

export function Sidebar() {
  const profile = useProfile();
  const router = useRouter();
  const pathname = usePathname();

  const isChat = pathname === "/chat";
  const isPlugin = pathname.startsWith("/chat/plugin");
  const isInbox = pathname.startsWith("/inbox");
  const isRoutines = pathname.startsWith("/routines");

  const itemClass = (active: boolean) =>
    `flex h-10 w-10 cursor-pointer items-center justify-center rounded-xl transition-colors ${
      active ? "bg-secondary text-primary" : "text-primary hover:bg-secondary"
    }`;

  return (
    <aside className="flex w-14 shrink-0 flex-col items-center gap-2 bg-tertiary py-4">
      <div className="group relative">
        <button
          type="button"
          aria-label="Chat"
          aria-current={isChat ? "page" : undefined}
          className={itemClass(isChat)}
          onClick={() => router.push("/chat")}
        >
          <IoChatbubblesOutline size={22} />
        </button>
        <span className="pointer-events-none absolute left-full top-1/2 z-20 ml-2 -translate-y-1/2 whitespace-nowrap rounded-lg bg-secondary px-2 py-1 text-xs text-primary opacity-0 shadow-lg transition-opacity group-hover:opacity-100">
          Chat
        </span>
      </div>
      <div className="group relative">
        <button
          type="button"
          aria-label="Plugin"
          aria-current={isPlugin ? "page" : undefined}
          className={itemClass(isPlugin)}
          onClick={() => router.push("/chat/plugin")}
        >
          <IoAtOutline size={22} />
        </button>
        <span className="pointer-events-none absolute left-full top-1/2 z-20 ml-2 -translate-y-1/2 whitespace-nowrap rounded-lg bg-secondary px-2 py-1 text-xs text-primary opacity-0 shadow-lg transition-opacity group-hover:opacity-100">
          Plugin
        </span>
      </div>
      <div className="group relative">
        <button
          type="button"
          aria-label="Inbox"
          aria-current={isInbox ? "page" : undefined}
          className={itemClass(isInbox)}
          onClick={() => router.push("/inbox")}
        >
          <IoFileTrayOutline size={22} />
        </button>
        <span className="pointer-events-none absolute left-full top-1/2 z-20 ml-2 -translate-y-1/2 whitespace-nowrap rounded-lg bg-secondary px-2 py-1 text-xs text-primary opacity-0 shadow-lg transition-opacity group-hover:opacity-100">
          Inbox
        </span>
      </div>
      <div className="group relative">
        <button
          type="button"
          aria-label="Routines"
          aria-current={isRoutines ? "page" : undefined}
          className={itemClass(isRoutines)}
          onClick={() => router.push("/routines")}
        >
          <CiClock1 size={22} />
        </button>
        <span className="pointer-events-none absolute left-full top-1/2 z-20 ml-2 -translate-y-1/2 whitespace-nowrap rounded-lg bg-secondary px-2 py-1 text-xs text-primary opacity-0 shadow-lg transition-opacity group-hover:opacity-100">
          Routines
        </span>
      </div>
      <div className="group relative mt-auto">
        <button
          type="button"
          aria-label={`${profile.label} profile`}
          aria-current={pathname.startsWith("/profile") ? "page" : undefined}
          onClick={() => router.push("/profile")}
          className="flex h-9 w-9 cursor-pointer items-center justify-center overflow-hidden rounded-full bg-secondary text-xs font-medium text-primary"
        >
          {profile.imageUrl ? (
            // eslint-disable-next-line @next/next/no-img-element
            <img
              src={profile.imageUrl}
              alt={profile.label}
              className="h-full w-full object-cover"
            />
          ) : (
            profile.initials
          )}
        </button>
        <span className="pointer-events-none absolute left-full top-1/2 z-20 ml-2 -translate-y-1/2 whitespace-nowrap rounded-lg bg-secondary px-2 py-1 text-xs text-primary opacity-0 shadow-lg transition-opacity group-hover:opacity-100">
          {profile.label}
        </span>
      </div>
    </aside>
  );
}
