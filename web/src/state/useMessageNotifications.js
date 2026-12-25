import { useCallback, useEffect, useRef, useState } from "react";
import { loadSettings } from "../lib/settings";
import { mediaKind } from "../features/chat/attachments";
import { playMessageSound } from "../lib/messageSound";

// Peer sync re-broadcasts backfilled history as ordinary `message` events;
// anything older than this is treated as backfill: no sound, no notification.
const MAX_AGE_MS = 60_000;
const MAX_BODY_LEN = 160;
const MAX_UNREAD = 99;
// Sender clocks can run a little behind ours; the unread badge only counts
// messages created after this page loaded (minus that slack), so syncing a
// whole history from a new friend doesn't mark every chat unread.
const LOADED_AT = Date.now();

function titleFor(msg, channel, friends) {
  if (channel?.kind === "dm") {
    const friend = friends.find((f) => f.id === channel.peer?.id);
    return friend?.name || channel.peer?.name || msg.sender_name || channel.name || "Direct message";
  }
  if (channel) return `#${channel.name}`;
  // channel.new may not have been rendered yet
  if (msg.channel_id.startsWith("dm:")) return msg.sender_name || "Direct message";
  return "New message";
}

const SENT = { image: "sent an image", video: "sent a video", audio: "sent an audio file" };

function bodyFor(msg) {
  let text = (msg.body || "").replace(/\s+/g, " ").trim();
  if (!text && msg.blob) text = SENT[mediaKind(msg.blob.mime)] || `sent a file: ${msg.blob.name}`;
  const chars = Array.from(text);
  if (chars.length > MAX_BODY_LEN) text = chars.slice(0, MAX_BODY_LEN - 1).join("") + "…";
  return `${msg.sender_name || "Someone"}: ${text}`;
}

const inForeground = () => !document.hidden && document.hasFocus();

function showNotification(msg, state) {
  if (typeof Notification === "undefined" || Notification.permission !== "granted") return;
  if (!loadSettings().notifications) return;
  const channel = state.channels.find((ch) => ch.id === msg.channel_id);
  try {
    const n = new Notification(titleFor(msg, channel, state.friends), {
      body: bodyFor(msg),
      tag: msg.channel_id,
    });
    n.onclick = () => {
      window.focus();
      state.onOpen(msg.channel_id);
      n.close();
    };
  } catch (err) {
    // e.g. Android Chrome only allows notifications from a service worker
    console.warn("notification failed:", err.message);
  }
}

// New-message alerts: an unread count per chat (kept in memory, so it resets
// on reload), a chime, and an optional browser notification. None of them
// fire for your own messages or while you are looking at that chat (it is
// open in a visible, focused tab). Current app state is read through a ref,
// so callers don't have to depend on it.
export default function useMessageNotifications(state) {
  const latest = useRef(state);
  latest.current = state;
  const [unread, setUnread] = useState({}); // channel id -> count (max 99)

  const notifyMessage = useCallback((msg) => {
    const current = latest.current;
    if (!current.user || msg.sender_id === current.user.id) return;
    if (msg.channel_id === current.activeID && inForeground()) return;

    if (msg.created_at >= LOADED_AT - MAX_AGE_MS) {
      setUnread((prev) => ({ ...prev, [msg.channel_id]: Math.min((prev[msg.channel_id] || 0) + 1, MAX_UNREAD) }));
    }
    if (Date.now() - msg.created_at > MAX_AGE_MS) return;
    if (loadSettings().messageSound) playMessageSound();
    showNotification(msg, current);
  }, []);

  // reading a chat clears it: opening it, or coming back to a tab that was
  // sitting on it
  const clearActive = useCallback(() => {
    const id = latest.current.activeID;
    if (!id || !inForeground()) return;
    setUnread((prev) => {
      if (!prev[id]) return prev;
      const { [id]: _read, ...rest } = prev;
      return rest;
    });
  }, []);

  useEffect(() => {
    clearActive();
  }, [state.activeID, clearActive]);

  useEffect(() => {
    window.addEventListener("focus", clearActive);
    document.addEventListener("visibilitychange", clearActive);
    return () => {
      window.removeEventListener("focus", clearActive);
      document.removeEventListener("visibilitychange", clearActive);
    };
  }, [clearActive]);

  return { notifyMessage, unread };
}
