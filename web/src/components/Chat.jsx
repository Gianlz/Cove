import { useEffect, useLayoutEffect, useRef } from "react";
import { api } from "../api";
import Message from "./Message";
import { IconHash, IconMessageSquare, IconPaperclip, IconPhone, IconX } from "./icons";

const MAX_BODY = 2000;
const MAX_IMAGE = 25 * 1024 * 1024;
const MAX_FILE = 2 * 1024 * 1024 * 1024;

function dayKey(ms) {
  const d = new Date(ms);
  return d.getFullYear() * 10000 + (d.getMonth() + 1) * 100 + d.getDate();
}

function dayLabel(ms) {
  const today = new Date();
  const yesterday = new Date();
  yesterday.setDate(today.getDate() - 1);
  if (dayKey(ms) === dayKey(today.getTime())) return "Today";
  if (dayKey(ms) === dayKey(yesterday.getTime())) return "Yesterday";
  return new Date(ms).toLocaleDateString([], { weekday: "long", month: "long", day: "numeric" });
}

function typingLabel(typists) {
  if (typists.length === 1) return `${typists[0]} is typing…`;
  if (typists.length === 2) return `${typists[0]} and ${typists[1]} are typing…`;
  if (typists.length > 2) return `${typists.slice(0, 2).join(", ")} and ${typists.length - 2} others are typing…`;
  return "";
}

export default function Chat({
  userID,
  friends,
  channel,
  messages,
  history,
  onLoadHistory,
  draft,
  onDraftChange,
  typing,
  connected,
  callActive,
  callMembers,
  inOtherCall,
  onSend,
  onJoinCall,
  onOpenLightbox,
}) {
  const { text, pending, uploading } = draft;
  const fileInput = useRef(null);
  const taRef = useRef(null);
  const scrollRef = useRef(null);
  const atBottom = useRef(true);
  const olderHeight = useRef(null);
  const lastTypingAt = useRef(0);
  const newestID = messages.at(-1)?.id;

  useLayoutEffect(() => {
    const view = scrollRef.current;
    if (view && atBottom.current) view.scrollTop = view.scrollHeight;
  }, [newestID]);

  useLayoutEffect(() => {
    if (!history?.loading && olderHeight.current !== null) {
      const view = scrollRef.current;
      if (view) view.scrollTop = view.scrollHeight - olderHeight.current;
      olderHeight.current = null;
    }
  }, [history?.loading]);

  // grow the composer with the text, capped at the CSS max-h
  useEffect(() => {
    const el = taRef.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = Math.min(el.scrollHeight, 160) + "px";
  }, [text]);

  function pickFile() {
    const file = fileInput.current.files[0];
    fileInput.current.value = "";
    if (!file) return;
    const max = file.type.startsWith("image/") ? MAX_IMAGE : MAX_FILE;
    if (file.size > max) {
      alert(`File too large (max ${max >= MAX_FILE ? "2 GB" : "25 MB"} for this type)`);
      return;
    }
    onDraftChange({ pending: { file } });
  }

  async function send() {
    const body = text.trim();
    if ((!body && !pending) || uploading) return;
    let blob = null;
    if (pending) {
      onDraftChange({ uploading: true });
      try {
        const form = new FormData();
        form.append("file", pending.file);
        blob = await api("/api/upload", { method: "POST", form });
      } catch (e) {
        alert(e.message);
        onDraftChange({ uploading: false });
        return;
      }
    }
    onSend({ type: "message", channel_id: channel.id, body, ...(blob ? { blob } : {}) });
    onDraftChange({ text: "", pending: null, uploading: false });
    lastTypingAt.current = 0;
  }

  function onKeyDown(e) {
    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault();
      send();
    }
  }

  // pulse "typing" to the node at most once per 4s while the composer is busy;
  // receivers TTL the indicator 6s, so pausing fades it out on its own
  function onText(e) {
    const v = e.target.value;
    onDraftChange({ text: v });
    const now = Date.now();
    if (connected && v.trim() && now - lastTypingAt.current > 4000) {
      lastTypingAt.current = now;
      onSend({ type: "typing", channel_id: channel.id });
    }
  }

  const typists = Object.values(typing).map((e) => e.name);

  const partner = channel.kind === "dm" ? friends.find((f) => f.id === channel.peer?.id) : null;
  const title = channel.kind === "dm" ? partner?.name || channel.peer?.name || "direct message" : channel.name;

  return (
    <>
      <header className="flex items-center gap-3 border-b border-white/[0.06] bg-ink/85 px-5 py-3 backdrop-blur">
        <h2 className="flex min-w-0 items-center gap-2 truncate font-semibold text-bright">
          {channel.kind !== "dm" && <IconHash className="h-4 w-4 shrink-0 text-mute" />}
          <span className="truncate">{title}</span>
        </h2>
        {callMembers > 0 && (
          <span className="flex shrink-0 items-center gap-1 rounded-full border border-ok/25 bg-ok/10 px-2 py-0.5 font-ui text-xs text-ok">
            <IconPhone className="h-3 w-3" />
            {callMembers} in call
          </span>
        )}
        <div className="flex-1" />
        {!callActive && (
          <button
            onClick={onJoinCall}
            disabled={!connected || inOtherCall}
            className="flex h-8 shrink-0 items-center gap-2 rounded-full border border-ok/30 px-4 font-ui text-sm text-ok transition hover:bg-ok/10 active:scale-[0.97] disabled:cursor-not-allowed disabled:opacity-40"
            title={inOtherCall ? "Leave your current call first" : connected ? "Start or join a call in this channel" : "Connect first"}
          >
            <IconPhone className="h-4 w-4" />
            {callMembers ? "Join call" : "Call"}
          </button>
        )}
      </header>

      <div
        ref={scrollRef}
        className="flex-1 overflow-y-auto px-5 py-4"
        onScroll={(e) => {
          const view = e.currentTarget;
          atBottom.current = view.scrollHeight - view.clientHeight - view.scrollTop < 40;
        }}
      >
        {(history?.more || history?.error) && (
          <div className="text-center">
            {history.error && <p role="alert" className="text-xs text-bad">{history.error}</p>}
            <button
              disabled={history.loading}
              className="rounded-lg px-3 py-1 text-xs text-mute hover:bg-pop hover:text-bright disabled:opacity-50"
              onClick={() => {
                const view = scrollRef.current;
                if (history.oldest) olderHeight.current = view.scrollHeight - view.scrollTop;
                onLoadHistory(history.oldest);
              }}
            >
              {history.loading ? "Loading…" : history.error ? "Retry history" : "Load older messages"}
            </button>
          </div>
        )}
        {messages.length === 0 ? (
          <div className="fade-in flex min-h-[60%] flex-col items-center justify-center gap-4 text-center">
            <div className="flex h-12 w-12 items-center justify-center rounded-xl border border-line bg-card text-dim">
              {channel.kind === "dm" ? <IconMessageSquare className="h-5 w-5" /> : <IconHash className="h-5 w-5" />}
            </div>
            <p className="text-sm text-mute">
              {channel.kind === "dm"
                ? `This is the beginning of your direct message with ${title}.`
                : `This is the start of #${title}.`}
            </p>
            <p className="text-sm text-faint">Say hi.</p>
          </div>
        ) : (
          messages.map((m, i) => {
            const prev = messages[i - 1];
            const newDay = !prev || dayKey(prev.created_at) !== dayKey(m.created_at);
            const grouped =
              !newDay &&
              prev.sender_id === m.sender_id &&
              m.created_at - prev.created_at < 5 * 60 * 1000 &&
              !prev.blob &&
              !m.blob;
            return (
              <div key={m.id}>
                {newDay && (
                  <div className="my-5 flex items-center gap-3" role="separator">
                    <div className="h-px flex-1 bg-white/[0.08]" />
                    <span className="font-ui text-xs font-semibold uppercase tracking-widest text-mute">
                      {dayLabel(m.created_at)}
                    </span>
                    <div className="h-px flex-1 bg-white/[0.08]" />
                  </div>
                )}
                <Message
                  msg={m}
                  isOwn={m.sender_id === userID}
                  peerAddr={m.blob ? friends.find((f) => f.id === m.sender_id)?.addr : undefined}
                  grouped={grouped}
                  onOpenLightbox={onOpenLightbox}
                />
              </div>
            );
          })
        )}
      </div>

      {/* fixed height: the composer never jumps when the indicator appears */}
      <div aria-live="polite" className="h-5 shrink-0 truncate px-5 font-ui text-xs text-mute">
        {typingLabel(typists)}
      </div>

      <div className="px-5 pb-5">
        {pending && (
          <div className="msg-in mb-2 flex items-center gap-2 rounded-lg border border-line bg-pop px-3 py-2 text-sm text-dim">
            <IconPaperclip className="h-4 w-4 shrink-0 text-mute" />
            <span className="truncate">
              <span className="text-txt">{pending.file.name}</span>
            </span>
            <span className="shrink-0 font-ui text-xs text-mute">({(pending.file.size / 1024 / 1024).toFixed(1)} MB)</span>
            <div className="flex-1" />
            <button
              onClick={() => onDraftChange({ pending: null })}
              disabled={uploading}
              aria-label="Remove attachment"
              className="flex h-6 w-6 shrink-0 items-center justify-center rounded text-mute transition hover:text-bright"
            >
              <IconX className="h-4 w-4" />
            </button>
          </div>
        )}
        <div className="flex items-center gap-2 rounded-xl border border-line bg-card px-3 py-2 transition-colors duration-200 focus-within:border-[rgba(232,232,230,0.2)]">
          <button
            onClick={() => fileInput.current.click()}
            disabled={uploading}
            title="Attach image or file"
            aria-label="Attach image or file"
            className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-mute transition hover:bg-white/[0.06] hover:text-bright"
          >
            <IconPaperclip className="h-5 w-5" />
          </button>
          <input ref={fileInput} type="file" className="hidden" onChange={pickFile} />
          <textarea
            ref={taRef}
            rows={1}
            value={text}
            maxLength={MAX_BODY}
            readOnly={uploading}
            onChange={onText}
            onKeyDown={onKeyDown}
            placeholder={`Message ${channel.kind === "dm" ? title : "#" + title}`}
            aria-label="Message input"
            className="max-h-40 min-w-0 flex-1 resize-none bg-transparent py-1 text-txt leading-6 outline-none placeholder:text-mute"
          />
          <button
            onClick={send}
            disabled={uploading || (!text.trim() && !pending)}
            className="h-10 shrink-0 rounded-lg bg-txt px-4 font-ui text-sm font-semibold text-deep transition hover:bg-bright active:scale-[0.97] disabled:cursor-not-allowed disabled:opacity-40"
          >
            {uploading ? "Uploading…" : "Send"}
          </button>
        </div>
      </div>
    </>
  );
}
