import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, getKey, clearKey } from "./lib/api";
import KeyGate from "./features/onboarding/KeyGate";
import Onboarding from "./features/onboarding/Onboarding";
import Sidebar, { PALETTE_KEY } from "./features/sidebar/Sidebar";
import Chat from "./features/chat/Chat";
import CallPanel from "./features/call/CallPanel";
import Lightbox from "./features/chat/Lightbox";
import Settings from "./features/settings/Settings";
import MemberList from "./features/members/MemberList";
import CommandPalette from "./features/palette/CommandPalette";
import CreateChannel from "./features/sidebar/CreateChannel";
import InviteDialog from "./features/invite/InviteDialog";
import useMessages from "./state/useMessages";
import useTyping from "./state/useTyping";
import useMessageNotifications from "./state/useMessageNotifications";
import { mergeMessages, upsert } from "./lib/collections";
import { loadSettings, saveSettings } from "./lib/settings";
import { playCallSound } from "./lib/callSounds";
import Avatar, { presenceOf } from "./components/Avatar";
import { IconHash, IconPhone, IconPhoneOff, IconPlus, IconSettings, IconUserPlus, IconUsers } from "./components/icons";
import Leave, { Fold } from "./components/Leave";
import Toasts from "./components/Toasts";
import { toast } from "./lib/toast";
import { BootErrorScreen, SplashScreen } from "./components/screens";

const EMPTY_LIST = [];
const EMPTY_DRAFT = { text: "", pending: null, uploading: false };
// How long to keep a call on screen while the node is unreachable.
const CALL_GIVE_UP_MS = 30_000;
// names one call instance or one outgoing message (randomUUID needs HTTPS)
const newID = () => Date.now().toString(36) + Math.random().toString(36).slice(2);

export default function App() {
  const [user, setUser] = useState(null);
  const [booting, setBooting] = useState(true);
  const [keyRejected, setKeyRejected] = useState(false);
  const [channels, setChannels] = useState([]);
  const [friends, setFriends] = useState([]);
  const [activeID, setActiveID] = useState(null);
  const [drafts, setDrafts] = useState({});
  const [bootError, setBootError] = useState("");
  const { messages, setMessages, history, openTabs, loadHistory } = useMessages();
  const [typing, setTyping] = useTyping();
  const [connected, setConnected] = useState(false);
  const [lightbox, setLightbox] = useState(null); // { url, name }
  const [settings, setSettings] = useState(loadSettings); // mic/cam/sensitivity prefs
  const [dialog, setDialog] = useState(null); // null | palette | channel | invite | settings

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
  const [callSession, setCallSession] = useState("");

  const wsRef = useRef(null);
  const unsentRef = useRef(new Map()); // messages the node has not confirmed yet, by ref
  const callSessionRef = useRef("");
  const callRef = useRef(null);
  const callRoomRef = useRef(null);
  const callPeerIDs = useRef(new Set()); // peers in our call, to chime once per join/leave
  const pendingSignals = useRef([]);
  const active = channels.find((ch) => ch.id === activeID) || null;
  const callPeers = rosters[callChannel] || EMPTY_LIST;
  const { notifyMessage, unread } = useMessageNotifications({
    user,
    activeID,
    channels,
    friends,
    onOpen: (id) => openChannel({ id }),
  });

  const sendEvent = useCallback((evt) => {
    // a message is kept until the node confirms it, and resent after a reconnect
    if (evt.type === "message") {
      evt = { ...evt, ref: newID() };
      unsentRef.current.set(evt.ref, evt);
    }
    const ws = wsRef.current;
    if (ws && ws.readyState === WebSocket.OPEN) ws.send(JSON.stringify(evt));
  }, []);

  const upsertFriend = useCallback((f) => {
    setFriends((prev) => upsert(prev, f));
  }, []);

  const setCallRoom = useCallback((id) => {
    callRoomRef.current = id;
    pendingSignals.current = [];
    setCallChannel(id);
  }, []);

  // a new session remounts the call panel, with fresh WebRTC connections
  const startCallSession = useCallback(() => {
    callSessionRef.current = newID();
    setCallSession(callSessionRef.current);
    return callSessionRef.current;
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
          notifyMessage(msg);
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
          if (callRoomRef.current !== evt.channel_id) playCallSound("selfJoin");
          callPeerIDs.current = new Set(evt.peers.map((p) => p.id));
          setCallRoom(evt.channel_id);
          setRosters((prev) => ({ ...prev, [evt.channel_id]: evt.peers }));
          break;
        case "call.peer-joined":
          if (evt.channel_id === callRoomRef.current && !callPeerIDs.current.has(evt.peer.id)) {
            callPeerIDs.current.add(evt.peer.id);
            playCallSound("peerJoin");
          }
          setRosters((prev) => ({ ...prev, [evt.channel_id]: upsert(prev[evt.channel_id] || [], evt.peer) }));
          break;
        case "call.peer-left":
          if (evt.channel_id === callRoomRef.current && callPeerIDs.current.delete(evt.user_id)) {
            playCallSound("peerLeave");
          }
          setRosters((prev) => ({
            ...prev,
            [evt.channel_id]: (prev[evt.channel_id] || []).filter((x) => x.id !== evt.user_id),
          }));
          break;
        case "call.expired":
          // the node dropped our call while we were away: join it again
          if (callRoomRef.current === evt.channel_id) {
            pendingSignals.current = [];
            sendEvent({ type: "call.join", channel_id: evt.channel_id, session: startCallSession() });
          }
          break;
        case "call.ended":
          if (callRoomRef.current) playCallSound("selfLeave");
          setCallRoom(null);
          break;
        case "message.ack":
          unsentRef.current.delete(evt.ref);
          break;
        case "call.signal":
          if (callRoomRef.current && (!evt.channel_id || evt.channel_id === callRoomRef.current)) {
            if (callRef.current) callRef.current.onSignal(evt.from, evt.data);
            else pendingSignals.current.push(evt);
          }
          break;
        case "error": {
          toast(evt.message, "error");
          // a refused message goes back into its composer
          const failed = unsentRef.current.get(evt.ref);
          if (failed) {
            unsentRef.current.delete(evt.ref);
            setDrafts((prev) => {
              const draft = prev[failed.channel_id] || EMPTY_DRAFT;
              const text = [failed.body, draft.text].filter(Boolean).join("\n");
              return { ...prev, [failed.channel_id]: { ...draft, text } };
            });
          }
          break;
        }
      }
    },
    [setCallRoom, upsertFriend, sendEvent, startCallSession],
  );

  // one WebSocket per identified user, with reconnect + outbox
  useEffect(() => {
    if (!user) return;
    let closedByUs = false;
    let retryMs = 1000;
    let timer;
    let giveUp;

    function connect() {
      const proto = location.protocol === "https:" ? "wss:" : "ws:";
      const ws = new WebSocket(`${proto}//${location.host}/ws?key=${encodeURIComponent(getKey())}`);
      let friendChanges = new Map();
      wsRef.current = ws;
      ws.onopen = () => {
        if (closedByUs) return;
        setConnected(true);
        retryMs = 1000;
        clearTimeout(giveUp);
        giveUp = undefined;
        if (callRoomRef.current) {
          const room = callRoomRef.current;
          ws.send(
            JSON.stringify({ type: "call.join", channel_id: room, session: callSessionRef.current, resume: true }),
          );
        }
        unsentRef.current.forEach((evt) => ws.send(JSON.stringify(evt)));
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
            if (wsRef.current === ws) toast(err.message, "error");
          })
          .finally(() => {
            friendChanges = null;
          });
      };
      ws.onmessage = (e) => {
        if (wsRef.current !== ws) return;
        try {
          const evt = JSON.parse(e.data);
          if (evt.type === "friend.removed") friendChanges?.set(evt.id, null);
          if (evt.type === "friend.added" || evt.type === "peer.online" || evt.type === "peer.offline") {
            friendChanges?.set(evt.friend.id, evt.friend);
          }
          handleEvent(evt);
        } catch (err) {
          console.warn("bad ws frame", err);
        }
      };
      ws.onclose = () => {
        if (wsRef.current !== ws) return;
        setConnected(false);
        wsRef.current = null;
        setTyping({});
        // the call itself runs between browsers: keep it up while we reconnect
        const room = closedByUs ? null : callRoomRef.current;
        setRosters((prev) => (room ? { [room]: prev[room] || [] } : {}));
        if (room) {
          retryMs = Math.min(retryMs, 2000);
          giveUp ??= setTimeout(() => {
            playCallSound("selfLeave");
            setCallRoom(null);
          }, CALL_GIVE_UP_MS);
        }
        if (closedByUs) setCallRoom(null);
        else {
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
      clearTimeout(giveUp);
      wsRef.current?.close();
    };
  }, [user, handleEvent, setCallRoom]);

  // closing or reloading the tab leaves the call at once, without the grace period
  useEffect(() => {
    const leave = () => {
      if (callRoomRef.current) sendEvent({ type: "call.leave", channel_id: callRoomRef.current });
    };
    window.addEventListener("pagehide", leave);
    return () => window.removeEventListener("pagehide", leave);
  }, [sendEvent]);

  const openChannel = useCallback((ch) => {
    openTabs.current.add(ch.id);
    setActiveID(ch.id);
  }, []);

  // back to the list of chats, on screens too narrow to show both
  const closeChat = useCallback(() => {
    setActiveID(null);
  }, []);

  useEffect(() => {
    if (activeID && connected) loadHistory(activeID);
  }, [activeID, connected, loadHistory]);

  const updateDraft = useCallback((id, patch) => {
    setDrafts((prev) => ({ ...prev, [id]: { ...(prev[id] || EMPTY_DRAFT), ...patch } }));
  }, []);

  const createChannel = useCallback(
    async (name) => {
      const ch = await api("/api/channels", { method: "POST", body: { name } });
      setChannels((prev) => upsert(prev, ch));
      openChannel(ch);
    },
    [openChannel],
  );

  const openDM = useCallback(
    async (other) => {
      try {
        const ch = await api("/api/dm", { method: "POST", body: { user_id: other.id } });
        setChannels((prev) => upsert(prev, ch));
        openChannel(ch);
      } catch (e) {
        toast(e.message, "error");
      }
    },
    [openChannel],
  );

  const addFriend = useCallback(
    async (code) => {
      const f = await api("/api/friends", { method: "POST", body: { code } });
      upsertFriend(f);
      // a freshly linked friend may carry channels back to us
      const chs = await api("/api/channels");
      setChannels((prev) => chs.reduce(upsert, prev));
    },
    [upsertFriend],
  );

  const removeFriend = useCallback(async (id) => {
    await api(`/api/friends/${id}`, { method: "DELETE" });
    setFriends((prev) => prev.filter((f) => f.id !== id));
  }, []);

  const joinCall = useCallback(() => {
    if (!active || callChannel) return;
    sendEvent({ type: "call.join", channel_id: active.id, session: startCallSession() });
  }, [active, callChannel, sendEvent, startCallSession]);

  const leaveCall = useCallback(() => {
    sendEvent({ type: "call.leave", channel_id: callChannel });
    if (callRoomRef.current) playCallSound("selfLeave");
    setCallRoom(null);
  }, [callChannel, sendEvent, setCallRoom]);

  // how many messages are waiting, visible from any other tab
  const waiting = Object.values(unread).reduce((sum, n) => sum + n, 0);
  useEffect(() => {
    document.title = waiting ? `(${waiting}) cove` : "cove";
  }, [waiting]);

  // every chat in sidebar order, for the palette and Alt + Up / Down
  const chats = useMemo(
    () => [...channels.filter((c) => c.kind === "text"), ...channels.filter((c) => c.kind === "dm")],
    [channels],
  );

  useEffect(() => {
    if (!user) return;
    const onKey = (e) => {
      if ((e.metaKey || e.ctrlKey) && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setDialog((d) => (d === "palette" ? null : d || "palette"));
      } else if (e.altKey && !dialog && (e.key === "ArrowUp" || e.key === "ArrowDown") && chats.length) {
        e.preventDefault();
        const at = chats.findIndex((c) => c.id === activeID);
        const step = e.key === "ArrowDown" ? 1 : -1;
        openChannel(chats[at < 0 ? 0 : (at + step + chats.length) % chats.length]);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [user, dialog, chats, activeID, openChannel]);

  if (booting) return <SplashScreen />;
  if (keyRejected || !getKey()) {
    return <KeyGate rejected={keyRejected} />;
  }
  if (bootError) return <BootErrorScreen message={bootError} onRetry={boot} />;
  if (!user) {
    return <Onboarding onDone={boot} />;
  }

  const callChannelObj = channels.find((c) => c.id === callChannel) || null;

  const closeDialog = () => setDialog(null);

  function paletteItems() {
    const icon = (Icon) => <Icon className="h-4 w-4" />;
    const callHere = active && !callChannel && connected;
    const places = chats.map((ch) => {
      const dm = ch.kind === "dm";
      const friend = dm && friends.find((f) => f.id === ch.peer?.id);
      const name = dm ? friend?.name || ch.peer?.name || "direct message" : ch.name;
      return {
        id: ch.id,
        group: unread[ch.id] ? "Unread" : dm ? "Direct messages" : "Channels",
        name,
        icon: dm ? <Avatar id={ch.peer?.id} name={name} presence={presenceOf(friend)} /> : icon(IconHash),
        note: unread[ch.id] ? `${unread[ch.id]} new` : "",
        run: () => openChannel(ch),
      };
    });
    const written = new Set(chats.map((ch) => ch.peer?.id));
    const people = friends
      .filter((f) => !written.has(f.id))
      .map((f) => ({
        id: f.id,
        group: "Direct messages",
        name: f.name,
        icon: <Avatar id={f.id} name={f.name} presence={presenceOf(f)} />,
        run: () => openDM(f),
      }));
    const actions = [
      callHere && { id: "call", name: "Start or join the call here", icon: icon(IconPhone), run: joinCall },
      callChannel && { id: "leave", name: "Leave call", icon: icon(IconPhoneOff), run: leaveCall },
      { id: "channel", name: "Create a channel", icon: icon(IconPlus), run: () => setDialog("channel") },
      { id: "invite", name: "Invite a friend", icon: icon(IconUserPlus), run: () => setDialog("invite") },
      {
        id: "members",
        name: settings.memberList ? "Hide members" : "Show members",
        icon: icon(IconUsers),
        run: () => updateSettings({ memberList: !settings.memberList }),
      },
      { id: "settings", name: "Settings", icon: icon(IconSettings), run: () => setDialog("settings") },
    ];
    places.sort((a, b) => (b.group === "Unread") - (a.group === "Unread"));
    return [...places, ...people, ...actions.filter(Boolean).map((a) => ({ ...a, group: "Actions" }))];
  }

  // on a phone there is room for one thing: the open chat, or the list
  return (
    <div className="flex h-full overflow-hidden">
      <Sidebar
        me={user}
        channels={channels}
        friends={friends}
        active={active}
        connected={connected}
        unread={unread}
        rosters={rosters}
        callChannel={callChannel}
        onSelect={openChannel}
        onCreateChannel={() => setDialog("channel")}
        onOpenDM={openDM}
        onOpenPalette={() => setDialog("palette")}
        onOpenSettings={() => setDialog("settings")}
      />
      {/* the conversation and its members sit on one raised card */}
      <div
        className={
          "flex flex-1 overflow-hidden bg-ground max-md:animate-slide md:my-2 md:mr-2 md:rounded-2xl md:border md:border-line " +
          (active ? "" : "max-md:hidden")
        }
      >
        <main className="flex min-w-0 flex-1 flex-col">
          <Fold>
            {!connected && active && (
              <div
                role="status"
                className="flex items-center justify-center gap-2 border-b border-warn/20 bg-warn/10 py-1.5 font-ui text-xs text-warn"
              >
                <span className="h-1.5 w-1.5 animate-breathe rounded-full bg-warn" />
                Connection lost, reconnecting
              </div>
            )}
          </Fold>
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
              membersOpen={settings.memberList}
              onToggleMembers={() => updateSettings({ memberList: !settings.memberList })}
              onBack={closeChat}
              onJoinCall={joinCall}
              onOpenLightbox={(url, name) => setLightbox({ url, name })}
            />
          ) : (
            <div className="m-auto grid justify-items-center gap-4 p-6 text-center">
              <p className="text-soft">Pick a channel to start chatting</p>
              <button onClick={() => setDialog("palette")} className="btn">
                Jump to… <span className="kbd">{PALETTE_KEY}</span>
              </button>
            </div>
          )}
        </main>
        {active?.kind === "text" && (
          <MemberList
            open={settings.memberList}
            me={user}
            friends={friends}
            channels={channels}
            rosters={rosters}
            callChannel={callChannel}
            connected={connected}
            onOpenDM={openDM}
            onInvite={() => setDialog("invite")}
          />
        )}
      </div>
      {callChannelObj && (
        <CallPanel
          key={`${callChannel}:${callSession}`}
          panelRef={attachCallPanel}
          me={user}
          channel={callChannelObj}
          peers={callPeers}
          settings={settings}
          sendSignal={sendEvent}
          onLeave={leaveCall}
        />
      )}
      <Leave>
        {lightbox && <Lightbox url={lightbox.url} name={lightbox.name} onClose={() => setLightbox(null)} />}
      </Leave>
      <Leave>{dialog === "palette" && <CommandPalette items={paletteItems()} onClose={closeDialog} />}</Leave>
      <Leave>{dialog === "channel" && <CreateChannel onCreate={createChannel} onClose={closeDialog} />}</Leave>
      <Leave>{dialog === "invite" && <InviteDialog onAddFriend={addFriend} onClose={closeDialog} />}</Leave>
      <Leave>
        {dialog === "settings" && (
          <Settings
            settings={settings}
            onChange={updateSettings}
            friends={friends}
            onAddFriend={addFriend}
            onRemoveFriend={removeFriend}
            onClose={closeDialog}
          />
        )}
      </Leave>
      <Toasts />
    </div>
  );
}
