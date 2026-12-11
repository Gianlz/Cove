import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { level } from "../../lib/audio";
import { loadVolumes, saveVolumes } from "../../lib/settings";

// Call audio graph: one shared AudioContext, an analyser per participant for
// talking detection, and per-peer playback gain (volume / mute / mute all).
// `pcs` is CallPanel's live map of peer entries ({id, analyser, gain, ...}).
export default function useCallAudio(settings, pcs) {
  // per-peer playback volume (peer id -> 0..2), persisted across calls
  const [volumes, setVolumes] = useState(loadVolumes);
  const [mutedPeers, setMutedPeers] = useState(() => new Set());
  const [allMuted, setAllMuted] = useState(false);
  const playback = useRef({ volumes, mutedPeers, allMuted });

  // talking detection: one shared AudioContext, one analyser per participant
  const audioCtx = useRef(null);
  const localAnalyser = useRef(null);
  const speakState = useRef({}); // key -> {on, quiet}
  const [speaking, setSpeaking] = useState({}); // key -> bool
  const thresholdRef = useRef(settings.threshold); // live-tunable from settings
  thresholdRef.current = settings.threshold;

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

  return {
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
  };
}
