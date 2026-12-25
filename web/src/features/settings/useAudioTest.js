import { useCallback, useEffect, useRef, useState } from "react";
import { level, openMic } from "../../lib/audio";

const byKind = (devs, kind, fallback) =>
  devs
    .filter((d) => d.kind === kind && d.deviceId)
    .map(({ deviceId, label }) => ({ deviceId, label: label || fallback }));

// Device lists and microphone test for the settings dialog. The mic is only
// open while `testing`: opening it makes a Bluetooth headset sound worse, so
// just looking at the settings must not do it.
export default function useAudioTest(settings) {
  const [mics, setMics] = useState([]);
  const [cams, setCams] = useState([]);
  const [spks, setSpks] = useState([]);
  const [testing, setTesting] = useState(false);
  const [micLabel, setMicLabel] = useState(""); // the mic being tested
  const [monitor, setMonitor] = useState(false);
  const [meterLevel, setMeterLevel] = useState(0);
  const [err, setErr] = useState("");
  const test = useRef(null); // {stream, ctx, src, gain, an, buf}
  const monitorRef = useRef(monitor);
  monitorRef.current = monitor;

  // Listing devices doesn't open any. Names stay hidden until the browser has
  // allowed the microphone, so a list without names never replaces one with.
  const listDevices = useCallback(async () => {
    const devs = await navigator.mediaDevices?.enumerateDevices?.().catch(() => []);
    if (!devs?.some((d) => d.label)) return;
    setMics(byKind(devs, "audioinput", "Microphone"));
    setCams(byKind(devs, "videoinput", "Camera"));
    setSpks(byKind(devs, "audiooutput", "Speaker"));
  }, []);

  useEffect(() => {
    listDevices();
    const devices = navigator.mediaDevices;
    devices?.addEventListener?.("devicechange", listDevices);
    return () => devices?.removeEventListener?.("devicechange", listDevices);
  }, [listDevices]);

  // (re)acquire the test mic whenever the device or processing changes; the
  // AudioContext survives re-acquisition, only the stream/graph does not
  useEffect(() => {
    if (!testing) return;
    let dead = false;
    setErr("");
    const devices = navigator.mediaDevices;
    if (!devices?.getUserMedia) {
      setErr("Microphone access requires localhost or HTTPS");
      return;
    }
    openMic(settings)
      .then((stream) => {
        if (dead) {
          stream.getTracks().forEach((t) => t.stop());
          return;
        }
        setMicLabel(stream.getAudioTracks()[0]?.label || "");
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
        listDevices(); // names are visible now
      })
      .catch((e) => {
        if (dead) return;
        setErr("Microphone unavailable: " + e.message);
        setTesting(false);
      });
    return () => {
      dead = true;
      setMicLabel("");
      test.current?.stream.getTracks().forEach((t) => t.stop());
      test.current?.src.disconnect();
      test.current?.gain.disconnect();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    testing,
    settings.micId,
    settings.avoidBluetoothMic,
    settings.noiseSuppression,
    settings.echoCancellation,
    settings.autoGainControl,
  ]);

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
    if (!testing) return;
    const id = setInterval(() => setMeterLevel(test.current ? level(test.current) : 0), 120);
    return () => {
      clearInterval(id);
      setMeterLevel(0);
    };
  }, [testing]);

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

  return { mics, cams, spks, testing, setTesting, micLabel, monitor, setMonitor, meterLevel, err };
}
