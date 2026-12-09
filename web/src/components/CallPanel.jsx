import { useEffect, useImperativeHandle, useRef, useState } from "react";
import { IconMaximize, IconMic, IconMicOff, IconMonitor, IconPhoneOff, IconRestore, IconVideo, IconVideoOff } from "./icons";

// Mesh WebRTC call: one RTCPeerConnection per peer, signaling over the
// app's WebSocket with the perfect-negotiation pattern (the user with the
// lower id is the "polite" peer and yields on offer collisions).
export default function CallPanel({ panelRef, me, iceServers, channel, peers, sendSignal, onLeave }) {
  const pcs = useRef(new Map()); // peerID -> {pc, polite, makingOffer, stream, audioEl, videoEl}
  const micStream = useRef(null);
  const camStream = useRef(null);
  const screenStream = useRef(null);
  const [ready, setReady] = useState(false);
  const [micOn, setMicOn] = useState(true);
  const [camOn, setCamOn] = useState(false);
  const [sharing, setSharing] = useState(false);
  const [videoPeers, setVideoPeers] = useState([]); // peer ids currently sending video
  const [screenPeers, setScreenPeers] = useState([]); // peer ids currently screen sharing
  const [expanded, setExpanded] = useState(null); // spotlight: {id?, label, stream}
  const [win, setWin] = useState(null); // spotlight window geometry; null = maximized
  const winRef = useRef(null);
  const lastWin = useRef(null);
  const [localVideo, setLocalVideo] = useState(null);
  const [err, setErr] = useState("");

  const signal = (to, data) => sendSignal({ type: "call.signal", to, data });

  function createPeer(p) {
    const pc = new RTCPeerConnection({ iceServers });
    const entry = {
      pc,
      polite: me.id < p.id,
      makingOffer: false,
      stream: new MediaStream(),
      audioEl: null,
      videoEl: null,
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
      if (e.track.kind === "video") {
        setVideoPeers((v) => (v.includes(p.id) ? v : [...v, p.id]));
        e.track.onended = () => setVideoPeers((v) => v.filter((id) => id !== p.id));
      }
      if (entry.audioEl) {
        entry.audioEl.srcObject = entry.stream;
        entry.audioEl.play().catch(() => {});
      }
      if (entry.videoEl) entry.videoEl.srcObject = entry.stream;
    };

    pc.onconnectionstatechange = () => {
      if (pc.connectionState === "failed") {
        pc.close();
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
        pcs.current.delete(id);
      }
    }
    for (const p of peers) {
      if (!pcs.current.has(p.id)) createPeer(p);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [peers, ready]);

  // close the spotlight when its source video dies or the peer leaves the call
  useEffect(() => {
    if (!expanded) return;
    const live = expanded.stream.getVideoTracks().some((t) => t.readyState === "live");
    const gone = expanded.id != null && !peers.some((p) => p.id === expanded.id);
    if (!live || gone) setExpanded(null);
  }, [expanded, peers, videoPeers]);

  useEffect(() => {
    if (!expanded) return;
    const onKey = (e) => e.key === "Escape" && setExpanded(null);
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [expanded]);

  // a fresh spotlight always opens maximized
  useEffect(() => {
    setWin(null);
  }, [expanded]);

  // acquire the mic on mount; release everything on unmount
  useEffect(() => {
    let cancelled = false;
    navigator.mediaDevices
      .getUserMedia({ audio: true })
      .then((stream) => {
        if (cancelled) {
          stream.getTracks().forEach((t) => t.stop());
          return;
        }
        micStream.current = stream;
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
      const stream = await navigator.mediaDevices.getUserMedia({ video: { width: 1280, height: 720 } });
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

  // drag/resize the spotlight window; the first move materializes its geometry
  // from the live rect, so it works the same whether maximized or already sized
  function beginGesture(e, mode) {
    if (e.button !== 0 || !winRef.current) return;
    e.preventDefault();
    e.stopPropagation();
    const start = winRef.current.getBoundingClientRect();
    const sx = e.clientX;
    const sy = e.clientY;
    const clamp = (v, lo, hi) => Math.min(Math.max(v, lo), hi);
    const move = (ev) => {
      const dx = ev.clientX - sx;
      const dy = ev.clientY - sy;
      if (mode === "move") {
        // keep 80px on screen so the window can always be grabbed back
        setWin({
          w: start.width,
          h: start.height,
          x: clamp(start.left + dx, 80 - start.width, window.innerWidth - 80),
          y: clamp(start.top + dy, 0, window.innerHeight - 40),
        });
      } else {
        setWin({
          x: start.left,
          y: start.top,
          w: mode === "e" || mode === "se" ? clamp(start.width + dx, 320, window.innerWidth - start.left) : start.width,
          h: mode === "s" || mode === "se" ? clamp(start.height + dy, 200, window.innerHeight - start.top) : start.height,
        });
      }
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  }

  function toggleMax() {
    if (win) {
      lastWin.current = win;
      setWin(null);
    } else if (lastWin.current) {
      setWin(lastWin.current);
    } else {
      const w = Math.min(960, window.innerWidth - 64);
      const h = Math.round((w * 9) / 16);
      setWin({ x: Math.round((window.innerWidth - w) / 2), y: Math.round((window.innerHeight - h) / 2), w, h });
    }
  }

  const peerTile = (p) => {
    const hasVideo = videoPeers.includes(p.id);
    return (
      <div
        key={p.id}
        onClick={
          hasVideo
            ? () => setExpanded({ id: p.id, label: p.username, stream: pcs.current.get(p.id)?.stream })
            : undefined
        }
        title={hasVideo ? "Click to expand" : undefined}
        className={"relative aspect-video overflow-hidden rounded-lg bg-deep ring-1 ring-white/[0.08]" + (hasVideo ? " cursor-pointer transition hover:ring-white/20" : "")}
      >
        {hasVideo ? (
          <video
            autoPlay
            playsInline
            ref={(el) => {
              const entry = pcs.current.get(p.id);
              if (entry) {
                entry.videoEl = el;
                if (el && entry.stream.getTracks().length) el.srcObject = entry.stream;
              }
            }}
            className={"h-full w-full " + (screenPeers.includes(p.id) ? "object-contain" : "object-cover")}
          />
        ) : (
          <div className="flex h-full items-center justify-center">
            <span className="flex h-12 w-12 items-center justify-center rounded-full bg-line font-ui text-lg font-bold text-dim">
              {p.username[0].toUpperCase()}
            </span>
          </div>
        )}
        <span className="absolute bottom-1 left-1 flex items-center gap-1 rounded-sm bg-deep/85 px-2 py-0.5 font-ui text-xs text-dim ring-1 ring-white/10">
          {p.username}
        </span>
        {screenPeers.includes(p.id) && (
          <span className="absolute right-1 top-1 flex items-center gap-1 rounded-sm bg-ok/15 px-2 py-0.5 font-ui text-xs text-ok ring-1 ring-ok/25">
            <IconMonitor className="h-3 w-3" />
            sharing
          </span>
        )}
      </div>
    );
  };

  return (
    <>
      <div className="fade-in fixed bottom-4 left-64 z-40 w-80 rounded-xl border border-line bg-card/95 p-3 shadow-[0_18px_40px_rgba(0,0,0,0.4)] backdrop-blur-md">
      <div className="mb-3 flex items-center gap-2">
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

      <div className="grid grid-cols-2 gap-2">
        <div
          onClick={(camOn || sharing) && localVideo ? () => setExpanded({ label: me.username + " (you)", stream: localVideo }) : undefined}
          title={(camOn || sharing) && localVideo ? "Click to expand" : undefined}
          className={"relative aspect-video overflow-hidden rounded-lg bg-deep ring-1 ring-white/[0.08]" + ((camOn || sharing) && localVideo ? " cursor-pointer transition hover:ring-white/20" : "")}
        >
          {(camOn || sharing) && localVideo ? (
            <video
              autoPlay
              playsInline
              muted
              ref={(el) => el && (el.srcObject = localVideo)}
              className={"h-full w-full object-cover" + (sharing ? "" : " -scale-x-100")}
            />
          ) : (
            <div className="flex h-full items-center justify-center">
              <span className="flex h-12 w-12 items-center justify-center rounded-full bg-line font-ui text-lg font-bold text-dim">
                {me.username[0].toUpperCase()}
              </span>
            </div>
          )}
          <span className="absolute bottom-1 left-1 flex items-center gap-1 rounded-sm bg-deep/85 px-2 py-0.5 font-ui text-xs text-dim ring-1 ring-white/10">
            {me.username} (you)
            {!micOn && <IconMicOff className="h-3 w-3 text-bad" />}
            {sharing && <IconMonitor className="h-3 w-3 text-ok" />}
          </span>
        </div>
        {peers.map(peerTile)}
      </div>

      <div className="mt-3 flex justify-center">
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
      {expanded && (
        // spotlight: same MediaStream, muted — audio keeps playing from the panel
        <div className="fade-in fixed inset-0 z-50 bg-deep/90 backdrop-blur-sm" onClick={() => setExpanded(null)}>
          <div
            ref={winRef}
            className="pop-in absolute flex flex-col overflow-hidden rounded-xl bg-card shadow-[0_18px_40px_rgba(0,0,0,0.5)] ring-1 ring-white/10"
            style={win ? { left: win.x, top: win.y, width: win.w, height: win.h } : { left: 16, top: 16, right: 16, bottom: 16 }}
            onClick={(e) => e.stopPropagation()}
          >
            <div
              onPointerDown={(e) => beginGesture(e, "move")}
              className="flex h-10 shrink-0 cursor-grab touch-none select-none items-center gap-2 border-b border-white/[0.08] bg-pop px-3 active:cursor-grabbing"
            >
              <span className="pulse-soft h-2 w-2 shrink-0 rounded-full bg-ok" />
              <span className="truncate font-ui text-xs font-semibold uppercase tracking-widest text-bright">{expanded.label}</span>
              <div className="flex-1" />
              <button
                onPointerDown={(e) => e.stopPropagation()}
                onClick={toggleMax}
                title={win ? "Restore size" : "Maximize"}
                aria-label={win ? "Restore size" : "Maximize"}
                className="flex h-8 w-8 items-center justify-center rounded-lg text-mute transition hover:bg-white/[0.06] hover:text-bright"
              >
                {win ? <IconRestore className="h-4 w-4" /> : <IconMaximize className="h-4 w-4" />}
              </button>
            </div>
            <div className="relative min-h-0 flex-1 bg-deep">
              <video
                autoPlay
                playsInline
                muted
                onDoubleClick={toggleMax}
                ref={(el) => el && (el.srcObject = expanded.stream)}
                className="h-full w-full object-contain"
              />
              {/* resize zones: right edge, bottom edge, corner (with a subtle grip) */}
              <div onPointerDown={(e) => beginGesture(e, "e")} className="absolute inset-y-0 right-0 z-10 w-2 cursor-ew-resize touch-none" />
              <div onPointerDown={(e) => beginGesture(e, "s")} className="absolute inset-x-0 bottom-0 z-10 h-2 cursor-ns-resize touch-none" />
              <div onPointerDown={(e) => beginGesture(e, "se")} className="absolute bottom-0 right-0 z-20 flex h-4 w-4 cursor-nwse-resize touch-none items-end justify-end">
                <span aria-hidden="true" className="m-1 h-2 w-2 border-b border-r border-white/25" />
              </div>
            </div>
          </div>
        </div>
      )}
    </>
  );
}