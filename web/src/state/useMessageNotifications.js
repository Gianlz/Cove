import { useCallback, useRef } from "react";
import { loadSettings } from "../lib/settings";

// Peer sync re-broadcasts backfilled history as ordinary `message` events;
// anything older than this is treated as backfill and never notified.
const MAX_AGE_MS = 60_000;
const MAX_BODY_LEN = 160;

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

function bodyFor(msg) {
  let text = (msg.body || "").replace(/\s+/g, " ").trim();
  if (!text && msg.blob) text = msg.kind === "image" ? "sent an image" : `sent a file: ${msg.blob.name}`;
  const chars = Array.from(text);
  if (chars.length > MAX_BODY_LEN) text = chars.slice(0, MAX_BODY_LEN - 1).join("") + "…";
  return `${msg.sender_name || "Someone"}: ${text}`;
}

function shouldNotify(msg, userID, activeID) {
  if (!userID || msg.sender_id === userID) return false;
  if (Date.now() - msg.created_at > MAX_AGE_MS) return false;
  if (!document.hidden && document.hasFocus() && msg.channel_id === activeID) return false;
  if (typeof Notification === "undefined" || Notification.permission !== "granted") return false;
  return loadSettings().notifications;
}

// Returns a stable function to call with each live `message` event. Current
// app state is read through a ref, so callers don't have to depend on it.
export default function useMessageNotifications(state) {
  const latest = useRef(state);
  latest.current = state;

  return useCallback((msg) => {
    const { user, activeID, channels, friends } = latest.current;
    if (!shouldNotify(msg, user?.id, activeID)) return;
    const channel = channels.find((ch) => ch.id === msg.channel_id);
    try {
      const n = new Notification(titleFor(msg, channel, friends), {
        body: bodyFor(msg),
        tag: msg.channel_id,
      });
      n.onclick = () => {
        window.focus();
        latest.current.onOpen(msg.channel_id);
        n.close();
      };
    } catch (err) {
      // e.g. Android Chrome only allows notifications from a service worker
      console.warn("notification failed:", err.message);
    }
  }, []);
}
