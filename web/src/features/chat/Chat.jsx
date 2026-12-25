import { useCallback, useEffect, useRef, useState } from "react";
import { IconArrowDown, IconImage, IconPaperclip, IconSend } from "../../components/icons";
import { Fold } from "../../components/Leave";
import { uploadForm } from "../../lib/api";
import { toast } from "../../lib/toast";
import { presenceOf } from "../../components/Avatar";
import AttachmentTray from "./AttachmentTray";
import { MAX_FILE, MAX_IMAGE, hasFiles, isImage, isVideo, namedCopy } from "./attachments";
import ChatHeader from "./ChatHeader";
import { typingLabel } from "./format";
import MessageList from "./MessageList";
import useChatScroll from "./useChatScroll";

const MAX_BODY = 2000;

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
  membersOpen,
  onToggleMembers,
  onSend,
  onBack,
  onJoinCall,
  onOpenLightbox,
}) {
  const { text, pending, uploading } = draft;
  const fileInput = useRef(null);
  const taRef = useRef(null);
  const lastTypingAt = useRef(0);
  const dragDepth = useRef(0);
  const [dragging, setDragging] = useState(false);
  const [upload, setUpload] = useState(null); // { idx, pct } — the file currently in flight
  const [uploadFailed, setUploadFailed] = useState(false);
  const { scrollRef, atBottom, olderHeight, showScrollDown, unreadCount, onScroll, scrollToBottom } = useChatScroll({
    messages,
    history,
    userID,
  });

  // focus the composer whenever a channel or DM is opened, so you can just
  // type. Skipped on touch devices (it would pop the keyboard up) and when
  // something else already holds focus.
  useEffect(() => {
    const el = taRef.current;
    if (!el || window.matchMedia?.("(pointer: coarse)").matches) return;
    const active = document.activeElement;
    if (active && active !== document.body && active !== el && /^(INPUT|TEXTAREA|SELECT)$/.test(active.tagName)) return;
    el.focus({ preventScroll: true });
  }, [channel.id]);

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
        else files.push({ file: namedCopy(f), preview: isImage(f) || isVideo(f) ? URL.createObjectURL(f) : null });
      }
      if (skipped)
        toast(
          `Skipped ${skipped} file${skipped > 1 ? "s" : ""}: images can be up to 25 MB, other files up to 2 GB`,
          "error",
        );
      if (!files.length) return;
      setUploadFailed(false);
      onDraftChange({ pending: [...(pending || []), ...files] });
      // so Enter sends, instead of pressing the attach button again. Not on
      // touch devices, where it would pop the keyboard up.
      if (!window.matchMedia?.("(pointer: coarse)").matches) taRef.current?.focus({ preventScroll: true });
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
    if (!e.dataTransfer.files.length) toast("Folders can't be sent. Drop the files inside instead.", "error");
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
      toast(e.message, "error");
      return;
    }
    setUpload(null);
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
    <div
      className="relative flex min-h-0 min-w-0 flex-1 flex-col"
      onDragEnter={onDragEnter}
      onDragOver={onDragOver}
      onDragLeave={onDragLeave}
      onDrop={onDrop}
    >
      <ChatHeader
        title={title}
        isDM={channel.kind === "dm"}
        peerID={channel.peer?.id}
        presence={presenceOf(partner)}
        callMembers={callMembers}
        callActive={callActive}
        connected={connected}
        inOtherCall={inOtherCall}
        membersOpen={membersOpen}
        onToggleMembers={onToggleMembers}
        onBack={onBack}
        onJoinCall={onJoinCall}
      />

      {unreadCount > 0 && (
        <button
          onClick={scrollToBottom}
          className="btn btn-sm absolute left-1/2 top-16 z-10 -translate-x-1/2 animate-pop rounded-full! border-transparent! bg-bad! font-bold! text-[#240f0f]! shadow-float"
        >
          {unreadCount === 1 ? "1 new message" : `${unreadCount} new messages`}
          <IconArrowDown className="h-3.5 w-3.5" />
        </button>
      )}

      <MessageList
        scrollRef={scrollRef}
        onScroll={onScroll}
        history={history}
        onLoadOlder={() => {
          const view = scrollRef.current;
          if (history.oldest) olderHeight.current = view.scrollHeight - view.scrollTop;
          onLoadHistory(history.oldest);
        }}
        messages={messages}
        channel={channel}
        title={title}
        userID={userID}
        friends={friends}
        onOpenLightbox={onOpenLightbox}
        showScrollDown={showScrollDown}
        onScrollToBottom={scrollToBottom}
      />

      {/* fixed height: the composer never jumps when the indicator appears */}
      <div aria-live="polite" className="flex h-6 shrink-0 items-center gap-2 px-6 text-xs text-soft">
        {connected && typists.length > 0 && (
          <span className="h-1.5 w-1.5 shrink-0 animate-breathe rounded-full bg-ok" />
        )}
        {(!connected || typists.length > 0) && (
          <span className="animate-fade truncate">
            {connected ? typingLabel(typists) : "Your messages will send when the connection returns"}
          </span>
        )}
      </div>

      <div className="px-4 pb-4">
        <Fold>
          {!!pending?.length && (
            <AttachmentTray
              pending={pending}
              uploading={uploading}
              upload={upload}
              uploadFailed={uploadFailed}
              onRemove={removeAttachment}
            />
          )}
        </Fold>
        <div className="flex items-end gap-1 rounded-2xl border border-line bg-field p-2 transition-colors focus-within:border-edge">
          <button
            onClick={() => fileInput.current.click()}
            disabled={uploading}
            title="Attach image or file — or drop / paste"
            aria-label="Attach image or file"
            className="icon-btn"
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
            className="max-h-40 min-w-0 flex-1 resize-none self-center bg-transparent px-1.5 py-1 text-body leading-6 text-ink outline-none"
          />
          <button
            onClick={send}
            disabled={uploading || (!text.trim() && !pending?.length)}
            aria-label={uploadFailed ? "Retry" : "Send"}
            title={uploading ? "Uploading…" : "Send (Enter). Shift + Enter for a new line"}
            className="btn btn-main h-9! rounded-[10px]! px-3! disabled:bg-transparent disabled:text-soft"
          >
            {uploading ? "Uploading…" : uploadFailed ? "Retry" : <IconSend className="h-4 w-4" />}
          </button>
        </div>
      </div>

      {dragging && (
        <div className="pointer-events-none absolute inset-3 z-20 flex animate-fade flex-col items-center justify-center gap-2 rounded-2xl border-2 border-dashed border-ok/60 bg-ground/90 backdrop-blur-sm">
          <IconImage className="mb-2 h-10 w-10 text-ok" />
          <p className="font-ui text-lg font-bold text-ink">
            Drop to send in {channel.kind === "dm" ? title : "#" + title}
          </p>
          <p className="text-sm text-soft">Images up to 25 MB, other files up to 2 GB</p>
        </div>
      )}
    </div>
  );
}
