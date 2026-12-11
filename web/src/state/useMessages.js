import { useCallback, useRef, useState } from "react";
import { api } from "../lib/api";
import { mergeMessages } from "../lib/collections";

const HISTORY_PAGE_SIZE = 100;

// Per-channel message cache and history paging. Only channels the user has
// opened (openTabs) keep live messages; others are fetched on first open.
export default function useMessages() {
  const [messages, setMessages] = useState({}); // channelID -> Message[]
  const [history, setHistory] = useState({});

  const historyRequests = useRef(new Set());
  const historyThrough = useRef({});
  const openTabs = useRef(new Set());

  const loadHistory = useCallback(async (id, before) => {
    if (historyRequests.current.has(id)) return;
    openTabs.current.add(id);
    historyRequests.current.add(id);
    setHistory((prev) => ({ ...prev, [id]: { ...prev[id], loading: true, error: "" } }));
    try {
      const fetchPage = (cursor) => {
        const query = new URLSearchParams({ limit: HISTORY_PAGE_SIZE });
        if (cursor) query.set("before", cursor);
        return api(`/api/channels/${encodeURIComponent(id)}/messages?${query}`);
      };
      let page = await fetchPage(before);
      const newest = page.at(-1)?.id;
      const incoming = [...page];
      const through = historyThrough.current[id];
      if (!before && through) {
        while (page.length === HISTORY_PAGE_SIZE && page[0].id > through) {
          page = await fetchPage(page[0].id);
          incoming.push(...page);
        }
      }
      if (!before && newest) historyThrough.current[id] = newest;
      setMessages((prev) => ({ ...prev, [id]: mergeMessages(prev[id] || [], incoming) }));
      setHistory((prev) => {
        const existing = prev[id];
        const extendsHistory = before || !existing?.oldest || page[0]?.id < existing.oldest;
        return {
          ...prev,
          [id]: {
            oldest: extendsHistory ? page[0]?.id || existing?.oldest : existing.oldest,
            more: extendsHistory ? page.length === HISTORY_PAGE_SIZE : existing.more,
            loading: false,
            error: "",
          },
        };
      });
    } catch (err) {
      setHistory((prev) => ({ ...prev, [id]: { ...prev[id], loading: false, error: err.message } }));
    } finally {
      historyRequests.current.delete(id);
    }
  }, []);

  return { messages, setMessages, history, openTabs, loadHistory };
}
