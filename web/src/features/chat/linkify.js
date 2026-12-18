// Splits message text into plain runs and web links. Joining every part's
// `text` gives back the input unchanged; link parts also carry an `href`.

// What can follow the start of a link, up to the next character that can't
// appear unescaped in a URL.
const URL_CHAR = String.raw`[^\s<>"\x60“”«»，。、！？；：（）「」『』【】《》]`;
const LABEL = String.raw`[\p{L}\p{N}](?:[\p{L}\p{N}-]{0,61}[\p{L}\p{N}])?`;

const CANDIDATE = new RegExp(
  [
    // http(s):// or www., not glued to a preceding word (and for www., not part
    // of an email address, hostname or path)
    String.raw`(?<![\p{L}\p{N}_])(?:https?:\/\/|(?<![@./-])www\.)${URL_CHAR}+`,
    // a bare domain (google.com, gov.br/x), again not part of an email address
    // or path; whether it really is a site is decided by its TLD, in hrefFor
    String.raw`(?<![\p{L}\p{N}_@./\\-])(?:${LABEL}\.)+[a-z]{2,}(?![\p{L}\p{N}_@-])(?::\d+)?(?:[/?#]${URL_CHAR}*)?`,
  ].join("|"),
  "giu",
);

const words = (list) => new Set(list.split(" "));
// TLDs that make a bare domain a link on their own.
const COMMON_TLDS = words(
  "com net org edu gov info io dev app ai gg co tv xyz br pt uk ca au fr jp ly fm gl site online tech store cloud shop blog wiki link page",
);
// TLDs that are also file extensions (README.md, build.sh) or everyday words
// (a missing space in "bom.de"): a link only when a path follows, as in bun.sh/docs.
const PATH_ONLY_TLDS = words("md sh py rs pl cc zip mov me be to it de es se no in is at us ch nl ru eu");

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

function isBareSite(text) {
  const [, host, rest] = text.match(/^([^/:?#]+)(.*)$/);
  // Case-sensitive on purpose: "done.Now" is a missing space, not a domain.
  const tld = host.slice(host.lastIndexOf(".") + 1);
  return COMMON_TLDS.has(tld) || (PATH_ONLY_TLDS.has(tld) && /^(?::\d+)?\//.test(rest));
}

function hrefFor(text) {
  const www = /^www\./i.test(text);
  const scheme = /^https?:\/\//i.test(text);
  if (!www && !scheme && !isBareSite(text)) return null;
  const href = scheme ? text : "https://" + text;
  try {
    const { protocol, hostname } = new URL(href);
    if (protocol !== "http:" && protocol !== "https:") return null;
    // "www.something" alone is more likely prose than a site
    if (www && hostname.split(".").filter(Boolean).length < 3) return null;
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
