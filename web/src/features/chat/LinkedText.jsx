import { useMemo } from "react";
import { linkify } from "./linkify";

// Message text with its URLs rendered as links that open in a new tab.
export default function LinkedText({ text }) {
  const parts = useMemo(() => linkify(text), [text]);
  return parts.map((part, i) =>
    part.href ? (
      <a
        key={i}
        href={part.href}
        target="_blank"
        rel="noopener noreferrer"
        className="rounded-sm text-ok underline decoration-ok/40 underline-offset-2 outline-none transition-colors wrap-anywhere hover:decoration-ok focus-visible:ring-1 focus-visible:ring-ok/60"
      >
        {part.text}
      </a>
    ) : (
      part.text
    ),
  );
}
