"use client";

import { useMemo } from "react";
import { IoDocumentTextOutline, IoImageOutline } from "react-icons/io5";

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
    const last = segments[segments.length - 1];
    if (last?.type === "text") {
      last.value += value;
    } else {
      segments.push({ type: "text", value });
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
  const Icon = isImage ? IoImageOutline : IoDocumentTextOutline;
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
