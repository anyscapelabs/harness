"use client";

import { useMemo } from "react";
import {
  IoDocumentTextOutline,
  IoImageOutline,
  IoLinkOutline,
} from "react-icons/io5";

import { IosSpinner } from "@/components/ios-spinner";

// Uploaded files are stored inside message content as compact markers so the
// attachment chip survives reloads, while the user never sees a raw URL:
//   [file: <name> | <url>]
// Older messages used plain-text forms; they are parsed here too so history
// renders the same chip instead of leaking URLs into the bubble.

export type ContentSegment =
  | { type: "text"; value: string }
  | { type: "file"; name: string; url?: string };

const fileMarkerRe = /\[file:\s*([^\]|]+?)\s*\|\s*([^\]]+?)\s*\]/g;
const legacyFileRe = /\[Uploaded file:\s*([^(]+?)\s*\((https?:\/\/[^\s)]+)\)\]/g;
const legacyLogoRe = /\[Uploaded logo:\s*(\S+?)\s*\]/g;
const bareURLRe = /https?:\/\/[^\s<>()\[\]{}"']+/g;

export function parseMessageContent(content: string): ContentSegment[] {
  type Match = { start: number; end: number; name: string; url?: string };
  const matches: Match[] = [];

  fileMarkerRe.lastIndex = 0;
  for (let m = fileMarkerRe.exec(content); m; m = fileMarkerRe.exec(content)) {
    matches.push({
      start: m.index,
      end: m.index + m[0].length,
      name: m[1].trim(),
      url: m[2].trim(),
    });
  }
  legacyFileRe.lastIndex = 0;
  for (let m = legacyFileRe.exec(content); m; m = legacyFileRe.exec(content)) {
    matches.push({
      start: m.index,
      end: m.index + m[0].length,
      name: m[1].trim(),
      url: m[2].trim(),
    });
  }
  legacyLogoRe.lastIndex = 0;
  for (let m = legacyLogoRe.exec(content); m; m = legacyLogoRe.exec(content)) {
    matches.push({
      start: m.index,
      end: m.index + m[0].length,
      name: "Business logo",
      url: m[1].trim(),
    });
  }

  matches.sort((a, b) => a.start - b.start);
  const segments: ContentSegment[] = [];
  const pushText = (value: string) => {
    if (!value) {
      return;
    }
    // Bare URLs inside text become link chips too, so a URL never shows as
    // plain text in the bubble.
    let cursor = 0;
    bareURLRe.lastIndex = 0;
    for (
      let m = bareURLRe.exec(value);
      m;
      m = bareURLRe.exec(value)
    ) {
      const before = value.slice(cursor, m.index);
      if (before) {
        const last = segments[segments.length - 1];
        if (last?.type === "text") {
          last.value += before;
        } else {
          segments.push({ type: "text", value: before });
        }
      }
      segments.push({ type: "file", name: urlChipLabel(m[0]), url: m[0] });
      cursor = m.index + m[0].length;
    }
    const rest = value.slice(cursor);
    if (!rest) {
      return;
    }
    const last = segments[segments.length - 1];
    if (last?.type === "text") {
      last.value += rest;
    } else {
      segments.push({ type: "text", value: rest });
    }
  };
  let cursor = 0;
  for (const match of matches) {
    if (match.start < cursor) {
      continue;
    }
    pushText(content.slice(cursor, match.start));
    segments.push({ type: "file", name: match.name, url: match.url });
    cursor = match.end;
  }
  pushText(content.slice(cursor));
  return segments;
}

// urlChipLabel shortens a URL for chip display: host plus a trimmed tail.
function urlChipLabel(rawURL: string): string {
  let label = rawURL.replace(/^https?:\/\//, "").replace(/\/+$/, "");
  try {
    const parsed = new URL(rawURL);
    const tail = parsed.pathname.split("/").filter(Boolean).pop() || "";
    const tailClean = decodeURIComponent(tail).replace(/\.[a-z0-9]{1,5}$/i, "");
    label = tailClean
      ? `${parsed.hostname} · ${tailClean}`
      : parsed.hostname;
  } catch {
    // keep the stripped raw URL
  }
  return label.length > 42 ? `${label.slice(0, 42)}…` : label;
}

export function AttachmentChip({
  name,
  url,
  uploading = false,
}: {
  name: string;
  url?: string;
  uploading?: boolean;
}) {
  const isImage = /\.(png|jpe?g|gif|webp|svg)$/i.test(name);
  const looksLikeFile = /\.(pdf|csv|txt|docx?|xlsx?|md|log|tsv|json)$/i.test(name) || isImage;
  const Icon = isImage
    ? IoImageOutline
    : looksLikeFile
      ? IoDocumentTextOutline
      : IoLinkOutline;
  const className =
    "my-0.5 inline-flex max-w-full items-center gap-1.5 rounded-full bg-secondary px-2.5 py-1 text-xs text-primary align-middle";
  const body = (
    <>
      <Icon size={13} className="shrink-0" aria-hidden="true" />
      <span className="max-w-44 truncate">{name || "Attachment"}</span>
      {uploading && (
        <IosSpinner size={10} className="text-subtle" label="Uploading file" />
      )}
    </>
  );
  if (url && !uploading) {
    return (
      <a
        href={url}
        target="_blank"
        rel="noopener noreferrer"
        className={`${className} cursor-pointer transition-opacity hover:opacity-80`}
        title={name}
      >
        {body}
      </a>
    );
  }
  return (
    <span className={className} title={name}>
      {body}
    </span>
  );
}

// MessageContent renders bubble text plus attachment chips in place of file
// markers, so a URL never appears as message text.
export function MessageContent({ content }: { content: string }) {
  const segments = useMemo(() => parseMessageContent(content), [content]);
  return (
    <>
      {segments.map((segment, index) =>
        segment.type === "file" ? (
          <AttachmentChip
            key={index}
            name={segment.name}
            url={segment.url}
          />
        ) : (
          <span key={index}>{segment.value}</span>
        ),
      )}
    </>
  );
}
