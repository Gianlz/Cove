import { useCallback, useEffect, useRef, useState } from "react";
import { api, getToken, saveToken, clearToken } from "./api";
import Login from "./components/Login";
import Sidebar from "./components/Sidebar";
import Chat from "./components/Chat";
import CallPanel from "./components/CallPanel";
import Lightbox from "./components/Lightbox";
import Settings from "./components/Settings";
import { loadSettings, saveSettings } from "./settings";
import { IconMessageSquare } from "./components/icons";

export default function App() {
  const [user, setUser] = useState(null);
  const [iceServers, setIceServers] = useState([]);
  const [booting, setBooting] = useState(true);
  const [channels, setChannels] = useState([]);
  const [users, setUsers] = useState([]);
  const [active, setActive] = useState(null);
  const [messages, setMessages] = useState({}); // channelID -> Message[]
  const [connected, setConnected] = useState(false);
  const [lightbox, setLightbox] = useState(null); // upload URL
  const [settings, setSettings] = useState(loadSettings); // mic/cam/sensitivity prefs
  const [settingsOpen, setSettingsOpen] = useState(false);

  const updateSettings = useCallback((patch) => {
    setSettings((s) => {
      const next = { ...s, ...patch };
      saveSettings(next);
      return next;
    });
  }, []);

  // call state
  const [callChannel, setCallChannel] = useState(null);
  const [callPeers, setCallPeers] = useState([]);
  const [callMembers, setCallMembers] = useState([]);

  const wsRef = useRef(null);
  const outboxRef = useRef([]);
  const callRef = useRef(null); // CallPanel imperative handle (onSignal)
  const stateRef = useRef({}); // latest values for the WS handler
  stateRef.current = { user, active, channels };

  const sendEvent = useCallback((evt) => {
    const ws = wsRef.current;
    if (ws && ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify(evt));
    else outboxRef.current.push(evt);
  }, []);

  const refreshSidebar = useCallback(async () => {
    const [chs, usrs] = await Promise.all([api("/api/channels"), api("/api/users")]);
    setChannels(chs);
    setUsers(usrs);
    return chs;
  }, []);

  // bootstrap: restore session from a stored token
  useEffect(() => {
    (async () => {
      if (!getToken()) {
        setBooting(false);
        return;
      }
      try {
        const me = await api("/api/me");
        setUser(me.user);
        setIceServers(me.ice_servers);
        const chs = await refreshSidebar();
        setActive(chs.find((c) => c.kind === "text") || chs[0] || null);
      } catch {
        clearToken();
      }
      setBooting(false);
    })();
  }, [refreshSidebar]);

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
        case "transfer": {
          setMessages((prev) => {
            const next = { ...prev };
            for (const chID of Object.keys(next)) {
              const idx = next[chID].findIndex((m) => m.upload?.id === evt.upload_id);
              if (idx >= 0) {
                const msg = { ...next[chID][idx], transfer: { ...next[chID][idx].transfer, status: evt.status } };
                next[chID] = [...next[chID].slice(0, idx), msg, ...next[chID].slice(idx + 1)];
              }
            }
            return next;
          });
          break;
        }
        case "error":
          console.warn("server:", evt.message);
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
        case "call.state":
          setCallMembers(evt.user_ids);
          break;
        case "call.signal":
          callRef.current?.onSignal(evt.from, evt.data);
          break;
      }
    },
    []
  );

  // one WebSocket per logged-in user, with reconnect + outbox
  useEffect(() => {
    if (!user) return;
    let closedByUs = false;
    let retryMs = 1000;
    let timer;

    function connect() {
      const proto = location.protocol === "https:" ? "wss:" : "ws:";
      const ws = new WebSocket(`${proto}//${location.host}/ws?token=${encodeURIComponent(getToken())}`);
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

  const onAuthed = useCallback(async (me) => {
    setUser(me.user);
    setIceServers(me.ice_servers);
    const chs = await refreshSidebar();
    setActive(chs.find((c) => c.kind === "text") || chs[0] || null);
  }, [refreshSidebar]);

  const logout = useCallback(() => {
    clearToken();
    location.reload();
  }, []);

  const openChannel = useCallback((ch) => setActive(ch), []);

  // Load history the first time a channel becomes active (covers the
  // initial channel picked at startup too). Empty channels come back as
  // null from the API; the server orders newest-first, so reverse for display.
  const loadedRef = useRef(new Set());
  useEffect(() => {
    if (!active || loadedRef.current.has(active.id)) return;
    loadedRef.current.add(active.id);
    api(`/api/channels/${active.id}/messages?limit=100`)
      .then((msgs) =>
        setMessages((prev) =>
          active.id in prev ? prev : { ...prev, [active.id]: (msgs || []).reverse() }
        )
      )
      .catch(() => loadedRef.current.delete(active.id)); // allow retry on re-click
  }, [active]);

  const createChannel = useCallback(async () => {
    const name = prompt("New channel name (lowercase letters, numbers, dashes):");
    if (!name) return;
    try {
      await api("/api/channels", { method: "POST", body: { name: name.trim().toLowerCase() } });
      const chs = await refreshSidebar();
      const ch = chs.find((c) => c.name === name.trim().toLowerCase());
      if (ch) openChannel(ch);
    } catch (e) {
      alert(e.message);
    }
  }, [refreshSidebar, openChannel]);

  const openDM = useCallback(async (other) => {
    try {
      const ch = await api("/api/dm", { method: "POST", body: { user_id: other.id } });
      const chs = await refreshSidebar();
      const full = chs.find((c) => c.id === ch.id) || ch;
      openChannel(full);
    } catch (e) {
      alert(e.message);
    }
  }, [refreshSidebar, openChannel]);

  const joinCall = useCallback(() => {
    if (!active || callChannel) return;
    sendEvent({ type: "call.join", channel_id: active.id });
  }, [active, callChannel, sendEvent]);

  const leaveCall = useCallback(() => {
    sendEvent({ type: "call.leave" });
    setCallChannel(null);
    setCallPeers([]);
    setCallMembers([]);
  }, [sendEvent]);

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
  if (!user) {
    return <Login onAuthed={onAuthed} />;
  }

  const callChannelObj = channels.find((c) => c.id === callChannel) || null;

  return (
    <div className="flex h-full">
      <Sidebar
        me={user}
        channels={channels}
        users={users}
        active={active}
        connected={connected}
        onSelect={openChannel}
        onCreateChannel={createChannel}
        onOpenDM={openDM}
        onOpenSettings={() => setSettingsOpen(true)}
        onLogout={logout}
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
            channel={active}
            messages={messages[active.id] || []}
            connected={connected}
            callActive={callChannel === active.id}
            callMembers={callMembers.length}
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
          iceServers={iceServers}
          channel={callChannelObj}
          peers={callPeers}
          settings={settings}
          sendSignal={sendEvent}
          onLeave={leaveCall}
        />
      )}
      {lightbox && <Lightbox url={lightbox} onClose={() => setLightbox(null)} />}
      {settingsOpen && <Settings settings={settings} onChange={updateSettings} onClose={() => setSettingsOpen(false)} />}
    </div>
  );
}