"use client";

import { useEffect, useRef, useState } from "react";
import { useRouter } from "next/navigation";
import {
  IoCheckmarkOutline,
  IoChevronBackOutline,
  IoDesktopOutline,
  IoMoonOutline,
  IoSunnyOutline,
} from "react-icons/io5";

import { useArrowScroll } from "@/hooks/use-arrow-scroll";

type AppearanceTheme = "light" | "dark" | "system";

const STORAGE_KEY = "appearance-theme";

const options: { value: AppearanceTheme; label: string; icon: typeof IoSunnyOutline }[] = [
  { value: "light", label: "Light", icon: IoSunnyOutline },
  { value: "dark", label: "Dark", icon: IoMoonOutline },
  { value: "system", label: "System", icon: IoDesktopOutline },
];

function applyTheme(theme: AppearanceTheme) {
  const prefersDark = window.matchMedia("(prefers-color-scheme: dark)").matches;
  const dark = theme === "dark" ? true : theme === "light" ? false : prefersDark;
  document.documentElement.classList.toggle("dark", dark);
}

export default function ProfileAppearancePage() {
  const router = useRouter();
  const scrollRef = useRef<HTMLDivElement>(null);
  useArrowScroll(scrollRef);
  const [theme, setTheme] = useState<AppearanceTheme>("system");

  useEffect(() => {
    const stored = window.localStorage.getItem(STORAGE_KEY);
    if (stored !== "light" && stored !== "dark" && stored !== "system") {
      return;
    }
    const frame = window.requestAnimationFrame(() => setTheme(stored));
    return () => window.cancelAnimationFrame(frame);
  }, []);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        router.back();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [router]);

  const selectTheme = (value: AppearanceTheme) => {
    setTheme(value);
    window.localStorage.setItem(STORAGE_KEY, value);
    applyTheme(value);
  };

  return (
    <main
      aria-label="Appearance"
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
          <h1 className="text-2xl font-medium text-primary">Appearance</h1>
        </div>

        <div className="mt-4 rounded-2xl bg-secondary p-5">
          {options.map((option, index) => {
            const Icon = option.icon;
            const selected = theme === option.value;
            return (
              <div key={option.value}>
                {index > 0 && (
                  <div className="my-3 border-t border-[var(--bg-quaternary)]" />
                )}
                <button
                  type="button"
                  aria-pressed={selected}
                  onClick={() => selectTheme(option.value)}
                  className="flex w-full cursor-pointer items-center justify-between px-3 py-2"
                >
                  <span className="flex items-center gap-3">
                    <Icon size={18} className="shrink-0 text-subtle" />
                    <span className="text-sm text-primary">{option.label}</span>
                  </span>
                  {selected && (
                    <IoCheckmarkOutline size={18} className="text-primary" />
                  )}
                </button>
              </div>
            );
          })}
        </div>
      </div>
    </main>
  );
}
