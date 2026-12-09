import { useEffect, useRef, useState } from "react";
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

export default function Chat({
  me,
  channel,
  messages,
  connected,
  callActive,
  callMembers,
  onSend,
  onJoinCall,
  onOpenLightbox,
}) {
  const [text, setText] = useState("");
  const [pending, setPending] = useState(null); // {file}
  const [uploading, setUploading] = useState(false);
  const fileInput = useRef(null);
  const taRef = useRef(null);
  const bottomRef = useRef(null);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: "smooth" });
  }, [messages.length, channel.id]);

  // grow the composer with the text, capped at the CSS max-h
  useEffect(() => {
    const el = taRef.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = Math.min(el.scrollHeight, 160) + "px";
  }, [text]);

  function pickFile() {
    const file = fileInput.current.files[0];
    if (!file) return;
    const max = file.type.startsWith("image/") ? MAX_IMAGE : MAX_FILE;
    if (file.size > max) {
      alert(`File too large (max ${max >= MAX_FILE ? "2 GB" : "25 MB"} for this type)`);
      return;
    }
    setPending({ file });
  }

  async function send() {
    const body = text.trim();
    if ((!body && !pending) || uploading) return;
    let uploadId = "";
    if (pending) {
      setUploading(true);
      try {
        const form = new FormData();
        form.append("file", pending.file);
        const up = await api("/api/upload", { method: "POST", form });
        uploadId = up.id;
      } catch (e) {
        alert(e.message);
        setUploading(false);
        return;
      }
      setUploading(false);
      setPending(null);
      if (fileInput.current) fileInput.current.value = "";
    }
    onSend({ type: "message", channel_id: channel.id, body: body.slice(0, MAX_BODY), upload_id: uploadId });
    setText("");
  }

  function onKeyDown(e) {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      send();
    }
  }

  const title = channel.kind === "dm" ? channel.peer?.username || "direct message" : channel.name;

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
            disabled={!connected}
            className="flex h-8 shrink-0 items-center gap-2 rounded-full border border-ok/30 px-4 font-ui text-sm text-ok transition hover:bg-ok/10 active:scale-[0.97] disabled:cursor-not-allowed disabled:opacity-40"
            title={connected ? "Start a voice/video call in this channel" : "connect first"}
          >
            <IconPhone className="h-4 w-4" />
            Call
          </button>
        )}
      </header>

      <div className="flex-1 overflow-y-auto px-5 py-4">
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
            const grouped =
              prev &&
              prev.user_id === m.user_id &&
              m.created_at - prev.created_at < 5 * 60 * 1000 &&
              !prev.upload &&
              !m.upload;
            const newDay = !prev || dayKey(prev.created_at) !== dayKey(m.created_at);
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
                <Message msg={m} me={me} grouped={grouped} onOpenLightbox={onOpenLightbox} />
              </div>
            );
          })
        )}
        <div ref={bottomRef} />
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
              onClick={() => setPending(null)}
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
            onChange={(e) => setText(e.target.value)}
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