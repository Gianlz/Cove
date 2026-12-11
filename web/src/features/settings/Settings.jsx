import { useEffect, useRef, useState } from "react";
import { level, micConstraints } from "../../lib/audio";
import { IconMic, IconMicOff, IconPlus, IconRadar, IconX } from "../../components/icons";

// Audio & video settings: device pickers, a loopback test with a live level
// meter, mic processing toggles and the talking sensitivity used by calls.
// Device + processing changes apply to the next call you join; the
// sensitivity threshold applies live.

const SECTION = "mb-2 font-ui text-xs font-semibold uppercase tracking-widest text-mute";
const METER_MAX = 0.2; // RMS span of the meter bar; the threshold marker sits inside it

function Toggle({ on, onClick, label }) {
  return (
    <button
      role="switch"
      aria-checked={on}
      onClick={onClick}
      className="flex w-full items-center justify-between gap-4 py-1 text-left"
    >
      <span className="text-sm text-dim">{label}</span>
      <span
        className={
          "relative h-6 w-10 shrink-0 rounded-full transition-colors duration-200 " + (on ? "bg-ok/60" : "bg-line")
        }
      >
        <span
          className={
            "absolute left-1 top-1 h-4 w-4 rounded-full bg-bright transition-transform duration-200 " +
            (on ? "translate-x-4" : "")
          }
        />
      </span>
    </button>
  );
}

export default function Settings({ settings, onChange, friends, onScan, onAddFriend, onRemoveFriend, onClose }) {
  const [mics, setMics] = useState([]);
  const [cams, setCams] = useState([]);
  const [spks, setSpks] = useState([]);
  const [monitor, setMonitor] = useState(false);
  const [meterLevel, setMeterLevel] = useState(0);
  const [err, setErr] = useState("");
  const [peerAddr, setPeerAddr] = useState("");
  const [peerErr, setPeerErr] = useState("");
  const [peerBusy, setPeerBusy] = useState(false);
  const test = useRef(null); // {stream, ctx, src, gain, an, buf}
  const monitorRef = useRef(monitor);
  monitorRef.current = monitor;

  useEffect(() => {
    const onKey = (e) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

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

  const hot = meterLevel > settings.threshold;
  const pct = Math.min(100, (meterLevel / METER_MAX) * 100);
  const markerPct = Math.min(100, (settings.threshold / METER_MAX) * 100);

  async function peerAction(fn) {
    setPeerBusy(true);
    setPeerErr("");
    try {
      await fn();
    } catch (e) {
      setPeerErr(e.message);
    } finally {
      setPeerBusy(false);
    }
  }

  const select = (value, list, onPick) => (
    <select
      value={value}
      onChange={(e) => onPick(e.target.value)}
      className="h-8 w-full rounded-lg border border-line bg-pop px-2 text-sm text-txt"
    >
      <option value="">System default</option>
      {value && !list.some((d) => d.deviceId === value) && <option value={value}>Previously used device</option>}
      {list.map((d) => (
        <option key={d.deviceId} value={d.deviceId}>
          {d.label}
        </option>
      ))}
    </select>
  );

  return (
    <div
      className="fade-in fixed inset-0 z-50 flex items-center justify-center bg-deep/95 p-6 backdrop-blur-sm"
      onClick={onClose}
      role="dialog"
      aria-label="Settings"
    >
      <div
        className="pop-in max-h-full w-full max-w-md overflow-y-auto rounded-2xl border border-line bg-card shadow-[0_18px_40px_rgba(0,0,0,0.5)] ring-1 ring-white/10"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="border-b border-white/[0.08] px-4 py-3">
          <h2 className="font-ui text-base font-bold text-bright">Settings</h2>
          <p className="text-xs text-mute">Devices and processing apply to your next call.</p>
        </div>

        <div className="flex flex-col gap-4 p-4">
          <section>
            <div className={SECTION}>Devices</div>
            <div className="flex flex-col gap-2">
              <label className="flex flex-col gap-1">
                <span className="text-xs text-dim">Microphone</span>
                {select(settings.micId, mics, (v) => onChange({ micId: v }))}
              </label>
              <label className="flex flex-col gap-1">
                <span className="text-xs text-dim">Camera</span>
                {select(settings.camId, cams, (v) => onChange({ camId: v }))}
              </label>
              <label className="flex flex-col gap-1">
                <span className="text-xs text-dim">Speaker</span>
                {select(settings.speakerId, spks, (v) => onChange({ speakerId: v }))}
              </label>
            </div>
          </section>

          <section>
            <div className={SECTION}>Test microphone</div>
            <div className="flex items-center gap-2">
              <button
                onClick={() => setMonitor((m) => !m)}
                title={monitor ? "Stop hearing yourself" : "Hear yourself (loopback)"}
                aria-label={monitor ? "Stop hearing yourself" : "Hear yourself (loopback)"}
                className={
                  "flex h-8 w-8 shrink-0 items-center justify-center rounded-lg transition-colors duration-200 " +
                  (monitor ? "bg-ok/15 text-ok hover:bg-ok/25" : "text-mute hover:bg-white/[0.06] hover:text-dim")
                }
              >
                {monitor ? <IconMic className="h-4 w-4" /> : <IconMicOff className="h-4 w-4" />}
              </button>
              <div className="relative h-2 min-w-0 flex-1 overflow-hidden rounded-full bg-deep">
                <div
                  className={"h-full rounded-full transition-[width] duration-100 " + (hot ? "bg-bad" : "bg-ok")}
                  style={{ width: pct + "%" }}
                />
                <div className="absolute inset-y-0 w-px bg-warn" style={{ left: markerPct + "%" }} />
              </div>
            </div>
            <p className="mt-1 text-xs text-faint">
              {err ||
                (monitor
                  ? "Loopback on — use headphones. The amber marker is your sensitivity threshold."
                  : "Loopback muted — the meter still shows your level.")}
            </p>
          </section>

          <section>
            <div className={SECTION}>Audio processing</div>
            <Toggle
              on={settings.noiseSuppression}
              label="Noise suppression"
              onClick={() => onChange({ noiseSuppression: !settings.noiseSuppression })}
            />
            <Toggle
              on={settings.echoCancellation}
              label="Echo cancellation"
              onClick={() => onChange({ echoCancellation: !settings.echoCancellation })}
            />
            <Toggle
              on={settings.autoGainControl}
              label="Automatic gain control"
              onClick={() => onChange({ autoGainControl: !settings.autoGainControl })}
            />
          </section>

          <section>
            <div className={SECTION}>Talking sensitivity</div>
            <div className="flex items-center gap-2">
              <input
                type="range"
                min="0.005"
                max="0.1"
                step="0.005"
                value={settings.threshold}
                onChange={(e) => onChange({ threshold: Number(e.target.value) })}
                aria-label="Talking sensitivity threshold"
                className="w-full accent-ok"
              />
              <span className="w-10 shrink-0 text-right font-ui text-xs text-dim">{settings.threshold.toFixed(3)}</span>
            </div>
            <p className="mt-1 text-xs text-faint">Lower values trip the green talking ring more easily.</p>
          </section>

          <section>
            <div className={SECTION}>Peers</div>
            <div className="flex flex-col gap-1">
              {friends.length === 0 && (
                <p className="py-1 text-xs text-faint">No friends yet — scan the tailnet or add one by address.</p>
              )}
              {friends.map((f) => (
                <div key={f.id} className="flex items-center gap-2">
                  <span className={"h-2 w-2 shrink-0 rounded-full " + (f.online ? "bg-ok" : "bg-line")} />
                  <span className="truncate text-sm text-dim">{f.name}</span>
                  <span className="truncate font-ui text-xs text-faint">{f.addr}</span>
                  <div className="flex-1" />
                  <button
                    onClick={() => peerAction(() => onRemoveFriend(f.id))}
                    disabled={peerBusy}
                    title={`Remove ${f.name}`}
                    aria-label={`Remove ${f.name}`}
                    className="flex h-6 w-6 shrink-0 items-center justify-center rounded text-mute transition hover:text-bad disabled:opacity-50"
                  >
                    <IconX className="h-4 w-4" />
                  </button>
                </div>
              ))}
              <div className="mt-2 flex items-center gap-2">
                <input
                  value={peerAddr}
                  onChange={(e) => setPeerAddr(e.target.value)}
                  placeholder="friend's tailnet hostname"
                  aria-label="Friend address"
                  className="h-8 min-w-0 flex-1 rounded-lg border border-line bg-pop px-2 text-sm text-txt outline-none transition-colors duration-200 placeholder:text-mute focus:border-[rgba(232,232,230,0.35)]"
                />
                <button
                  onClick={() =>
                    peerAddr.trim() &&
                    peerAction(async () => {
                      await onAddFriend(peerAddr.trim());
                      setPeerAddr("");
                    })
                  }
                  disabled={peerBusy || !peerAddr.trim()}
                  title="Add friend by address"
                  aria-label="Add friend by address"
                  className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-mute transition hover:bg-white/[0.06] hover:text-bright disabled:cursor-not-allowed disabled:opacity-50"
                >
                  <IconPlus className="h-4 w-4" />
                </button>
                <button
                  onClick={() => peerAction(onScan)}
                  disabled={peerBusy}
                  title="Scan the tailnet for cove nodes"
                  aria-label="Scan the tailnet for cove nodes"
                  className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-mute transition hover:bg-white/[0.06] hover:text-bright disabled:cursor-not-allowed disabled:opacity-50"
                >
                  <IconRadar className="h-4 w-4" />
                </button>
              </div>
              {peerErr && <p className="mt-1 text-xs text-bad">{peerErr}</p>}
            </div>
          </section>
        </div>

        <div className="border-t border-white/[0.08] px-4 py-2 text-xs text-faint">Esc or click outside to close.</div>
      </div>
    </div>
  );
}
