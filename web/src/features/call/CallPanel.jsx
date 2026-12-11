import { useEffect, useImperativeHandle, useLayoutEffect, useRef, useState } from "react";
import { level, micConstraints } from "../../lib/audio";
import { loadVolumes, saveVolumes } from "../../lib/settings";
import {
  IconMaximize,
  IconMic,
  IconMicOff,
  IconMonitor,
  IconPhoneOff,
  IconRestore,
  IconVideo,
  IconVideoOff,
  IconVolume,
  IconVolumeOff,
} from "../../components/icons";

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
  const pcs = useRef(new Map());
  const queuedSignals = useRef(new Map());
  const mounted = useRef(false);
  const micStream = useRef(null);
  const micEnabled = useRef(true);
  const camStream = useRef(null);
  const screenStream = useRef(null);
  const captureBusy = useRef(false);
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
  const [mutedPeers, setMutedPeers] = useState(() => new Set());
  const [allMuted, setAllMuted] = useState(false);
  const playback = useRef({ volumes, mutedPeers, allMuted });
  const [volOpen, setVolOpen] = useState(null); // peer id whose popover is open
  const [volAnchor, setVolAnchor] = useState(null);

  // floating windows: key "me" | peer id -> {x, y, w, h, z, max}
  const [tiles, setTiles] = useState({});
  const [dockPos, setDockPos] = useState(null); // null = default bottom-left spot
  const zTop = useRef(1);
  const spawnCount = useRef(0);
  const dockRef = useRef(null);
  const stopGesture = useRef(null);
  // talking detection: one shared AudioContext, one analyser per participant
  const audioCtx = useRef(null);
  const localAnalyser = useRef(null);
  const speakState = useRef({}); // key -> {on, quiet}
  const [speaking, setSpeaking] = useState({}); // key -> bool
  const thresholdRef = useRef(settings.threshold); // live-tunable from settings
  thresholdRef.current = settings.threshold;

  const signal = (to, data) => sendSignal({ type: "call.signal", channel_id: channel.id, to, data });

  function makeAnalyser(stream) {
    if (!audioCtx.current) {
      audioCtx.current = new AudioContext();
      // route call audio to the chosen output device (Chrome 110+; system default elsewhere)
      if (audioCtx.current.setSinkId && settings.speakerId)
        audioCtx.current.setSinkId(settings.speakerId).catch(() => {});
    }
    audioCtx.current.resume().catch(() => {});
    const src = audioCtx.current.createMediaStreamSource(stream);
    const an = audioCtx.current.createAnalyser();
    an.fftSize = 512;
    src.connect(an);
    return { src, an, buf: new Uint8Array(an.fftSize) };
  }

  function playbackVolume(id) {
    const { volumes, mutedPeers, allMuted } = playback.current;
    return allMuted || mutedPeers.has(id) ? 0 : (volumes[id] ?? 1);
  }

  useLayoutEffect(() => {
    playback.current = { volumes, mutedPeers, allMuted };
    if (!audioCtx.current) return;
    const now = audioCtx.current.currentTime;
    for (const { id, gain } of pcs.current.values()) {
      if (!gain) continue;
      const volume = playbackVolume(id);
      gain.gain.cancelScheduledValues(now);
      if (volume === 0) gain.gain.setValueAtTime(0, now);
      else gain.gain.setTargetAtTime(volume, now, 0.03);
    }
  }, [volumes, mutedPeers, allMuted]);

  function wirePlayback(entry, track) {
    entry.analyser = makeAnalyser(new MediaStream([track]));
    entry.gain = audioCtx.current.createGain();
    entry.gain.gain.value = playbackVolume(entry.id);
    entry.analyser.an.connect(entry.gain);
    entry.gain.connect(audioCtx.current.destination);
  }

  function setPeerVolume(pid, v) {
    setVolumes((s) => {
      const next = { ...s, [pid]: v };
      saveVolumes(next);
      return next;
    });
  }

  function togglePeerMute(id) {
    setMutedPeers((muted) => {
      const next = new Set(muted);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  }

  function createPeer(p) {
    const pc = new RTCPeerConnection();
    const entry = {
      id: p.id,
      pc,
      polite: me.id < p.id,
      makingOffer: false,
      settingAnswer: false,
      ignoreOffer: false,
      signals: Promise.resolve(),
      videoStream: null,
      videoSender: null,
      analyser: null,
      videoEl: null,
      gain: null,
    };
    pcs.current.set(p.id, entry);

    const micTrack = micStream.current?.getAudioTracks()[0];
    if (micTrack) {
      pc.addTrack(micTrack, micStream.current);
    } else if (!entry.polite) {
      pc.addTransceiver("audio", { direction: "recvonly" });
    }
    const video = screenStream.current || camStream.current;
    if (video) {
      setPeerVideo(entry, video);
      if (screenStream.current) signal(p.id, { screen: true });
    }

    pc.onnegotiationneeded = async () => {
      try {
        entry.makingOffer = true;
        await pc.setLocalDescription();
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
      if (e.track.kind === "audio" && !entry.analyser) wirePlayback(entry, e.track);
      if (e.track.kind === "video") {
        const stream = new MediaStream([e.track]);
        entry.videoStream = stream;
        if (entry.videoEl) entry.videoEl.srcObject = stream;
        const show = () => {
          if (entry.videoStream === stream) setVideoPeers((v) => (v.includes(p.id) ? v : [...v, p.id]));
        };
        const hide = () => {
          if (entry.videoStream === stream) setVideoPeers((v) => v.filter((id) => id !== p.id));
        };
        show();
        e.track.onunmute = show;
        e.track.onmute = hide;
        e.track.onended = hide;
      }
    };

    pc.onconnectionstatechange = () => {
      if (pc.connectionState === "failed") {
        pc.restartIce();
      }
    };
    for (const data of queuedSignals.current.get(p.id) || []) receiveSignal(p.id, data);
    queuedSignals.current.delete(p.id);
  }

  // keep one PC per current peer, drop the rest
  useEffect(() => {
    for (const [id, entry] of pcs.current) {
      if (!peers.some((p) => p.id === id)) {
        entry.pc.close();
        entry.analyser?.src.disconnect();
        entry.gain?.disconnect();
        delete speakState.current[id];
        if (volOpen === id) setVolOpen(null);
        pcs.current.delete(id);
        setVideoPeers((v) => v.filter((pid) => pid !== id));
        setScreenPeers((s) => s.filter((pid) => pid !== id));
      }
    }
    for (const p of peers) {
      if (!pcs.current.has(p.id)) createPeer(p);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [peers]);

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
  }, []);

  // acquire the mic on mount; release everything on unmount
  useEffect(() => {
    mounted.current = true;
    const devices = navigator.mediaDevices;
    if (!devices?.getUserMedia) {
      setErr("Microphone access requires localhost or HTTPS");
    } else {
      devices
        .getUserMedia({ audio: micConstraints(settings) })
        .then((stream) => {
          if (!mounted.current) {
            stream.getTracks().forEach((t) => t.stop());
            return;
          }
          micStream.current = stream;
          const track = stream.getAudioTracks()[0];
          track.enabled = micEnabled.current;
          localAnalyser.current = makeAnalyser(stream);
          setReady(true);
          for (const { pc } of pcs.current.values()) {
            const audio = pc.getTransceivers().find((t) => t.receiver.track.kind === "audio");
            if (audio) {
              audio.direction = "sendrecv";
              audio.sender.replaceTrack(track).catch(console.error);
            } else {
              pc.addTrack(track, stream);
            }
          }
        })
        .catch((e) => {
          if (mounted.current) setErr("Microphone unavailable: " + e.message);
        });
    }
    return () => {
      mounted.current = false;
      stopGesture.current?.();
      pcs.current.forEach(({ pc }) => pc.close());
      pcs.current.clear();
      micStream.current?.getTracks().forEach((t) => t.stop());
      camStream.current?.getTracks().forEach((t) => t.stop());
      screenStream.current?.getTracks().forEach((t) => t.stop());
      localAnalyser.current?.src.disconnect();
      audioCtx.current?.close().catch(() => {});
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  function receiveSignal(from, data) {
    const entry = pcs.current.get(from);
    if (!entry) {
      const queue = queuedSignals.current.get(from) || [];
      queuedSignals.current.set(from, [...queue, data]);
      return;
    }
    const { pc } = entry;
    entry.signals = entry.signals.then(async () => {
      if (pc.signalingState === "closed") return;
      try {
        if (data.description) {
          const isOffer = data.description.type === "offer";
          const readyForOffer = !entry.makingOffer && (pc.signalingState === "stable" || entry.settingAnswer);
          entry.ignoreOffer = !entry.polite && isOffer && !readyForOffer;
          if (entry.ignoreOffer) return;
          entry.settingAnswer = !isOffer;
          try {
            await pc.setRemoteDescription(data.description);
          } finally {
            entry.settingAnswer = false;
          }
          if (isOffer) {
            await pc.setLocalDescription();
            signal(from, { description: pc.localDescription });
          }
        } else if (data.candidate) {
          if (!entry.ignoreOffer) await pc.addIceCandidate(data.candidate);
        } else if (data.videoOff) {
          setVideoPeers((v) => v.filter((id) => id !== from));
          setScreenPeers((s) => s.filter((id) => id !== from));
        } else if (data.screen !== undefined) {
          setScreenPeers((s) => (data.screen ? (s.includes(from) ? s : [...s, from]) : s.filter((id) => id !== from)));
          if (data.videoOn) setVideoPeers((v) => (v.includes(from) ? v : [...v, from]));
        }
      } catch (e) {
        console.error("signal failed", e);
      }
    });
  }

  useImperativeHandle(panelRef, () => ({ onSignal: receiveSignal }));

  function toggleMic() {
    const next = !micOn;
    micEnabled.current = next;
    micStream.current?.getAudioTracks().forEach((t) => (t.enabled = next));
    setMicOn(next);
  }

  async function toggleVideo() {
    if (captureBusy.current) return;
    if (camOn) {
      if (!screenStream.current) {
        for (const [id, entry] of pcs.current) {
          setPeerVideo(entry, null);
          signal(id, { videoOff: true });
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
    captureBusy.current = true;
    try {
      const stream = await navigator.mediaDevices.getUserMedia({
        video: { deviceId: settings.camId ? { ideal: settings.camId } : undefined, width: 1280, height: 720 },
      });
      if (!mounted.current) {
        stream.getTracks().forEach((t) => t.stop());
        return;
      }
      setErr("");
      camStream.current = stream;
      if (!screenStream.current) {
        for (const [id, entry] of pcs.current) {
          setPeerVideo(entry, stream);
          signal(id, { screen: false, videoOn: true });
        }
        setLocalVideo(stream);
      }
      setCamOn(true);
    } catch (e) {
      if (mounted.current) setErr("Camera unavailable: " + e.message);
    } finally {
      captureBusy.current = false;
    }
  }

  async function toggleScreen() {
    if (captureBusy.current) return;
    if (screenStream.current) return stopScreenShare();
    captureBusy.current = true;
    try {
      const stream = await navigator.mediaDevices.getDisplayMedia({ video: true });
      if (!mounted.current) {
        stream.getTracks().forEach((t) => t.stop());
        return;
      }
      setErr("");
      screenStream.current = stream;
      const track = stream.getVideoTracks()[0];
      track.onended = stopScreenShare; // browser's own "Stop sharing" control
      for (const [id, entry] of pcs.current) {
        setPeerVideo(entry, stream);
        signal(id, { screen: true, videoOn: true });
      }
      setLocalVideo(stream);
      setSharing(true);
    } catch (e) {
      if (mounted.current && e.name !== "NotAllowedError") setErr("Screen share failed: " + e.message);
    } finally {
      captureBusy.current = false;
    }
  }

  function setPeerVideo(entry, stream) {
    const track = stream?.getVideoTracks()[0] || null;
    const { pc, videoSender } = entry;
    if (!videoSender) {
      if (track) entry.videoSender = pc.addTrack(track, stream);
      return;
    }
    videoSender.replaceTrack(track).catch(() => {
      if (!track || pc.signalingState === "closed" || (screenStream.current || camStream.current) !== stream) return;
      pc.removeTrack(videoSender);
      entry.videoSender = pc.addTrack(track, stream);
    });
  }

  function stopScreenShare() {
    if (!screenStream.current) return; // guard: onended + button click can both fire
    screenStream.current.getTracks().forEach((t) => t.stop());
    screenStream.current = null;
    for (const [id, entry] of pcs.current) {
      setPeerVideo(entry, camStream.current);
      if (camStream.current) {
        signal(id, { screen: false, videoOn: true });
      } else {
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

  function trackGesture(move) {
    stopGesture.current?.();
    const end = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", end);
      window.removeEventListener("pointercancel", end);
      stopGesture.current = null;
    };
    stopGesture.current = end;
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", end);
    window.addEventListener("pointercancel", end);
  }

  // drag/resize a tile; a maximized window restores itself first, then follows
  // the cursor from its restored geometry
  function beginTileGesture(e, key, mode) {
    if (e.button !== 0) return;
    e.preventDefault();
    e.stopPropagation();
    const cur = tiles[key];
    if (!cur) return;
    const start = cur.max ? { ...cur, ...cur.max, max: null } : cur;
    const sx = e.clientX;
    const sy = e.clientY;
    const clamp = (v, lo, hi) => Math.min(Math.max(v, lo), hi);
    let moving = false;
    const move = (ev) => {
      const dx = ev.clientX - sx;
      const dy = ev.clientY - sy;
      if (!moving && Math.abs(dx) + Math.abs(dy) < 3) return;
      moving = true;
      setTiles((t) => {
        const current = t[key];
        if (!current) return t;
        const g = current.max ? { ...start, z: current.z } : current;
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
    trackGesture(move);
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
    trackGesture(move);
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
    const muted = !isMe && (mutedPeers.has(p.id) || volumes[p.id] === 0);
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
          onDoubleClick={() => toggleTileMax(key)}
          title="Drag to move · double-click to maximize"
          className="flex h-8 shrink-0 cursor-grab touch-none select-none items-center gap-2 border-b border-white/[0.08] bg-pop px-2 active:cursor-grabbing"
        >
          <span
            className={
              "h-2 w-2 shrink-0 rounded-full " + (isMe && !ready ? "bg-warn" : "bg-ok") + (talking ? " pulse-soft" : "")
            }
          />
          <span className="truncate font-ui text-xs font-semibold text-bright">{name}</span>
          {isMe && !micOn && <IconMicOff className="h-3 w-3 shrink-0 text-bad" />}
          {screen && <IconMonitor className="h-3 w-3 shrink-0 text-ok" />}
          <div className="flex-1" />
          {!isMe && (
            <button
              onPointerDown={(e) => e.stopPropagation()}
              onDoubleClick={(e) => e.stopPropagation()}
              onClick={(e) => {
                if (volOpen === p.id) return setVolOpen(null);
                setVolAnchor({ trigger: e.currentTarget, rect: e.currentTarget.getBoundingClientRect() });
                setVolOpen(p.id);
              }}
              title={muted ? "Participant audio (muted)" : "Participant audio"}
              aria-label={muted ? `Audio for ${name} (muted)` : `Audio for ${name}`}
              aria-expanded={volOpen === p.id}
              className={
                "flex h-8 w-8 shrink-0 items-center justify-center rounded-lg transition hover:bg-white/[0.06] " +
                (muted ? "text-bad" : "text-mute hover:text-bright")
              }
            >
              {muted ? <IconVolumeOff className="h-4 w-4" /> : <IconVolume className="h-4 w-4" />}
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
        <div className="relative min-h-0 flex-1 bg-deep" onDoubleClick={() => toggleTileMax(key)}>
          <video
            autoPlay
            playsInline
            muted
            ref={(el) => {
              if (!el) return;
              if (isMe) {
                if (el.srcObject !== localVideo) el.srcObject = localVideo;
              } else if (entry) {
                entry.videoEl = el;
                if (el.srcObject !== entry.videoStream) el.srcObject = entry.videoStream;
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
          <div
            onPointerDown={(e) => beginTileGesture(e, key, "e")}
            className="absolute inset-y-0 right-0 z-10 w-2 cursor-ew-resize touch-none"
          />
          <div
            onPointerDown={(e) => beginTileGesture(e, key, "s")}
            className="absolute inset-x-0 bottom-0 z-10 h-2 cursor-ns-resize touch-none"
          />
          <div
            onPointerDown={(e) => beginTileGesture(e, key, "se")}
            className="absolute bottom-0 right-0 z-20 flex h-4 w-4 cursor-nwse-resize touch-none items-end justify-end"
          >
            <span aria-hidden="true" className="m-1 h-2 w-2 border-b border-r border-white/25" />
          </div>
        </div>
      </div>
    );
  };

  const volumePeer = peers.find((p) => p.id === volOpen);
  const volumeRect = volumePeer && volAnchor?.rect;

  return (
    <>
      {/* floating participant windows — the dock (z-40) and image preview
          (z-50) always stay reachable above them */}
      <div className="pointer-events-none fixed inset-0 z-30">
        {Object.entries(tiles).map(([key, g]) => tileBody(key, g))}
      </div>

      {/* per-peer volume popover: anchored under the tile's speaker button,
          closed by clicking anywhere else */}
      {volumeRect && (
        <>
          <div className="fixed inset-0 z-40" onClick={() => setVolOpen(null)} />
          <div
            onKeyDown={(e) => {
              if (e.key === "Escape") {
                setVolOpen(null);
                volAnchor.trigger.focus();
              }
            }}
            className="pop-in fixed z-50 w-52 space-y-2 rounded-xl border border-line bg-pop/95 px-3 py-2 shadow-[0_18px_40px_rgba(0,0,0,0.5)] backdrop-blur-md"
            style={{
              left: Math.max(8, Math.min(volumeRect.right - 208, window.innerWidth - 216)),
              ...(volumeRect.bottom + 84 <= window.innerHeight
                ? { top: volumeRect.bottom + 4 }
                : { bottom: window.innerHeight - volumeRect.top + 4 }),
            }}
          >
            <button
              autoFocus
              onClick={() => togglePeerMute(volOpen)}
              aria-label={mutedPeers.has(volOpen) ? `Unmute ${volumePeer.name}` : `Mute ${volumePeer.name}`}
              className="flex w-full items-center gap-2 rounded-md px-1 py-1.5 text-left font-ui text-xs text-bright hover:bg-white/[0.08]"
            >
              {mutedPeers.has(volOpen) ? (
                <IconVolumeOff className="h-4 w-4 text-bad" />
              ) : (
                <IconVolume className="h-4 w-4 text-mute" />
              )}
              {mutedPeers.has(volOpen) ? "Unmute" : "Mute"}
            </button>
            <div className="flex items-center gap-2">
              <input
                type="range"
                min="0"
                max="2"
                step="0.05"
                value={volumes[volOpen] ?? 1}
                onChange={(e) => setPeerVolume(volOpen, Number(e.target.value))}
                aria-label={`Volume for ${volumePeer.name}`}
                className="min-w-0 flex-1 accent-ok"
              />
              <span className="w-10 shrink-0 text-right font-ui text-xs text-dim">
                {Math.round((volumes[volOpen] ?? 1) * 100)}%
              </span>
            </div>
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
          <div
            className="mb-3 rounded-lg border border-bad/25 bg-bad/10 px-3 py-2 font-ui text-xs text-bad"
            role="alert"
          >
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
                (micOn ? "text-dim hover:bg-white/[0.08] hover:text-bright" : "bg-bad/15 text-bad hover:bg-bad/25")
              }
            >
              {micOn ? <IconMic className="h-5 w-5" /> : <IconMicOff className="h-5 w-5" />}
            </button>
            <button
              onClick={() => setAllMuted((muted) => !muted)}
              title={allMuted ? "Unmute everyone" : "Mute everyone"}
              aria-label={allMuted ? "Unmute everyone" : "Mute everyone"}
              className={
                "flex h-10 w-10 items-center justify-center rounded-full transition-all duration-200 active:scale-95 " +
                (allMuted ? "bg-bad/15 text-bad hover:bg-bad/25" : "text-dim hover:bg-white/[0.08] hover:text-bright")
              }
            >
              {allMuted ? <IconVolumeOff className="h-5 w-5" /> : <IconVolume className="h-5 w-5" />}
            </button>
            <button
              onClick={toggleVideo}
              title={camOn ? "Turn camera off" : "Turn camera on"}
              aria-label={camOn ? "Turn camera off" : "Turn camera on"}
              className={
                "flex h-10 w-10 items-center justify-center rounded-full transition-all duration-200 active:scale-95 " +
                (camOn ? "bg-line text-bright hover:bg-white/[0.1]" : "text-mute hover:bg-white/[0.06] hover:text-dim")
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
                (sharing ? "bg-ok/15 text-ok hover:bg-ok/25" : "text-mute hover:bg-white/[0.06] hover:text-dim")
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
