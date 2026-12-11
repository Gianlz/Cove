import { useCallback, useEffect, useRef, useState } from "react";
import { api, getKey, clearKey } from "./api";
import KeyGate from "./components/KeyGate";
import Onboarding from "./components/Onboarding";
import Sidebar from "./components/Sidebar";
import Chat from "./components/Chat";
import CallPanel from "./components/CallPanel";
import Lightbox from "./components/Lightbox";
import Settings from "./components/Settings";
import UpdateNotice from "./components/UpdateNotice";
import { loadSettings, saveSettings } from "./settings";
import { IconMessageSquare } from "./components/icons";

const HISTORY_PAGE_SIZE = 100;
const EMPTY_LIST = [];
const EMPTY_DRAFT = { text: "", pending: null, uploading: false };

function mergeMessages(existing, incoming) {
  const byID = new Map(existing.map((msg) => [msg.id, msg]));
  for (const msg of incoming) byID.set(msg.id, msg);
  return [...byID.values()].sort((a, b) => a.id.localeCompare(b.id));
}

function upsert(items, item) {
  if (!items.some((entry) => entry.id === item.id)) return [...items, item];
  return items.map((entry) => (entry.id === item.id ? { ...entry, ...item } : entry));
}

export default function App() {
  const [user, setUser] = useState(null);
  const [booting, setBooting] = useState(true);
  const [keyRejected, setKeyRejected] = useState(false);
  const [channels, setChannels] = useState([]);
  const [friends, setFriends] = useState([]);
  const [activeID, setActiveID] = useState(null);
  const [messages, setMessages] = useState({}); // channelID -> Message[]
  const [history, setHistory] = useState({});
  const [drafts, setDrafts] = useState({});
  const [error, setError] = useState("");
  const [bootError, setBootError] = useState("");
  const [typing, setTyping] = useState({}); // channelID -> { userId -> {name, until} }
  const [connected, setConnected] = useState(false);
  const [lightbox, setLightbox] = useState(null); // { url, name }
  const [settings, setSettings] = useState(loadSettings); // mic/cam/sensitivity prefs
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [update, setUpdate] = useState(null);
  const [updateError, setUpdateError] = useState("");
  const [updatePending, setUpdatePending] = useState(false);
  const updateRevision = useRef(0);
  const initialVersion = useRef(null);

  const acceptUpdate = useCallback((status) => {
    updateRevision.current++;
    initialVersion.current ??= status.installed;
    setUpdate(status);
    setUpdateError("");
  }, []);

  const syncUpdate = useCallback(() => {
    const revision = updateRevision.current;
    api("/api/update").then((status) => {
      if (updateRevision.current === revision) acceptUpdate(status);
    }).catch(() => {});
  }, [acceptUpdate]);

  const updateAction = async (action) => {
    if (updatePending) return;
    setUpdatePending(true);
    setUpdateError("");
    const revision = updateRevision.current;
    try {
      const status = await api(`/api/update/${action}`, { method: "POST" });
      if (updateRevision.current === revision) acceptUpdate(status);
    } catch (err) {
      if (updateRevision.current === revision) setUpdateError(err.message);
    } finally {
      setUpdatePending(false);
    }
  };

  const updateSettings = useCallback((patch) => {
    setSettings((s) => {
      const next = { ...s, ...patch };
      saveSettings(next);
      return next;
    });
  }, []);

  // call state: roster is gossiped — call.start carries the other participants
  const [callChannel, setCallChannel] = useState(null);
  const [rosters, setRosters] = useState({});

  const wsRef = useRef(null);
  const outboxRef = useRef([]);
  const callRef = useRef(null);
  const callRoomRef = useRef(null);
  const pendingSignals = useRef([]);
  const historyRequests = useRef(new Set());
  const historyThrough = useRef({});
  const openTabs = useRef(new Set());
  const active = channels.find((ch) => ch.id === activeID) || null;
  const callPeers = rosters[callChannel] || EMPTY_LIST;

  const sendEvent = useCallback((evt) => {
    const ws = wsRef.current;
    if (ws && ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify(evt));
    else if (evt.type === "message") outboxRef.current.push(evt);
  }, []);

  const upsertFriend = useCallback((f) => {
    setFriends((prev) => upsert(prev, f));
  }, []);

  const setCallRoom = useCallback((id) => {
    callRoomRef.current = id;
    pendingSignals.current = [];
    setCallChannel(id);
  }, []);

  const attachCallPanel = useCallback((panel) => {
    callRef.current = panel;
    if (!panel) return;
    for (const evt of pendingSignals.current) panel.onSignal(evt.from, evt.data);
    pendingSignals.current = [];
  }, []);

  // bootstrap: validate the stored UI key, then load identity + sidebar
  const boot = useCallback(async () => {
    setBootError("");
    if (!getKey()) {
      setBooting(false);
      return;
    }
    try {
      const me = await api("/api/me");
      if (!me.user) {
        setBooting(false); // first run: onboarding takes over
        return;
      }
      const [chs, frs] = await Promise.all([api("/api/channels"), api("/api/friends")]);
      setChannels(chs);
      setFriends(frs);
      setActiveID((prev) => prev || chs.find((c) => c.kind === "text")?.id || chs[0]?.id || null);
      setUser(me.user);
    } catch (err) {
      if (err.status === 401) {
        clearKey();
        setKeyRejected(true);
      } else {
        setBootError(err.message || "Could not connect to Cove");
      }
    }
    setBooting(false);
  }, []);

  useEffect(() => {
    boot();
  }, [boot]);

  const handleEvent = useCallback(
    (evt) => {
      switch (evt.type) {
        case "message": {
          const msg = evt.message;
          setMessages((prev) => {
            if (!openTabs.current.has(msg.channel_id)) return prev;
            return { ...prev, [msg.channel_id]: mergeMessages(prev[msg.channel_id] || [], [msg]) };
          });
          // the indicator dies the moment their message lands
          setTyping((prev) => {
            const ch = prev[msg.channel_id];
            if (!ch || !(msg.sender_id in ch)) return prev;
            const next = { ...ch };
            delete next[msg.sender_id];
            return { ...prev, [msg.channel_id]: next };
          });
          break;
        }
        case "typing":
          setTyping((prev) => {
            const ch = { ...(prev[evt.channel_id] || {}) };
            ch[evt.user_id] = { name: evt.user_name, until: Date.now() + 6000 }; // TTL: pulses stop → fades
            return { ...prev, [evt.channel_id]: ch };
          });
          break;
        case "channel.new":
          setChannels((prev) => upsert(prev, evt.channel));
          break;
        case "friend.added":
          upsertFriend(evt.friend);
          break;
        case "peer.online":
          upsertFriend({ ...evt.friend, online: true });
          break;
        case "peer.offline":
          upsertFriend({ ...evt.friend, online: false });
          break;
        case "friend.removed":
          setFriends((prev) => prev.filter((f) => f.id !== evt.id));
          break;
        case "call.rosters":
          setRosters(Object.fromEntries(Object.entries(evt.rooms).map(([id, peers]) => [id, Object.values(peers)])));
          break;
        case "call.start":
          setCallRoom(evt.channel_id);
          setRosters((prev) => ({ ...prev, [evt.channel_id]: evt.peers }));
          break;
        case "call.peer-joined":
          setRosters((prev) => ({ ...prev, [evt.channel_id]: upsert(prev[evt.channel_id] || [], evt.peer) }));
          break;
        case "call.peer-left":
          setRosters((prev) => ({ ...prev, [evt.channel_id]: (prev[evt.channel_id] || []).filter((x) => x.id !== evt.user_id) }));
          break;
        case "call.signal":
          if (callRoomRef.current && (!evt.channel_id || evt.channel_id === callRoomRef.current)) {
            if (callRef.current) callRef.current.onSignal(evt.from, evt.data);
            else pendingSignals.current.push(evt);
          }
          break;
        case "error":
          setError(evt.message);
          break;
      }
    },
    [setCallRoom, upsertFriend]
  );

  // prune expired typing entries once a second; typing pulses are every ~4s
  // with a 6s TTL, so a stopped typist fades out on their own
  useEffect(() => {
    const timer = setInterval(() => {
      setTyping((prev) => {
        const now = Date.now();
        let changed = false;
        const next = {};
        for (const [chID, users] of Object.entries(prev)) {
          const kept = {};
          for (const [u, e] of Object.entries(users)) {
            if (e.until > now) kept[u] = e;
            else changed = true;
          }
          if (Object.keys(kept).length > 0) next[chID] = kept;
          else changed = true;
        }
        return changed ? next : prev;
      });
    }, 1000);
    return () => clearInterval(timer);
  }, []);

  // one WebSocket per identified user, with reconnect + outbox
  useEffect(() => {
    if (!user) return;
    let closedByUs = false;
    let retryMs = 1000;
    let timer;

    function connect() {
      const proto = location.protocol === "https:" ? "wss:" : "ws:";
      const ws = new WebSocket(`${proto}//${location.host}/ws?key=${encodeURIComponent(getKey())}`);
      let friendChanges = new Map();
      wsRef.current = ws;
      ws.onopen = () => {
        if (closedByUs) return;
        setConnected(true);
        syncUpdate();
        retryMs = 1000;
        const out = outboxRef.current;
        outboxRef.current = [];
        out.forEach((evt) => ws.send(JSON.stringify(evt)));
        Promise.all([api("/api/channels"), api("/api/friends")])
          .then(([chs, frs]) => {
            if (wsRef.current !== ws) return;
            setChannels((prev) => chs.reduce(upsert, prev));
            const changes = friendChanges;
            setFriends(() => {
              const current = new Map(frs.map((f) => [f.id, f]));
              for (const [id, friend] of changes) {
                if (friend) current.set(id, friend);
                else current.delete(id);
              }
              return [...current.values()];
            });
          })
          .catch((err) => {
            if (wsRef.current === ws) setError(err.message);
          })
          .finally(() => { friendChanges = null; });
      };
      ws.onmessage = (e) => {
        if (wsRef.current !== ws) return;
        try {
          const evt = JSON.parse(e.data);
          if (evt.type === "friend.removed") friendChanges?.set(evt.id, null);
          if (evt.type === "friend.added" || evt.type === "peer.online" || evt.type === "peer.offline") {
            friendChanges?.set(evt.friend.id, evt.friend);
          }
          if (evt.type === "update.status") acceptUpdate(evt.status);
          else if (evt.type !== "update.available") handleEvent(evt);
        } catch (err) {
          console.warn("bad ws frame", err);
        }
      };
      ws.onclose = () => {
        if (wsRef.current !== ws) return;
        setConnected(false);
        wsRef.current = null;
        setTyping({});
        setRosters({});
        setCallRoom(null);
        if (!closedByUs) {
          timer = setTimeout(connect, retryMs * (0.5 + Math.random()));
          retryMs = Math.min(retryMs * 2, 30000);
        }
      };
      ws.onerror = () => ws.close();
    }
    connect();
    return () => {
      closedByUs = true;
      clearTimeout(timer);
      wsRef.current?.close();
    };
  }, [user, handleEvent, setCallRoom, acceptUpdate, syncUpdate]);

  const openChannel = useCallback((ch) => {
    openTabs.current.add(ch.id);
    setActiveID(ch.id);
    setError("");
  }, []);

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

  useEffect(() => {
    if (activeID && connected) loadHistory(activeID);
  }, [activeID, connected, loadHistory]);

  const updateDraft = useCallback((id, patch) => {
    setDrafts((prev) => ({ ...prev, [id]: { ...(prev[id] || EMPTY_DRAFT), ...patch } }));
  }, []);

  const createChannel = useCallback(async () => {
    const name = prompt("New channel name (lowercase letters, numbers, dashes):");
    if (!name) return;
    try {
      const ch = await api("/api/channels", { method: "POST", body: { name } });
      setChannels((prev) => upsert(prev, ch));
      openChannel(ch);
    } catch (e) {
      alert(e.message);
    }
  }, [openChannel]);

  const openDM = useCallback(async (other) => {
    try {
      const ch = await api("/api/dm", { method: "POST", body: { user_id: other.id } });
      setChannels((prev) => upsert(prev, ch));
      openChannel(ch);
    } catch (e) {
      alert(e.message);
    }
  }, [openChannel]);

  const addFriend = useCallback(async (addr) => {
    const f = await api("/api/friends", { method: "POST", body: { addr } });
    upsertFriend(f);
  }, [upsertFriend]);

  const removeFriend = useCallback(async (id) => {
    await api(`/api/friends/${id}`, { method: "DELETE" });
    setFriends((prev) => prev.filter((f) => f.id !== id));
  }, []);

  const scanTailnet = useCallback(async () => {
    const { added } = await api("/api/discover", { method: "POST" });
    for (const f of added || []) upsertFriend(f);
    // a freshly linked friend may carry channels back to us
    const chs = await api("/api/channels");
    setChannels((prev) => chs.reduce(upsert, prev));
  }, [upsertFriend]);

  const joinCall = useCallback(() => {
    if (!active || callChannel) return;
    sendEvent({ type: "call.join", channel_id: active.id });
  }, [active, callChannel, sendEvent]);

  const leaveCall = useCallback(() => {
    sendEvent({ type: "call.leave", channel_id: callChannel });
    setCallRoom(null);
  }, [callChannel, sendEvent, setCallRoom]);

  if (booting) {
    return (
      <div className="flex h-full items-center justify-center bg-ink">
        <span className="fade-in font-ui text-lg font-bold tracking-tight text-bright">
          cove<span className="text-ok">.</span>
          <span className="pulse-soft ml-2 inline-block h-2 w-2 rounded-full bg-ok align-middle" />
        </span>
      </div>
    );
  }
  if (keyRejected || !getKey()) {
    return <KeyGate rejected={keyRejected} />;
  }
  if (bootError) {
    return (
      <main className="flex h-full flex-col items-center justify-center gap-3">
        <p role="alert" className="text-sm text-bad">{bootError}</p>
        <button onClick={boot} className="rounded-lg bg-txt px-4 py-2 text-sm text-deep">Try again</button>
      </main>
    );
  }
  if (!user) {
    return <Onboarding onDone={boot} />;
  }

  const callChannelObj = channels.find((c) => c.id === callChannel) || null;

  return (
    <div className="flex h-full">
      <Sidebar
        me={user}
        channels={channels}
        friends={friends}
        active={active}
        connected={connected}
        onSelect={openChannel}
        onCreateChannel={createChannel}
        onOpenDM={openDM}
        onOpenSettings={() => setSettingsOpen(true)}
      />
      <main className="flex min-w-0 flex-1 flex-col bg-ink">
        <UpdateNotice
          update={update}
          actionError={updateError}
          pending={updatePending}
          oldVersion={initialVersion.current !== update?.installed}
          onAction={updateAction}
        />
        {error && (
          <div className="flex items-center justify-between gap-3 border-b border-bad/25 px-5 py-2 text-sm text-bad">
            <span role="alert">{error}</span>
            <button onClick={() => setError("")}>Dismiss</button>
          </div>
        )}
        {!connected && active && (
          <div className="fade-in border-b border-warn/20 bg-warn/10 px-4 py-1 text-center font-ui text-xs text-warn">
            Connection lost — reconnecting…
          </div>
        )}
        {active ? (
          <Chat
            key={active.id}
            userID={user.id}
            friends={friends}
            channel={active}
            messages={messages[active.id] || EMPTY_LIST}
            history={history[active.id]}
            onLoadHistory={(before) => loadHistory(active.id, before)}
            draft={drafts[active.id] || EMPTY_DRAFT}
            onDraftChange={(patch) => updateDraft(active.id, patch)}
            typing={typing[active.id] || {}}
            connected={connected}
            callActive={callChannel === active.id}
            callMembers={(rosters[active.id]?.length || 0) + Number(callChannel === active.id)}
            inOtherCall={!!callChannel && callChannel !== active.id}
            onSend={sendEvent}
            onJoinCall={joinCall}
            onOpenLightbox={(url, name) => setLightbox({ url, name })}
          />
        ) : (
          <div className="fade-in flex flex-1 flex-col items-center justify-center gap-2 text-center">
            <IconMessageSquare className="h-5 w-5 text-faint" />
            <p className="text-sm text-mute">Pick a channel to start chatting</p>
          </div>
        )}
      </main>
      {callChannelObj && (
        <CallPanel
          key={callChannel}
          panelRef={attachCallPanel}
          me={user}
          channel={callChannelObj}
          peers={callPeers}
          settings={settings}
          sendSignal={sendEvent}
          onLeave={leaveCall}
        />
      )}
      {lightbox && <Lightbox url={lightbox.url} name={lightbox.name} onClose={() => setLightbox(null)} />}
      {settingsOpen && (
        <Settings
          settings={settings}
          onChange={updateSettings}
          friends={friends}
          onScan={scanTailnet}
          onAddFriend={addFriend}
          onRemoveFriend={removeFriend}
          onClose={() => setSettingsOpen(false)}
        />
      )}
    </div>
  );
}
