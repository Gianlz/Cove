import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { uploadForm } from "../../lib/api";
import Message, { fmtSize } from "./Message";
import {
  IconArrowDown,
  IconFileText,
  IconHash,
  IconImage,
  IconMessageSquare,
  IconPaperclip,
  IconPhone,
  IconX,
} from "../../components/icons";

const MAX_BODY = 2000;
const MAX_IMAGE = 25 * 1024 * 1024;
const MAX_FILE = 2 * 1024 * 1024 * 1024;

const isImage = (file) => file.type.startsWith("image/");

// clipboard images arrive nameless; give them a readable timestamped one
function namedCopy(file) {
  if (file.name) return file;
  const ext = file.type.split("/")[1]?.replace(/\+xml$/, "") || "png";
  const iso = new Date(file.lastModified || Date.now()).toISOString();
  const stamp = iso.slice(0, 10).replaceAll("-", "") + "-" + iso.slice(11, 19).replaceAll(":", "");
  return new File([file], `pasted-${stamp}.${ext}`, { type: file.type });
}

const hasFiles = (e) => [...(e.dataTransfer?.types || [])].includes("Files");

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
  const dragDepth = useRef(0);
  const [dragging, setDragging] = useState(false);
  const [upload, setUpload] = useState(null); // { idx, pct } — the file currently in flight
  const [uploadFailed, setUploadFailed] = useState(false);
  const [showScrollDown, setShowScrollDown] = useState(false);
  const [unreadCount, setUnreadCount] = useState(0);
  const newestID = messages.at(-1)?.id;
  const prevNewestID = useRef(newestID);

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

  // content can grow without a new message — image bytes landing, the pane
  // itself resizing. Follow along while pinned to the bottom; otherwise the
  // reading position is left alone. load/error don't bubble, hence capture.
  useEffect(() => {
    const view = scrollRef.current;
    if (!view) return;
    const repin = () => {
      if (atBottom.current) view.scrollTop = view.scrollHeight;
    };
    const ro = new ResizeObserver(repin);
    ro.observe(view);
    view.addEventListener("load", repin, true);
    view.addEventListener("error", repin, true);
    return () => {
      ro.disconnect();
      view.removeEventListener("load", repin, true);
      view.removeEventListener("error", repin, true);
    };
  }, []);

  // messages that land while you're reading history count as "new" for the
  // bar under the header; your own sends and the initial history never do
  useEffect(() => {
    const prev = prevNewestID.current;
    prevNewestID.current = newestID;
    if (!newestID || newestID === prev) return;
    if (messages.at(-1)?.sender_id === userID) return;
    if (!atBottom.current) setUnreadCount((n) => n + 1);
  }, [newestID, messages, userID]);

  // grow the composer with the text, capped at the CSS max-h
  useEffect(() => {
    const el = taRef.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = Math.min(el.scrollHeight, 160) + "px";
  }, [text]);

  // a drop that misses the chat pane must not navigate the tab away
  useEffect(() => {
    const guard = (e) => e.preventDefault();
    window.addEventListener("dragover", guard);
    window.addEventListener("drop", guard);
    return () => {
      window.removeEventListener("dragover", guard);
      window.removeEventListener("drop", guard);
    };
  }, []);

  // queue files from picker, drop, or paste. Object-URL previews are revoked
  // on remove/send; a draft parked across channel switches keeps its URLs for
  // the session — bounded and harmless.
  const attachFiles = useCallback(
    (fileList) => {
      if (uploading) return; // the send loop is consuming the draft
      const files = [];
      let skipped = 0;
      for (const f of fileList) {
        if (f.size > (isImage(f) ? MAX_IMAGE : MAX_FILE)) skipped++;
        else files.push({ file: namedCopy(f), preview: isImage(f) ? URL.createObjectURL(f) : null });
      }
      if (skipped)
        alert(`Skipped ${skipped} file${skipped > 1 ? "s" : ""} over the limit (25 MB for images, 2 GB otherwise)`);
      if (!files.length) return;
      setUploadFailed(false);
      onDraftChange({ pending: [...(pending || []), ...files] });
    },
    [pending, uploading, onDraftChange],
  );

  // Ctrl+V anywhere in the app attaches clipboard files — except while typing
  // in another field (the Settings modal stays mounted behind Chat)
  useEffect(() => {
    function onPaste(e) {
      const t = e.target;
      if (
        t instanceof HTMLElement &&
        t !== taRef.current &&
        (t.tagName === "INPUT" || t.tagName === "TEXTAREA" || t.isContentEditable)
      )
        return;
      const files = e.clipboardData?.files;
      if (!files || !files.length) return; // plain text paste behaves normally
      e.preventDefault();
      attachFiles([...files]);
    }
    document.addEventListener("paste", onPaste);
    return () => document.removeEventListener("paste", onPaste);
  }, [attachFiles]);

  function pickFile() {
    const files = [...fileInput.current.files];
    fileInput.current.value = "";
    if (files.length) attachFiles(files);
  }

  function removeAttachment(i) {
    if (uploading) return;
    const entry = pending[i];
    if (entry.preview) URL.revokeObjectURL(entry.preview);
    const next = pending.filter((_, j) => j !== i);
    onDraftChange({ pending: next.length ? next : null });
  }

  function onDragEnter(e) {
    if (!hasFiles(e)) return;
    e.preventDefault();
    dragDepth.current++;
    setDragging(true);
  }

  function onDragOver(e) {
    if (!hasFiles(e)) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = "copy";
  }

  function onDragLeave(e) {
    if (!hasFiles(e)) return;
    dragDepth.current = Math.max(0, dragDepth.current - 1);
    if (!dragDepth.current) setDragging(false);
  }

  function onDrop(e) {
    if (!hasFiles(e)) return;
    e.preventDefault();
    dragDepth.current = 0;
    setDragging(false);
    if (!e.dataTransfer.files.length) alert("Can't attach folders — drop individual files");
    else attachFiles(e.dataTransfer.files);
  }

  async function send() {
    const body = text.trim();
    const files = pending || [];
    if ((!body && !files.length) || uploading) return;
    onDraftChange({ uploading: true });
    setUploadFailed(false);
    let sent = 0;
    try {
      // a send must be visible even if the user was scrolled up: pin now, so
      // the echo (which is what renders) lands the view at the bottom
      if (!files.length) {
        atBottom.current = true;
        onSend({ type: "message", channel_id: channel.id, body });
      }
      for (let i = 0; i < files.length; i++) {
        const entry = files[i];
        setUpload({ idx: i, pct: 0 });
        const form = new FormData();
        form.append("file", entry.file);
        const blob = await uploadForm(form, (pct) => setUpload({ idx: i, pct }));
        atBottom.current = true;
        onSend({ type: "message", channel_id: channel.id, body: i === 0 ? body : "", blob });
        if (entry.preview) URL.revokeObjectURL(entry.preview);
        sent = i + 1;
      }
    } catch (e) {
      // keep what didn't go out — the failed file is now first in the queue —
      // and drop the caption only if an earlier file already carried it
      setUpload(null);
      setUploadFailed(true);
      onDraftChange({ pending: files.slice(sent), text: sent ? "" : text, uploading: false });
      alert(e.message);
      return;
    }
    setUpload(null);
    onDraftChange({ text: "", pending: null, uploading: false });
    lastTypingAt.current = 0;
  }

  function scrollToBottom() {
    const view = scrollRef.current;
    if (!view) return;
    atBottom.current = true;
    const reduce = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    view.scrollTo({ top: view.scrollHeight, behavior: reduce ? "auto" : "smooth" });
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
    <div
      className="relative flex min-h-0 min-w-0 flex-1 flex-col"
      onDragEnter={onDragEnter}
      onDragOver={onDragOver}
      onDragLeave={onDragLeave}
      onDrop={onDrop}
    >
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
            title={
              inOtherCall
                ? "Leave your current call first"
                : connected
                  ? "Start or join a call in this channel"
                  : "Connect first"
            }
          >
            <IconPhone className="h-4 w-4" />
            {callMembers ? "Join call" : "Call"}
          </button>
        )}
      </header>

      {unreadCount > 0 && (
        <button
          onClick={scrollToBottom}
          className="fade-in flex w-full shrink-0 items-center justify-center gap-2 border-b border-white/[0.06] bg-pop/90 px-5 py-1 font-ui text-xs text-dim transition hover:bg-pop hover:text-bright"
        >
          {unreadCount === 1 ? "1 new message" : `${unreadCount} new messages`}
          <IconArrowDown className="h-3 w-3" />
        </button>
      )}

      <div className="relative flex min-h-0 flex-1 flex-col">
        <div
          ref={scrollRef}
          className="flex-1 overflow-y-auto px-5 py-4"
          onScroll={(e) => {
            const view = e.currentTarget;
            const bottom = view.scrollHeight - view.clientHeight - view.scrollTop < 40;
            atBottom.current = bottom;
            setShowScrollDown(!bottom);
            if (bottom) setUnreadCount(0);
          }}
        >
          {(history?.more || history?.error) && (
            <div className="text-center">
              {history.error && (
                <p role="alert" className="text-xs text-bad">
                  {history.error}
                </p>
              )}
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
              <p className="text-sm text-faint">Say hi — or drop an image here.</p>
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

        {showScrollDown && (
          <button
            onClick={scrollToBottom}
            aria-label="Scroll to latest message"
            title="Scroll to latest"
            className="pop-in absolute bottom-4 right-5 z-10 flex h-10 w-10 items-center justify-center rounded-full border border-line bg-card/95 text-dim shadow-[0_18px_40px_rgba(0,0,0,0.4)] backdrop-blur-md transition hover:bg-pop hover:text-bright active:scale-[0.97]"
          >
            <IconArrowDown className="h-4 w-4" />
          </button>
        )}
      </div>

      {/* fixed height: the composer never jumps when the indicator appears */}
      <div aria-live="polite" className="h-5 shrink-0 truncate px-5 font-ui text-xs text-mute">
        {typingLabel(typists)}
      </div>

      <div className="px-5 pb-5">
        {!!pending?.length && (
          <div className="mb-2 flex flex-wrap gap-2">
            {pending.map((entry, i) => {
              const active = uploading && upload?.idx === i;
              const failed = uploadFailed && !uploading && i === 0;
              const removeBtn = (
                <button
                  onClick={() => removeAttachment(i)}
                  disabled={uploading}
                  aria-label={`Remove ${entry.file.name}`}
                  className="absolute right-1 top-1 flex h-6 w-6 items-center justify-center rounded-full bg-deep/80 text-mute transition hover:text-bright disabled:cursor-not-allowed disabled:opacity-40"
                >
                  <IconX className="h-3 w-3" />
                </button>
              );
              return entry.preview ? (
                <div
                  key={i}
                  title={failed ? "Upload failed — press Retry" : entry.file.name}
                  className={
                    "pop-in relative h-20 w-20 overflow-hidden rounded-xl ring-1 transition " +
                    (failed ? "ring-bad/70" : active ? "ring-ok/60" : "ring-line hover:ring-white/20")
                  }
                >
                  <img
                    src={entry.preview}
                    alt={entry.file.name}
                    className={"h-full w-full object-cover " + (active ? "opacity-50" : "")}
                  />
                  {active && (
                    <div className="absolute inset-0 flex flex-col items-center justify-center gap-2 bg-deep/60">
                      <span className="font-ui text-xs font-semibold text-bright">{upload.pct}%</span>
                      <div className="mx-2 h-1 overflow-hidden rounded-full bg-white/15">
                        <div
                          className="h-full rounded-full bg-ok transition-[width] duration-150"
                          style={{ width: `${upload.pct}%` }}
                        />
                      </div>
                    </div>
                  )}
                  {failed && (
                    <div className="absolute inset-x-0 bottom-0 bg-bad/85 py-0.5 text-center font-ui text-xs font-semibold text-deep">
                      failed
                    </div>
                  )}
                  {removeBtn}
                </div>
              ) : (
                <div
                  key={i}
                  title={failed ? "Upload failed — press Retry" : entry.file.name}
                  className={
                    "pop-in relative flex h-20 w-52 flex-col justify-center gap-1 overflow-hidden rounded-xl border bg-pop px-3 transition " +
                    (failed ? "border-bad/70" : active ? "border-ok/50" : "border-line")
                  }
                >
                  <div className="flex items-center gap-2 pr-6">
                    <IconFileText className="h-4 w-4 shrink-0 text-mute" />
                    <span className="truncate text-sm text-bright">{entry.file.name}</span>
                  </div>
                  <span className="font-ui text-xs text-mute">
                    {active
                      ? `${upload.pct}% uploaded`
                      : failed
                        ? "Upload failed — press Retry"
                        : fmtSize(entry.file.size)}
                  </span>
                  {active && (
                    <div className="absolute inset-x-0 bottom-0 h-1 bg-white/10">
                      <div
                        className="h-full rounded-full bg-ok transition-[width] duration-150"
                        style={{ width: `${upload.pct}%` }}
                      />
                    </div>
                  )}
                  {removeBtn}
                </div>
              );
            })}
          </div>
        )}
        <div className="flex items-center gap-2 rounded-xl border border-line bg-card px-3 py-2 transition-colors duration-200 focus-within:border-[rgba(232,232,230,0.2)]">
          <button
            onClick={() => fileInput.current.click()}
            disabled={uploading}
            title="Attach image or file — or drop / paste"
            aria-label="Attach image or file"
            className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-mute transition hover:bg-white/[0.06] hover:text-bright"
          >
            <IconPaperclip className="h-5 w-5" />
          </button>
          <input ref={fileInput} type="file" multiple className="hidden" onChange={pickFile} />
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
            disabled={uploading || (!text.trim() && !pending?.length)}
            className="h-10 shrink-0 rounded-lg bg-txt px-4 font-ui text-sm font-semibold text-deep transition hover:bg-bright active:scale-[0.97] disabled:cursor-not-allowed disabled:opacity-40"
          >
            {uploading ? (
              <span className="flex items-center gap-2">
                <span className="h-4 w-4 animate-spin rounded-full border-2 border-deep/30 border-t-deep" />
                Uploading…
              </span>
            ) : uploadFailed ? (
              "Retry"
            ) : (
              "Send"
            )}
          </button>
        </div>
      </div>

      {dragging && (
        <div className="fade-in pointer-events-none absolute inset-2 z-20 flex flex-col items-center justify-center gap-2 rounded-2xl border-2 border-dashed border-ok/60 bg-ink/85 backdrop-blur-sm">
          <IconImage className="h-8 w-8 text-ok" />
          <p className="font-ui text-sm font-semibold text-bright">Drop to attach</p>
          <p className="font-ui text-xs text-mute">images up to 25 MB · files up to 2 GB</p>
        </div>
      )}
    </div>
  );
}
