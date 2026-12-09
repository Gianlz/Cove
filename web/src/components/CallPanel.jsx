import { useEffect, useImperativeHandle, useRef, useState } from "react";

// Mesh WebRTC call: one RTCPeerConnection per peer, signaling over the
// app's WebSocket with the perfect-negotiation pattern (the user with the
// lower id is the "polite" peer and yields on offer collisions).
export default function CallPanel({ panelRef, me, iceServers, channel, peers, sendSignal, onLeave }) {
  const pcs = useRef(new Map()); // peerID -> {pc, polite, makingOffer, stream, audioEl, videoEl}
  const micStream = useRef(null);
  const camStream = useRef(null);
  const [ready, setReady] = useState(false);
  const [micOn, setMicOn] = useState(true);
  const [camOn, setCamOn] = useState(false);
  const [videoPeers, setVideoPeers] = useState([]); // peer ids currently sending video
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
    if (camOn && camStream.current) {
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
      for (const [id, entry] of pcs.current) {
        for (const sender of entry.pc.getSenders()) {
          if (sender.track?.kind === "video") {
            sender.track.stop();
            entry.pc.removeTrack(sender);
            signal(id, { videoOff: true });
          }
        }
      }
      camStream.current?.getTracks().forEach((t) => t.stop());
      camStream.current = null;
      setLocalVideo(null);
      setCamOn(false);
      return;
    }
    try {
      const stream = await navigator.mediaDevices.getUserMedia({ video: { width: 1280, height: 720 } });
      camStream.current = stream;
      const track = stream.getVideoTracks()[0];
      pcs.current.forEach(({ pc }) => pc.addTrack(track, stream));
      setLocalVideo(stream);
      setCamOn(true);
    } catch (e) {
      setErr("Camera unavailable: " + e.message);
    }
  }

  const peerTile = (p) => (
    <div key={p.id} className="relative aspect-video overflow-hidden rounded-lg bg-[#1e1f22]">
      {videoPeers.includes(p.id) ? (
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
          className="h-full w-full object-cover"
        />
      ) : (
        <div className="flex h-full items-center justify-center">
          <span className="flex h-12 w-12 items-center justify-center rounded-full bg-[#5865f2] text-lg font-bold text-white">
            {p.username[0].toUpperCase()}
          </span>
        </div>
      )}
      <span className="absolute bottom-1 left-1 rounded bg-black/60 px-1.5 py-0.5 text-xs text-white">
        {p.username}
      </span>
    </div>
  );

  return (
    <div className="fixed bottom-4 left-64 z-40 w-80 rounded-xl bg-[#111214] p-3 shadow-2xl">
      <div className="mb-2 flex items-center justify-between">
        <span className="text-sm font-semibold text-white">
          {channel.kind === "dm" ? "DM call" : "#" + channel.name} — in call
        </span>
        <span className="text-xs text-zinc-500">{peers.length + 1} total</span>
      </div>

      {err && <div className="mb-2 rounded bg-red-500/10 px-2 py-1.5 text-xs text-red-400">{err}</div>}
      {!ready && !err && <div className="mb-2 text-xs text-zinc-400">waiting for microphone…</div>}

      <div className="grid grid-cols-2 gap-2">
        <div className="relative aspect-video overflow-hidden rounded-lg bg-[#1e1f22]">
          {camOn && localVideo ? (
            <video
              autoPlay
              playsInline
              muted
              ref={(el) => el && (el.srcObject = localVideo)}
              className="h-full w-full -scale-x-100 object-cover"
            />
          ) : (
            <div className="flex h-full items-center justify-center">
              <span className="flex h-12 w-12 items-center justify-center rounded-full bg-zinc-600 text-lg font-bold text-white">
                {me.username[0].toUpperCase()}
              </span>
            </div>
          )}
          <span className="absolute bottom-1 left-1 rounded bg-black/60 px-1.5 py-0.5 text-xs text-white">
            {me.username} (you){micOn ? "" : " 🚫"}
          </span>
        </div>
        {peers.map(peerTile)}
      </div>

      <div className="mt-3 flex items-center justify-center gap-2">
        <button
          onClick={toggleMic}
          title={micOn ? "Mute microphone" : "Unmute microphone"}
          className={
            "h-9 w-9 rounded-full text-sm " +
            (micOn ? "bg-[#2b2d31] text-white hover:bg-[#35373c]" : "bg-red-500 text-white hover:bg-red-600")
          }
        >
          {micOn ? "🎙" : "🔇"}
        </button>
        <button
          onClick={toggleVideo}
          title={camOn ? "Turn camera off" : "Turn camera on"}
          className={
            "h-9 w-9 rounded-full text-sm " +
            (camOn ? "bg-[#5865f2] text-white hover:bg-[#4752c4]" : "bg-[#2b2d31] text-white hover:bg-[#35373c]")
          }
        >
          {camOn ? "📹" : "🚫"}
        </button>
        <button
          onClick={onLeave}
          title="Leave call"
          className="h-9 w-9 rounded-full bg-red-500 text-sm text-white hover:bg-red-600"
        >
          📞
        </button>
      </div>
    </div>
  );
}