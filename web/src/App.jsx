import { useCallback, useEffect, useRef, useState } from "react";
import { api, getKey, clearKey } from "./api";
import KeyGate from "./components/KeyGate";
import Onboarding from "./components/Onboarding";
import Sidebar from "./components/Sidebar";
import Chat from "./components/Chat";
import CallPanel from "./components/CallPanel";
import Lightbox from "./components/Lightbox";
import Settings from "./components/Settings";
import { loadSettings, saveSettings } from "./settings";
import { IconMessageSquare } from "./components/icons";

export default function App() {
  const [user, setUser] = useState(null);
  const [announce, setAnnounce] = useState("");
  const [booting, setBooting] = useState(true);
  const [keyRejected, setKeyRejected] = useState(false);
  const [channels, setChannels] = useState([]);
  const [friends, setFriends] = useState([]);
  const [active, setActive] = useState(null);
  const [messages, setMessages] = useState({}); // channelID -> Message[]
  const [connected, setConnected] = useState(false);
  const [lightbox, setLightbox] = useState(null); // blob URL
  const [settings, setSettings] = useState(loadSettings); // mic/cam/sensitivity prefs
  const [settingsOpen, setSettingsOpen] = useState(false);

  const updateSettings = useCallback((patch) => {
    setSettings((s) => {
      const next = { ...s, ...patch };
      saveSettings(next);
      return next;
    });
  }, []);

  // call state: roster is gossiped — call.start carries the other participants
  const [callChannel, setCallChannel] = useState(null);
  const [callPeers, setCallPeers] = useState([]);

  const wsRef = useRef(null);
  const outboxRef = useRef([]);
  const callRef = useRef(null); // CallPanel imperative handle (onSignal)

  const sendEvent = useCallback((evt) => {
    const ws = wsRef.current;
    if (ws && ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify(evt));
    else outboxRef.current.push(evt);
  }, []);

  const upsertFriend = useCallback((f) => {
    setFriends((prev) => {
      const i = prev.findIndex((x) => x.id === f.id);
      if (i < 0) return [...prev, f];
      const next = [...prev];
      next[i] = { ...next[i], ...f };
      return next;
    });
  }, []);

  // bootstrap: validate the stored UI key, then load identity + sidebar
  const boot = useCallback(async () => {
    if (!getKey()) {
      setBooting(false);
      return;
    }
    try {
      const me = await api("/api/me");
      setAnnounce(me.announce);
      if (!me.user) {
        setBooting(false); // first run: onboarding takes over
        return;
      }
      setUser(me.user);
      const [chs, frs] = await Promise.all([api("/api/channels"), api("/api/friends")]);
      setChannels(chs);
      setFriends(frs);
      setActive((prev) => prev || chs.find((c) => c.kind === "text") || chs[0] || null);
    } catch (err) {
      if (err.status === 401) {
        clearKey();
        setKeyRejected(true);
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
            if (!(msg.channel_id in prev)) return prev; // history loads on channel switch
            const list = [...prev[msg.channel_id], msg];
            return { ...prev, [msg.channel_id]: list.slice(-300) };
          });
          break;
        }
        case "channel.new":
          setChannels((prev) => (prev.some((c) => c.id === evt.channel.id) ? prev : [...prev, evt.channel]));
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
        case "call.start":
          setCallChannel(evt.channel_id);
          setCallPeers(evt.peers);
          break;
        case "call.peer-joined":
          setCallPeers((p) => (p.some((x) => x.id === evt.peer.id) ? p : [...p, evt.peer]));
          break;
        case "call.peer-left":
          setCallPeers((p) => p.filter((x) => x.id !== evt.user_id));
          break;
        case "call.signal":
          callRef.current?.onSignal(evt.from, evt.data);
          break;
        case "error":
          console.warn("node:", evt.message);
          break;
      }
    },
    [upsertFriend]
  );

  // one WebSocket per identified user, with reconnect + outbox
  useEffect(() => {
    if (!user) return;
    let closedByUs = false;
    let retryMs = 1000;
    let timer;

    function connect() {
      const proto = location.protocol === "https:" ? "wss:" : "ws:";
      const ws = new WebSocket(`${proto}//${location.host}/ws?key=${encodeURIComponent(getKey())}`);
      wsRef.current = ws;
      ws.onopen = () => {
        setConnected(true);
        retryMs = 1000;
        const out = outboxRef.current;
        outboxRef.current = [];
        out.forEach((evt) => ws.send(JSON.stringify(evt)));
      };
      ws.onmessage = (e) => {
        try {
          handleEvent(JSON.parse(e.data));
        } catch (err) {
          console.warn("bad ws frame", err);
        }
      };
      ws.onclose = () => {
        setConnected(false);
        wsRef.current = null;
        if (!closedByUs) {
          timer = setTimeout(connect, retryMs);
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
  }, [user, handleEvent]);

  const openChannel = useCallback((ch) => setActive(ch), []);

  // Load history the first time a channel becomes active (covers the
  // initial channel picked at startup too). The node returns history
  // oldest-first (chronological), same order as the live WS append.
  const loadedRef = useRef(new Set());
  useEffect(() => {
    if (!active || loadedRef.current.has(active.id)) return;
    loadedRef.current.add(active.id);
    api(`/api/channels/${active.id}/messages?limit=100`)
      .then((msgs) =>
        setMessages((prev) =>
          active.id in prev ? prev : { ...prev, [active.id]: msgs || [] }
        )
      )
      .catch(() => loadedRef.current.delete(active.id)); // allow retry on re-click
  }, [active]);

  const createChannel = useCallback(async () => {
    const name = prompt("New channel name (lowercase letters, numbers, dashes):");
    if (!name) return;
    try {
      await api("/api/channels", { method: "POST", body: { name: name.trim().toLowerCase() } });
      const chs = await api("/api/channels");
      setChannels(chs);
      const ch = chs.find((c) => c.name === name.trim().toLowerCase());
      if (ch) openChannel(ch);
    } catch (e) {
      alert(e.message);
    }
  }, [openChannel]);

  const openDM = useCallback(async (other) => {
    try {
      const ch = await api("/api/dm", { method: "POST", body: { user_id: other.id } });
      const chs = await api("/api/channels");
      setChannels(chs);
      openChannel(chs.find((c) => c.id === ch.id) || ch);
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
    setChannels(await api("/api/channels"));
  }, [upsertFriend]);

  const joinCall = useCallback(() => {
    if (!active || callChannel) return;
    sendEvent({ type: "call.join", channel_id: active.id });
  }, [active, callChannel, sendEvent]);

  const leaveCall = useCallback(() => {
    sendEvent({ type: "call.leave", channel_id: callChannel });
    setCallChannel(null);
    setCallPeers([]);
  }, [callChannel, sendEvent]);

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
        {!connected && active && (
          <div className="fade-in border-b border-warn/20 bg-warn/10 px-4 py-1 text-center font-ui text-xs text-warn">
            Connection lost — reconnecting…
          </div>
        )}
        {active ? (
          <Chat
            me={user}
            announce={announce}
            channel={active}
            messages={messages[active.id] || []}
            connected={connected}
            callActive={callChannel === active.id}
            callMembers={callChannel === active.id ? callPeers.length + 1 : 0}
            onSend={sendEvent}
            onJoinCall={joinCall}
            onOpenLightbox={setLightbox}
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
          panelRef={callRef}
          me={user}
          channel={callChannelObj}
          peers={callPeers}
          settings={settings}
          sendSignal={sendEvent}
          onLeave={leaveCall}
        />
      )}
      {lightbox && <Lightbox url={lightbox} onClose={() => setLightbox(null)} />}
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