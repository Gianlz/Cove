import { useEffect, useRef, useState } from "react";
import { api } from "../api";
import Message from "./Message";

const MAX_BODY = 2000;
const MAX_IMAGE = 25 * 1024 * 1024;
const MAX_FILE = 2 * 1024 * 1024 * 1024;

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
  const bottomRef = useRef(null);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: "smooth" });
  }, [messages.length, channel.id]);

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
      <header className="flex items-center gap-3 border-b border-black/20 px-4 py-3 shadow-sm">
        <h2 className="font-semibold text-white">
          {channel.kind === "dm" ? "" : "#"}
          {title}
        </h2>
        {callMembers > 0 && (
          <span className="rounded-full bg-[#5865f2]/20 px-2 py-0.5 text-xs text-[#c9cdfb]">
            📞 {callMembers} in call
          </span>
        )}
        <div className="flex-1" />
        {!callActive && (
          <button
            onClick={onJoinCall}
            disabled={!connected}
            className="rounded bg-[#3ba55d] px-3 py-1.5 text-sm font-medium text-white hover:bg-[#2d7d46] disabled:opacity-50"
            title={connected ? "Start a voice/video call in this channel" : "connect first"}
          >
            📞 Call
          </button>
        )}
      </header>

      <div className="flex-1 overflow-y-auto px-4 py-4">
        {messages.length === 0 && (
          <div className="mt-8 text-center text-sm text-zinc-500">
            No messages yet — say hi 👋
          </div>
        )}
        {messages.map((m, i) => {
          const prev = messages[i - 1];
          const grouped =
            prev &&
            prev.user_id === m.user_id &&
            m.created_at - prev.created_at < 5 * 60 * 1000 &&
            !prev.upload &&
            !m.upload;
          return (
            <Message
              key={m.id}
              msg={m}
              me={me}
              grouped={grouped}
              onOpenLightbox={onOpenLightbox}
            />
          );
        })}
        <div ref={bottomRef} />
      </div>

      <div className="px-4 pb-5">
        {pending && (
          <div className="mb-2 flex items-center gap-2 rounded bg-[#2b2d31] px-3 py-2 text-sm text-zinc-300">
            <span>📎 {pending.file.name}</span>
            <span className="text-xs text-zinc-500">
              ({(pending.file.size / 1024 / 1024).toFixed(1)} MB)
            </span>
            <div className="flex-1" />
            <button onClick={() => setPending(null)} className="text-zinc-400 hover:text-white">
              ✕
            </button>
          </div>
        )}
        <div className="flex items-end gap-2 rounded-lg bg-[#383a40] px-4 py-2.5">
          <button
            onClick={() => fileInput.current.click()}
            title="Attach image or file"
            className="pb-0.5 text-xl text-zinc-400 hover:text-zinc-200"
          >
            ＋
          </button>
          <input ref={fileInput} type="file" className="hidden" onChange={pickFile} />
          <textarea
            rows={1}
            value={text}
            maxLength={MAX_BODY}
            onChange={(e) => setText(e.target.value)}
            onKeyDown={onKeyDown}
            placeholder={`Message ${channel.kind === "dm" ? title : "#" + title}`}
            className="max-h-40 min-w-0 flex-1 resize-none bg-transparent text-zinc-100 placeholder-zinc-500 outline-none"
          />
          <button
            onClick={send}
            disabled={uploading || (!text.trim() && !pending)}
            className="rounded bg-[#5865f2] px-3 py-1.5 text-sm font-medium text-white hover:bg-[#4752c4] disabled:opacity-40"
          >
            {uploading ? "uploading…" : "Send"}
          </button>
        </div>
      </div>
    </>
  );
}