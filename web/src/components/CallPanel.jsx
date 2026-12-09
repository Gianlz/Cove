import { useEffect, useImperativeHandle, useRef, useState } from "react";
import { IconMic, IconMicOff, IconMonitor, IconPhoneOff, IconVideo, IconVideoOff, IconX } from "./icons";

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
        // spotlight overlay: same MediaStream, muted — audio keeps playing from the panel
        <div
          className="fade-in fixed inset-0 z-50 flex items-center justify-center bg-deep/90 p-6 backdrop-blur-sm"
          onClick={() => setExpanded(null)}
        >
          <div className="pop-in w-full max-w-5xl" onClick={(e) => e.stopPropagation()}>
            <video
              autoPlay
              playsInline
              muted
              ref={(el) => el && (el.srcObject = expanded.stream)}
              className="max-h-[80vh] w-full rounded-xl bg-deep object-contain shadow-[0_18px_40px_rgba(0,0,0,0.5)] ring-1 ring-white/10"
            />
            <div className="mt-2 flex items-center justify-between font-ui text-sm text-dim">
              <span>{expanded.label}</span>
              <button
                onClick={() => setExpanded(null)}
                aria-label="Close spotlight"
                className="flex h-8 items-center gap-2 rounded-lg border border-line bg-pop px-3 text-xs transition hover:border-white/20 hover:text-bright"
              >
                <IconX className="h-3 w-3" />
                Close (Esc)
              </button>
            </div>
          </div>
        </div>
      )}
    </>
  );
}