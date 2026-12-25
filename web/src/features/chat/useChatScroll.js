import { useEffect, useLayoutEffect, useRef, useState } from "react";

// Scroll behavior of the message pane: stay pinned to the bottom while new
// content lands, keep the reading position when older history is prepended,
// and count messages that arrive while scrolled up.
export default function useChatScroll({ messages, history, userID }) {
  const scrollRef = useRef(null);
  const atBottom = useRef(true);
  const olderHeight = useRef(null);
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

  // content can grow without a new message — image or video landing, the pane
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
    view.addEventListener("loadedmetadata", repin, true);
    view.addEventListener("error", repin, true);
    return () => {
      ro.disconnect();
      view.removeEventListener("load", repin, true);
      view.removeEventListener("loadedmetadata", repin, true);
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

  function onScroll(e) {
    const view = e.currentTarget;
    const bottom = view.scrollHeight - view.clientHeight - view.scrollTop < 40;
    atBottom.current = bottom;
    setShowScrollDown(!bottom);
    if (bottom) setUnreadCount(0);
  }

  function scrollToBottom() {
    const view = scrollRef.current;
    if (!view) return;
    atBottom.current = true;
    const reduce = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    view.scrollTo({ top: view.scrollHeight, behavior: reduce ? "auto" : "smooth" });
  }

  return { scrollRef, atBottom, olderHeight, showScrollDown, unreadCount, onScroll, scrollToBottom };
}
