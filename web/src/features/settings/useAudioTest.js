import { useEffect, useRef, useState } from "react";
import { level, micConstraints } from "../../lib/audio";

// Microphone test for the settings dialog: acquires the chosen mic, lists
// devices, runs a live level meter, and optionally loops the mic back.
export default function useAudioTest(settings) {
  const [mics, setMics] = useState([]);
  const [cams, setCams] = useState([]);
  const [spks, setSpks] = useState([]);
  const [monitor, setMonitor] = useState(false);
  const [meterLevel, setMeterLevel] = useState(0);
  const [err, setErr] = useState("");
  const test = useRef(null); // {stream, ctx, src, gain, an, buf}
  const monitorRef = useRef(monitor);
  monitorRef.current = monitor;

  // (re)acquire the test mic whenever the device or processing changes; the
  // AudioContext survives re-acquisition, only the stream/graph does not
  useEffect(() => {
    let dead = false;
    setErr("");
    const devices = navigator.mediaDevices;
    if (!devices?.getUserMedia) {
      setErr("Microphone access requires localhost or HTTPS");
      return;
    }
    devices
      .getUserMedia({ audio: micConstraints(settings) })
      .then(async (stream) => {
        if (dead) {
          stream.getTracks().forEach((t) => t.stop());
          return;
        }
        test.current?.src.disconnect();
        const ctx = test.current?.ctx || new AudioContext();
        ctx.resume().catch(() => {});
        // route the test through the chosen output device (Chrome 110+; no-op elsewhere)
        if (ctx.setSinkId && settings.speakerId) ctx.setSinkId(settings.speakerId).catch(() => {});
        const src = ctx.createMediaStreamSource(stream);
        const gain = ctx.createGain();
        gain.gain.value = monitorRef.current ? 1 : 0; // loopback mute keeps the meter alive
        const an = ctx.createAnalyser();
        an.fftSize = 512;
        src.connect(an);
        an.connect(gain);
        gain.connect(ctx.destination);
        test.current = { stream, ctx, src, gain, an, buf: new Uint8Array(an.fftSize) };
        // labels only appear once permission is granted
        const devs = await devices.enumerateDevices();
        if (dead) return;
        setMics(
          devs
            .filter((d) => d.kind === "audioinput")
            .map(({ deviceId, label }) => ({ deviceId, label: label || "Microphone" })),
        );
        setCams(
          devs
            .filter((d) => d.kind === "videoinput")
            .map(({ deviceId, label }) => ({ deviceId, label: label || "Camera" })),
        );
        setSpks(
          devs
            .filter((d) => d.kind === "audiooutput")
            .map(({ deviceId, label }) => ({ deviceId, label: label || "Speaker" })),
        );
      })
      .catch((e) => {
        if (!dead) setErr("Microphone unavailable: " + e.message);
      });
    return () => {
      dead = true;
      test.current?.stream.getTracks().forEach((t) => t.stop());
      test.current?.src.disconnect();
      test.current?.gain.disconnect();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [settings.micId, settings.noiseSuppression, settings.echoCancellation, settings.autoGainControl]);

  // full teardown when the modal closes
  useEffect(
    () => () => {
      const t = test.current;
      test.current = null;
      if (!t) return;
      t.stream.getTracks().forEach((x) => x.stop());
      t.ctx.close().catch(() => {});
    },
    [],
  );

  // live meter, same cadence as the call panel's talking detector
  useEffect(() => {
    const id = setInterval(() => setMeterLevel(test.current ? level(test.current) : 0), 120);
    return () => clearInterval(id);
  }, []);

  // the toggle only flips state; the graph's gain was set once at acquisition,
  // so push the new monitor value into the live gain node
  useEffect(() => {
    if (test.current) test.current.gain.gain.value = monitor ? 1 : 0;
  }, [monitor]);

  // switching the output device re-routes the live loopback immediately
  useEffect(() => {
    const ctx = test.current?.ctx;
    if (ctx?.setSinkId) ctx.setSinkId(settings.speakerId).catch(() => {});
  }, [settings.speakerId]);

  return { mics, cams, spks, monitor, setMonitor, meterLevel, err };
}
