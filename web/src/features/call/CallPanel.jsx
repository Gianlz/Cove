import { useEffect, useImperativeHandle, useRef, useState } from "react";
import { micConstraints } from "../../lib/audio";
import CallDock from "./CallDock";
import ParticipantTile from "./ParticipantTile";
import useCallAudio from "./useCallAudio";
import useFloatingWindows from "./useFloatingWindows";
import VolumePopover from "./VolumePopover";

// Mesh WebRTC call: one RTCPeerConnection per peer, signaling over the
// app's WebSocket with the perfect-negotiation pattern (the user with the
// lower id is the "polite" peer and yields on offer collisions). No STUN:
// peers are reachable on global IPv6, so host candidates (plus simultaneous
// connectivity checks) are enough; no STUN/TURN needed.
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
  const [micSettled, setMicSettled] = useState(false); // mic request finished (granted or not)
  const [micOn, setMicOn] = useState(true);
  const [camOn, setCamOn] = useState(false);
  const [sharing, setSharing] = useState(false);
  const [videoPeers, setVideoPeers] = useState([]); // peer ids currently sending video
  const [screenPeers, setScreenPeers] = useState([]); // peer ids currently screen sharing
  const [localVideo, setLocalVideo] = useState(null);
  const [err, setErr] = useState("");
  const [volOpen, setVolOpen] = useState(null); // peer id whose popover is open
  const [volAnchor, setVolAnchor] = useState(null);

  const {
    audioCtx,
    localAnalyser,
    speakState,
    speaking,
    volumes,
    mutedPeers,
    allMuted,
    setAllMuted,
    makeAnalyser,
    wirePlayback,
    setPeerVolume,
    togglePeerMute,
  } = useCallAudio(settings, pcs);

  const { tiles, dockPos, dockRef, stopGesture, bringToFront, beginTileGesture, toggleTileMax, beginDockGesture } =
    useFloatingWindows(peers);

  const signal = (to, data) => sendSignal({ type: "call.signal", channel_id: channel.id, to, data });

  function createPeer(p) {
    const pc = new RTCPeerConnection();
    const entry = {
      id: p.id,
      session: p.session,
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

  // keep one PC per current peer, drop the rest. Peers are only created once
  // the mic request has settled: a PC created before the permission is granted
  // gathers only mDNS ".local" host candidates, which remote peers cannot resolve.
  useEffect(() => {
    if (!micSettled) return;
    for (const [id, entry] of pcs.current) {
      // gone, or rejoined with fresh WebRTC state (recreated below)
      if (!peers.some((p) => p.id === id && p.session === entry.session)) {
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
  }, [peers, micSettled]);

  // acquire the mic on mount; release everything on unmount
  useEffect(() => {
    mounted.current = true;
    const devices = navigator.mediaDevices;
    if (!devices?.getUserMedia) {
      setErr("Microphone access requires localhost or HTTPS");
      setMicSettled(true);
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
          setMicSettled(true);
        })
        .catch((e) => {
          if (!mounted.current) return;
          setErr("Microphone unavailable: " + e.message);
          setMicSettled(true);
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

  const renderTile = (key, g) => {
    const isMe = key === "me";
    const p = isMe ? null : peers.find((x) => String(x.id) === key);
    if (!p && !isMe) return null; // peer left; the tiles effect drops the window shortly
    const entry = isMe ? null : pcs.current.get(p.id);
    return (
      <ParticipantTile
        key={key}
        g={g}
        isMe={isMe}
        name={isMe ? me.name : p.name}
        ready={ready}
        micOn={micOn}
        talking={!!speaking[key]}
        screen={isMe ? sharing : screenPeers.includes(p.id)}
        hasVideo={isMe ? (camOn || sharing) && !!localVideo : videoPeers.includes(p.id)}
        muted={!isMe && (mutedPeers.has(p.id) || volumes[p.id] === 0)}
        volumeOpen={!isMe && volOpen === p.id}
        videoRef={(el) => {
          if (!el) return;
          if (isMe) {
            if (el.srcObject !== localVideo) el.srcObject = localVideo;
          } else if (entry) {
            entry.videoEl = el;
            if (el.srcObject !== entry.videoStream) el.srcObject = entry.videoStream;
          }
        }}
        onBringToFront={() => bringToFront(key)}
        onGesture={(e, mode) => beginTileGesture(e, key, mode)}
        onToggleMax={() => toggleTileMax(key)}
        onToggleVolume={(e) => {
          if (volOpen === p.id) return setVolOpen(null);
          setVolAnchor({ trigger: e.currentTarget, rect: e.currentTarget.getBoundingClientRect() });
          setVolOpen(p.id);
        }}
      />
    );
  };

  const volumePeer = peers.find((p) => p.id === volOpen);
  const volumeRect = volumePeer && volAnchor?.rect;

  return (
    <>
      {/* floating participant windows — the dock (z-40) and image preview
          (z-50) always stay reachable above them */}
      <div className="pointer-events-none fixed inset-0 z-30">
        {Object.entries(tiles).map(([key, g]) => renderTile(key, g))}
      </div>

      {/* per-peer volume popover: anchored under the tile's speaker button,
          closed by clicking anywhere else */}
      {volumeRect && (
        <VolumePopover
          peer={volumePeer}
          rect={volumeRect}
          anchor={volAnchor}
          muted={mutedPeers.has(volOpen)}
          volume={volumes[volOpen] ?? 1}
          onToggleMute={() => togglePeerMute(volOpen)}
          onVolume={(v) => setPeerVolume(volOpen, v)}
          onClose={() => setVolOpen(null)}
        />
      )}

      <CallDock
        dockRef={dockRef}
        dockPos={dockPos}
        channel={channel}
        total={peers.length + 1}
        ready={ready}
        err={err}
        micOn={micOn}
        allMuted={allMuted}
        camOn={camOn}
        sharing={sharing}
        onDragStart={beginDockGesture}
        onToggleMic={toggleMic}
        onToggleMuteAll={() => setAllMuted((muted) => !muted)}
        onToggleVideo={toggleVideo}
        onToggleScreen={toggleScreen}
        onLeave={onLeave}
      />
    </>
  );
}
