"use client";

import { useEffect, type RefObject } from "react";

export function useArrowScroll(
  ref: RefObject<HTMLElement | null>,
  step = 120,
) {
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (
        event.key !== "ArrowDown" &&
        event.key !== "ArrowUp" &&
        event.key !== "PageDown" &&
        event.key !== "PageUp"
      ) {
        return;
      }
      const target = event.target as HTMLElement | null;
      if (
        target &&
        (target.tagName === "INPUT" ||
          target.tagName === "TEXTAREA" ||
          target.tagName === "SELECT" ||
          target.isContentEditable)
      ) {
        return;
      }
      const element = ref.current;
      if (!element) {
        return;
      }
      event.preventDefault();
      const delta =
        event.key === "ArrowDown"
          ? step
          : event.key === "ArrowUp"
            ? -step
            : event.key === "PageDown"
              ? element.clientHeight * 0.9
              : -element.clientHeight * 0.9;
      element.scrollBy({ top: delta, behavior: "smooth" });
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [ref, step]);
}
