import { useEffect, useImperativeHandle, useRef, useState } from "react";
import { level, micConstraints } from "../audio";
import { loadVolumes, saveVolumes } from "../settings";
import { IconMaximize, IconMic, IconMicOff, IconMonitor, IconPhoneOff, IconRestore, IconVideo, IconVideoOff, IconVolume, IconVolumeOff } from "./icons";

// Mesh WebRTC call: one RTCPeerConnection per peer, signaling over the
// app's WebSocket with the perfect-negotiation pattern (the user with the
// lower id is the "polite" peer and yields on offer collisions). No STUN:
// every peer is on the tailnet, so host candidates are enough.
//
// The call UI is a tiny window manager, Hyprland-style: every participant
// (and the control dock) is a floating window — drag it by the header,
// resize it from the edges, click to stack it on top, double-click to
// maximize. Nothing is tiled automatically once you've placed it.
export default function CallPanel({ panelRef, me, channel, peers, settings, sendSignal, onLeave }) {
  const pcs = useRef(new Map()); // peerID -> {pc, polite, makingOffer, stream, analyser, videoEl}
  const micStream = useRef(null);
  const camStream = useRef(null);
  const screenStream = useRef(null);
  const [ready, setReady] = useState(false);
  const [micOn, setMicOn] = useState(true);
  const [camOn, setCamOn] = useState(false);
  const [sharing, setSharing] = useState(false);
  const [videoPeers, setVideoPeers] = useState([]); // peer ids currently sending video
  const [screenPeers, setScreenPeers] = useState([]); // peer ids currently screen sharing
  const [localVideo, setLocalVideo] = useState(null);
  const [err, setErr] = useState("");
  // per-peer playback volume (peer id -> 0..2), persisted across calls
  const [volumes, setVolumes] = useState(loadVolumes);
  const volumesRef = useRef(volumes);
  volumesRef.current = volumes;
  const [volOpen, setVolOpen] = useState(null); // peer id whose popover is open
  const [volAnchor, setVolAnchor] = useState(null); // {right, bottom} in viewport coords

  // floating windows: key "me" | peer id -> {x, y, w, h, z, max}
  const [tiles, setTiles] = useState({});
  const [dockPos, setDockPos] = useState(null); // null = default bottom-left spot
  const zTop = useRef(1);
  const spawnCount = useRef(0);
  const dockRef = useRef(null);
  // talking detection: one shared AudioContext, one analyser per participant
  const audioCtx = useRef(null);
  const localAnalyser = useRef(null);
  const speakState = useRef({}); // key -> {on, quiet}
  const [speaking, setSpeaking] = useState({}); // key -> bool
  const thresholdRef = useRef(settings.threshold); // live-tunable from settings
  thresholdRef.current = settings.threshold;

  const signal = (to, data) => sendSignal({ type: "call.signal", to, data });

  function makeAnalyser(stream) {
    if (!audioCtx.current) audioCtx.current = new AudioContext();
    audioCtx.current.resume().catch(() => {});
    const src = audioCtx.current.createMediaStreamSource(stream);
    const an = audioCtx.current.createAnalyser();
    an.fftSize = 512;
    src.connect(an);
    return { src, an, buf: new Uint8Array(an.fftSize) };
  }

  // Route a remote tile's <video> element audio through the shared AudioContext
  // so a per-peer GainNode can shape it (0–200%). The talking analyser taps
  // the raw stream upstream, so the ring keeps working at any volume. Both
  // ontrack and the video ref can fire first — wire whichever comes second,
  // never twice (createMediaElementSource throws on a second call).
  function wirePlayback(entry) {
    if (!entry.videoEl || entry.wired || !audioCtx.current) return;
    entry.wired = true;
    const src = audioCtx.current.createMediaElementSource(entry.videoEl);
    entry.gain = audioCtx.current.createGain();
    entry.gain.gain.value = volumesRef.current[entry.id] ?? 1;
    src.connect(entry.gain);
    entry.gain.connect(audioCtx.current.destination);
  }

  function setPeerVolume(pid, v) {
    setVolumes((s) => {
      const next = { ...s, [pid]: v };
      saveVolumes(next);
      return next;
    });
    const g = pcs.current.get(pid)?.gain;
    if (g && audioCtx.current) g.gain.setTargetAtTime(v, audioCtx.current.currentTime, 0.03); // ramp: no zipper noise while dragging
  }

  function createPeer(p) {
    const pc = new RTCPeerConnection();
    const entry = {
      id: p.id,
      pc,
      polite: me.id < p.id,
      makingOffer: false,
      stream: new MediaStream(),
      analyser: null,
      videoEl: null,
      gain: null,
      wired: false,
    };
    pcs.current.set(p.id, entry);

    micStream.current?.getTracks().forEach((t) => pc.addTrack(t, micStream.current));
    // a peer that joins mid-share gets the screen, not the camera
    if (screenStream.current) {
      pc.addTrack(screenStream.current.getVideoTracks()[0], screenStream.current);
    } else if (camOn && camStream.current) {
      pc.addTrack(camStream.current.getVideoTracks()[0], camStream.current);
    }

    pc.onnegotiationneeded = async () => {
      try {
        entry.makingOffer = true;
        await pc.setLocalDescription(await pc.createOffer());
        signal(p.id, { description: pc.localDescription });
      } catch (e) {
        console.error("negotiation failed", e);
      } finally {
        entry.makingOffer = false;
      }
    };

    pc.onicecandidate = (e) => {
      if (e.candidate) signal(p.id, { candidate: e.candidate });
    };

    pc.ontrack = (e) => {
      entry.stream.addTrack(e.track);
      if (e.track.kind === "audio" && !entry.analyser) entry.analyser = makeAnalyser(entry.stream);
      if (e.track.kind === "video") {
        setVideoPeers((v) => (v.includes(p.id) ? v : [...v, p.id]));
        e.track.onended = () => setVideoPeers((v) => v.filter((id) => id !== p.id));
      }
      if (entry.videoEl) entry.videoEl.srcObject = entry.stream;
      wirePlayback(entry);
    };

    pc.onconnectionstatechange = () => {
      if (pc.connectionState === "failed") {
        pc.close();
        entry.gain?.disconnect();
        pcs.current.delete(p.id);
      }
    };
  }

  // keep one PC per current peer, drop the rest
  useEffect(() => {
    if (!ready) return;
    for (const [id, entry] of pcs.current) {
      if (!peers.some((p) => p.id === id)) {
        entry.pc.close();
        entry.analyser?.src.disconnect();
        entry.gain?.disconnect();
        delete speakState.current[id];
        if (volOpen === id) setVolOpen(null);
        pcs.current.delete(id);
      }
    }
    for (const p of peers) {
      if (!pcs.current.has(p.id)) createPeer(p);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [peers, ready]);

  // every participant gets a floating window; new ones cascade in from the
  // top-right, placed windows are never moved by the app
  useEffect(() => {
    setTiles((t) => {
      const want = ["me", ...peers.map((p) => String(p.id))];
      const next = {};
      let changed = false;
      for (const k of want) {
        if (t[k]) {
          next[k] = t[k];
          continue;
        }
        const i = spawnCount.current++;
        next[k] = {
          x: Math.max(16, window.innerWidth - 344 - (i % 5) * 24),
          y: 24 + (i % 5) * 24,
          w: 320,
          h: 212,
          z: ++zTop.current,
          max: null,
        };
        changed = true;
      }
      if (Object.keys(next).length !== Object.keys(t).length) changed = true; // someone left
      return changed ? next : t;
    });
  }, [peers]);

  // keep maximized windows fitted when the viewport itself changes
  useEffect(() => {
    const onResize = () =>
      setTiles((t) => {
        let changed = false;
        const next = { ...t };
        for (const k of Object.keys(next)) {
          if (next[k].max) {
            next[k] = { ...next[k], w: window.innerWidth - 32, h: window.innerHeight - 32 };
            changed = true;
          }
        }
        return changed ? next : t;
      });
    window.addEventListener("resize", onResize);
    return () => window.removeEventListener("resize", onResize);
  }, []);

  // talking indicator: RMS of each audio stream, with hysteresis so the ring
  // doesn't flicker between syllables (quiet for >350ms = stopped talking)
  useEffect(() => {
    if (!ready) return;
    const id = setInterval(() => {
      const next = {};
      const check = (key, an) => {
        const now = performance.now();
        let s = speakState.current[key];
        if (!s) s = speakState.current[key] = { on: false, quiet: now };
        if (an && level(an) > thresholdRef.current) {
          s.on = true;
          s.quiet = now;
        } else if (s.on && now - s.quiet > 350) {
          s.on = false;
        }
        next[key] = s.on;
      };
      check("me", localAnalyser.current);
      for (const [pid, entry] of pcs.current) check(pid, entry.analyser);
      setSpeaking((prev) => {
        const keys = Object.keys(next);
        if (keys.length === Object.keys(prev).length && keys.every((k) => prev[k] === next[k])) return prev;
        return next;
      });
    }, 120);
    return () => clearInterval(id);
  }, [ready]);

  // acquire the mic on mount; release everything on unmount
  useEffect(() => {
    let cancelled = false;
    navigator.mediaDevices
      .getUserMedia({ audio: micConstraints(settings) })
      .then((stream) => {
        if (cancelled) {
          stream.getTracks().forEach((t) => t.stop());
          return;
        }
        micStream.current = stream;
        localAnalyser.current = makeAnalyser(stream);
        setReady(true);
      })
      .catch((e) => setErr("Microphone unavailable: " + e.message));
    return () => {
      cancelled = true;
      pcs.current.forEach(({ pc }) => pc.close());
      pcs.current.clear();
      micStream.current?.getTracks().forEach((t) => t.stop());
      camStream.current?.getTracks().forEach((t) => t.stop());
      screenStream.current?.getTracks().forEach((t) => t.stop());
      localAnalyser.current?.src.disconnect();
      audioCtx.current?.close();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useImperativeHandle(panelRef, () => ({
    onSignal: async (from, data) => {
      const entry = pcs.current.get(from);
      if (!entry) return;
      const { pc } = entry;
      try {
        if (data.description) {
          const isOffer = data.description.type === "offer";
          const collision = isOffer && (entry.makingOffer || pc.signalingState !== "stable");
          if (!entry.polite && collision) return; // impolite peer ignores the glare
          await pc.setRemoteDescription(data.description);
          if (isOffer) {
            await pc.setLocalDescription(await pc.createAnswer());
            signal(from, { description: pc.localDescription });
          }
        } else if (data.candidate) {
          await pc.addIceCandidate(data.candidate);
        } else if (data.videoOff) {
          setVideoPeers((v) => v.filter((id) => id !== from));
          setScreenPeers((s) => s.filter((id) => id !== from));
        } else if (data.screen !== undefined) {
          setScreenPeers((s) => (data.screen ? (s.includes(from) ? s : [...s, from]) : s.filter((id) => id !== from)));
        }
      } catch (e) {
        console.error("signal failed", e);
      }
    },
  }));

  function toggleMic() {
    const next = !micOn;
    micStream.current?.getAudioTracks().forEach((t) => (t.enabled = next));
    setMicOn(next);
  }

  async function toggleVideo() {
    if (camOn) {
      if (!screenStream.current) {
        for (const [id, entry] of pcs.current) {
          for (const sender of entry.pc.getSenders()) {
            if (sender.track?.kind === "video") {
              sender.track.stop();
              entry.pc.removeTrack(sender);
              signal(id, { videoOff: true });
            }
          }
        }
        setLocalVideo(null);
      }
      // while sharing, the screen track holds the video slot; the camera just
      // stops as a source, and stopping the share later falls back to no video
      camStream.current?.getTracks().forEach((t) => t.stop());
      camStream.current = null;
      setCamOn(false);
      return;
    }
    try {
      const stream = await navigator.mediaDevices.getUserMedia({
        video: { deviceId: settings.camId ? { ideal: settings.camId } : undefined, width: 1280, height: 720 },
      });
      camStream.current = stream;
      if (!screenStream.current) {
        pcs.current.forEach(({ pc }) => pc.addTrack(stream.getVideoTracks()[0], stream));
        setLocalVideo(stream);
      }
      setCamOn(true);
    } catch (e) {
      setErr("Camera unavailable: " + e.message);
    }
  }

  async function toggleScreen() {
    if (screenStream.current) return stopScreenShare();
    try {
      const stream = await navigator.mediaDevices.getDisplayMedia({ video: true });
      screenStream.current = stream;
      const track = stream.getVideoTracks()[0];
      track.onended = stopScreenShare; // browser's own "Stop sharing" control
      for (const [id, entry] of pcs.current) {
        const sender = entry.pc.getSenders().find((s) => s.track?.kind === "video");
        if (sender) sender.replaceTrack(track); // swap in place, no renegotiation
        else entry.pc.addTrack(track, stream); // camera was off: needs an offer
        signal(id, { screen: true });
      }
      setLocalVideo(stream);
      setSharing(true);
    } catch (e) {
      if (e.name !== "NotAllowedError") setErr("Screen share failed: " + e.message); // NotAllowedError = picker dismissed
    }
  }

  function stopScreenShare() {
    if (!screenStream.current) return; // guard: onended + button click can both fire
    screenStream.current.getTracks().forEach((t) => t.stop());
    screenStream.current = null;
    const camTrack = camStream.current?.getVideoTracks()[0] || null;
    for (const [id, entry] of pcs.current) {
      const sender = entry.pc.getSenders().find((s) => s.track?.kind === "video");
      if (!sender) continue;
      if (camTrack) {
        sender.replaceTrack(camTrack);
        signal(id, { screen: false });
      } else {
        entry.pc.removeTrack(sender);
        signal(id, { videoOff: true });
      }
    }
    setLocalVideo(camStream.current || null);
    setSharing(false);
  }

  // ── floating window gestures ─────────────────────────────────────
  const bringToFront = (key) =>
    setTiles((t) => {
      const g = t[key];
      if (!g || g.z === zTop.current) return t;
      return { ...t, [key]: { ...g, z: ++zTop.current } };
    });

  // drag/resize a tile; a maximized window restores itself first, then follows
  // the cursor from its restored geometry
  function beginTileGesture(e, key, mode) {
    if (e.button !== 0) return;
    e.preventDefault();
    e.stopPropagation();
    const cur = tiles[key];
    if (!cur) return;
    let start = cur;
    if (cur.max) {
      start = { ...cur, ...cur.max, max: null };
      setTiles((t) => ({ ...t, [key]: start }));
    }
    const sx = e.clientX;
    const sy = e.clientY;
    const clamp = (v, lo, hi) => Math.min(Math.max(v, lo), hi);
    const move = (ev) => {
      const dx = ev.clientX - sx;
      const dy = ev.clientY - sy;
      setTiles((t) => {
        const g = t[key];
        if (!g) return t;
        if (mode === "move") {
          // keep 80px on screen so a window can always be grabbed back
          return {
            ...t,
            [key]: {
              ...g,
              x: clamp(start.x + dx, 80 - start.w, window.innerWidth - 80),
              y: clamp(start.y + dy, 0, window.innerHeight - 40),
            },
          };
        }
        return {
          ...t,
          [key]: {
            ...g,
            w: mode === "e" || mode === "se" ? clamp(start.w + dx, 240, window.innerWidth - start.x) : start.w,
            h: mode === "s" || mode === "se" ? clamp(start.h + dy, 180, window.innerHeight - start.y) : start.h,
          },
        };
      });
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  }

  function toggleTileMax(key) {
    setTiles((t) => {
      const g = t[key];
      if (!g) return t;
      if (g.max) {
        return { ...t, [key]: { ...g, ...g.max, max: null, z: ++zTop.current } };
      }
      return {
        ...t,
        [key]: {
          ...g,
          max: { x: g.x, y: g.y, w: g.w, h: g.h },
          x: 16,
          y: 16,
          w: window.innerWidth - 32,
          h: window.innerHeight - 32,
          z: ++zTop.current,
        },
      };
    });
  }

  // the control dock is draggable too; null position = default bottom-left
  function beginDockGesture(e) {
    if (e.button !== 0 || !dockRef.current) return;
    e.preventDefault();
    const start = dockRef.current.getBoundingClientRect();
    const sx = e.clientX;
    const sy = e.clientY;
    const clamp = (v, lo, hi) => Math.min(Math.max(v, lo), hi);
    const move = (ev) =>
      setDockPos({
        x: clamp(start.left + ev.clientX - sx, 80 - start.width, window.innerWidth - 80),
        y: clamp(start.top + ev.clientY - sy, 0, window.innerHeight - 48),
      });
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  }

  const tileBody = (key, g) => {
    const isMe = key === "me";
    const p = isMe ? null : peers.find((x) => String(x.id) === key);
    if (!p && !isMe) return null; // peer left; the tiles effect drops the window shortly
    const entry = isMe ? null : pcs.current.get(p.id);
    const screen = isMe ? sharing : screenPeers.includes(p.id);
    const hasVideo = isMe ? (camOn || sharing) && !!localVideo : videoPeers.includes(p.id);
    const name = isMe ? me.name : p.name;
    const talking = !!speaking[key];
    return (
      <div
        key={key}
        onPointerDownCapture={() => bringToFront(key)}
        className={
          "pop-in pointer-events-auto absolute flex flex-col overflow-hidden rounded-xl bg-card ring-1 transition-shadow duration-200 " +
          (talking
            ? "ring-2 ring-ok shadow-[0_0_0_3px_rgba(115,168,139,0.3),0_18px_40px_rgba(0,0,0,0.5)]"
            : "ring-white/10 shadow-[0_18px_40px_rgba(0,0,0,0.5)]")
        }
        style={{ left: g.x, top: g.y, width: g.w, height: g.h, zIndex: g.z }}
      >
        <div
          onPointerDown={(e) => beginTileGesture(e, key, "move")}
          onDoubleClick={toggleTileMax}
          title="Drag to move · double-click to maximize"
          className="flex h-8 shrink-0 cursor-grab touch-none select-none items-center gap-2 border-b border-white/[0.08] bg-pop px-2 active:cursor-grabbing"
        >
          <span className={"h-2 w-2 shrink-0 rounded-full " + (isMe && !ready ? "bg-warn" : "bg-ok") + (talking ? " pulse-soft" : "")} />
          <span className="truncate font-ui text-xs font-semibold text-bright">{name}</span>
          {isMe && !micOn && <IconMicOff className="h-3 w-3 shrink-0 text-bad" />}
          {screen && <IconMonitor className="h-3 w-3 shrink-0 text-ok" />}
          <div className="flex-1" />
          {!isMe && (
            <button
              onPointerDown={(e) => e.stopPropagation()}
              onClick={(e) => {
                if (volOpen === p.id) return setVolOpen(null);
                const r = e.currentTarget.getBoundingClientRect();
                setVolAnchor({ right: r.right, bottom: r.bottom });
                setVolOpen(p.id);
              }}
              title="Participant volume"
              aria-label={`Volume for ${name}`}
              className={"flex h-8 w-8 shrink-0 items-center justify-center rounded-lg transition hover:bg-white/[0.06] " + ((volumes[p.id] ?? 1) === 0 ? "text-bad" : "text-mute hover:text-bright")}
            >
              {(volumes[p.id] ?? 1) === 0 ? <IconVolumeOff className="h-4 w-4" /> : <IconVolume className="h-4 w-4" />}
            </button>
          )}
          <button
            onPointerDown={(e) => e.stopPropagation()}
            onClick={() => toggleTileMax(key)}
            title={g.max ? "Restore size" : "Maximize"}
            aria-label={g.max ? "Restore size" : "Maximize"}
            className="flex h-8 w-8 items-center justify-center rounded-lg text-mute transition hover:bg-white/[0.06] hover:text-bright"
          >
            {g.max ? <IconRestore className="h-4 w-4" /> : <IconMaximize className="h-4 w-4" />}
          </button>
        </div>
        <div className="relative min-h-0 flex-1 bg-deep">
          <video
            autoPlay
            playsInline
            muted={isMe}
            onDoubleClick={toggleTileMax}
            ref={(el) => {
              if (!el) return;
              if (isMe) {
                if (localVideo && el.srcObject !== localVideo) el.srcObject = localVideo;
              } else if (entry) {
                entry.videoEl = el;
                if (entry.stream.getTracks().length) el.srcObject = entry.stream;
                wirePlayback(entry);
              }
            }}
            className={
              "absolute inset-0 h-full w-full " +
              (screen ? "object-contain" : isMe ? "object-cover -scale-x-100" : "object-cover")
            }
          />
          {!hasVideo && (
            <div className="absolute inset-0 flex items-center justify-center bg-deep">
              <span className="flex h-12 w-12 items-center justify-center rounded-full bg-line font-ui text-lg font-bold text-dim">
                {name[0].toUpperCase()}
              </span>
            </div>
          )}
          {/* resize zones: right edge, bottom edge, corner (with a subtle grip) */}
          <div onPointerDown={(e) => beginTileGesture(e, key, "e")} className="absolute inset-y-0 right-0 z-10 w-2 cursor-ew-resize touch-none" />
          <div onPointerDown={(e) => beginTileGesture(e, key, "s")} className="absolute inset-x-0 bottom-0 z-10 h-2 cursor-ns-resize touch-none" />
          <div onPointerDown={(e) => beginTileGesture(e, key, "se")} className="absolute bottom-0 right-0 z-20 flex h-4 w-4 cursor-nwse-resize touch-none items-end justify-end">
            <span aria-hidden="true" className="m-1 h-2 w-2 border-b border-r border-white/25" />
          </div>
        </div>
      </div>
    );
  };

  return (
    <>
      {/* floating participant windows — the dock (z-40) and image preview
          (z-50) always stay reachable above them */}
      <div className="pointer-events-none fixed inset-0 z-30">
        {Object.entries(tiles).map(([key, g]) => tileBody(key, g))}
      </div>

      {/* per-peer volume popover: anchored under the tile's speaker button,
          closed by clicking anywhere else */}
      {volOpen && volAnchor && peers.some((p) => p.id === volOpen) && (
        <>
          <div className="fixed inset-0 z-40" onClick={() => setVolOpen(null)} />
          <div
            onPointerDown={(e) => e.stopPropagation()}
            className="pop-in fixed z-50 flex w-52 items-center gap-2 rounded-xl border border-line bg-pop/95 px-3 py-2 shadow-[0_18px_40px_rgba(0,0,0,0.5)] backdrop-blur-md"
            style={{ top: volAnchor.bottom + 4, left: Math.max(8, volAnchor.right - 208) }}
          >
            <IconVolume className="h-4 w-4 shrink-0 text-mute" />
            <input
              type="range"
              min="0"
              max="2"
              step="0.05"
              value={volumes[volOpen] ?? 1}
              onChange={(e) => setPeerVolume(volOpen, Number(e.target.value))}
              aria-label="Participant volume"
              className="w-28 accent-ok"
            />
            <span className="w-10 shrink-0 text-right font-ui text-xs text-dim">{Math.round((volumes[volOpen] ?? 1) * 100)}%</span>
          </div>
        </>
      )}

      <div
        ref={dockRef}
        className="fade-in fixed bottom-4 left-64 z-40 w-80 rounded-xl border border-line bg-card/95 p-3 shadow-[0_18px_40px_rgba(0,0,0,0.4)] backdrop-blur-md"
        style={dockPos ? { left: dockPos.x, top: dockPos.y, bottom: "auto" } : undefined}
      >
        <div
          onPointerDown={beginDockGesture}
          title="Drag to move the dock"
          className="mb-3 flex cursor-grab touch-none select-none items-center gap-2 active:cursor-grabbing"
        >
          <span className={"h-2 w-2 shrink-0 rounded-full " + (ready ? "pulse-soft bg-ok" : "bg-warn")} />
          <span className="truncate font-ui text-xs font-semibold uppercase tracking-widest text-bright">
            {channel.kind === "dm" ? "DM call" : "#" + channel.name}
          </span>
          <div className="flex-1" />
          <span className="shrink-0 font-ui text-xs text-mute">{peers.length + 1} total</span>
        </div>

        {err && (
          <div className="mb-3 rounded-lg border border-bad/25 bg-bad/10 px-3 py-2 font-ui text-xs text-bad" role="alert">
            {err}
          </div>
        )}
        {!ready && !err && (
          <div className="mb-3 flex items-center gap-2 rounded-lg border border-warn/20 bg-warn/10 px-3 py-2 font-ui text-xs text-warn">
            <span className="pulse-soft h-2 w-2 shrink-0 rounded-full bg-warn" />
            waiting for microphone…
          </div>
        )}

        <div className="flex justify-center">
          <div className="flex items-center gap-1 rounded-full border border-white/[0.08] bg-pop/90 p-1">
            <button
              onClick={toggleMic}
              title={micOn ? "Mute microphone" : "Unmute microphone"}
              aria-label={micOn ? "Mute microphone" : "Unmute microphone"}
              className={
                "flex h-10 w-10 items-center justify-center rounded-full transition-all duration-200 active:scale-95 " +
                (micOn
                  ? "text-dim hover:bg-white/[0.08] hover:text-bright"
                  : "bg-bad/15 text-bad hover:bg-bad/25")
              }
            >
              {micOn ? <IconMic className="h-5 w-5" /> : <IconMicOff className="h-5 w-5" />}
            </button>
            <button
              onClick={toggleVideo}
              title={camOn ? "Turn camera off" : "Turn camera on"}
              aria-label={camOn ? "Turn camera off" : "Turn camera on"}
              className={
                "flex h-10 w-10 items-center justify-center rounded-full transition-all duration-200 active:scale-95 " +
                (camOn
                  ? "bg-line text-bright hover:bg-white/[0.1]"
                  : "text-mute hover:bg-white/[0.06] hover:text-dim")
              }
            >
              {camOn ? <IconVideo className="h-5 w-5" /> : <IconVideoOff className="h-5 w-5" />}
            </button>
            <button
              onClick={toggleScreen}
              title={sharing ? "Stop screen share" : "Share screen"}
              aria-label={sharing ? "Stop screen share" : "Share screen"}
              className={
                "flex h-10 w-10 items-center justify-center rounded-full transition-all duration-200 active:scale-95 " +
                (sharing
                  ? "bg-ok/15 text-ok hover:bg-ok/25"
                  : "text-mute hover:bg-white/[0.06] hover:text-dim")
              }
            >
              <IconMonitor className="h-5 w-5" />
            </button>
            <button
              onClick={onLeave}
              title="Leave call"
              aria-label="Leave call"
              className="flex h-10 w-10 items-center justify-center rounded-full bg-bad text-deep transition-all duration-200 hover:opacity-85 active:scale-95"
            >
              <IconPhoneOff className="h-5 w-5" />
            </button>
          </div>
        </div>
      </div>
    </>
  );
}