// Splits message text into plain runs and web links. Joining every part's
// `text` gives back the input unchanged; link parts also carry an `href`.

// http(s):// or a bare www., not glued to a preceding word (and for www., not
// part of an email address, hostname or path), up to the next character that
// can't appear unescaped in a URL.
const CANDIDATE = /(?<![\p{L}\p{N}_])(?:https?:\/\/|(?<![@./-])www\.)[^\s<>"`“”«»，。、！？；：（）「」『』【】《》]+/giu;

const TRAILING_PUNCTUATION = new Set(".,!?:;'‘’…");
const OPENER_OF = { ")": "(", "]": "[", "}": "{" };

// Sentence punctuation and closing brackets belong to the prose around a link,
// unless the bracket closes one opened inside it (…/Foo_(bar), http://[::1]).
function trimEnd(url) {
  const unclosed = { "(": 0, "[": 0, "{": 0 };
  for (const c of url) {
    if (c in unclosed) unclosed[c]--;
    else if (c in OPENER_OF) unclosed[OPENER_OF[c]]++;
  }
  let end = url.length;
  while (end > 0) {
    const c = url[end - 1];
    const opener = OPENER_OF[c];
    if (opener && unclosed[opener] > 0) unclosed[opener]--;
    else if (!TRAILING_PUNCTUATION.has(c)) break;
    end--;
  }
  return url.slice(0, end);
}

function hrefFor(text) {
  const bare = /^www\./i.test(text);
  const href = bare ? "https://" + text : text;
  try {
    const { protocol, hostname } = new URL(href);
    if (protocol !== "http:" && protocol !== "https:") return null;
    // "www.something" alone is more likely prose than a site
    if (bare && hostname.split(".").filter(Boolean).length < 3) return null;
    return href;
  } catch {
    return null;
  }
}

export function linkify(body) {
  const parts = [];
  let plainFrom = 0;
  for (const match of body.matchAll(CANDIDATE)) {
    const text = trimEnd(match[0]);
    const href = hrefFor(text);
    if (!href) continue;
    if (match.index > plainFrom) parts.push({ text: body.slice(plainFrom, match.index) });
    parts.push({ text, href });
    plainFrom = match.index + text.length;
  }
  if (plainFrom < body.length) parts.push({ text: body.slice(plainFrom) });
  return parts;
}
