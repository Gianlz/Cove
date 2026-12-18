import { useEffect } from "react";
import { IconMic, IconMicOff } from "../../components/icons";
import NotificationsSection from "./NotificationsSection";
import PeersSection from "./PeersSection";
import { SECTION } from "./styles";
import Toggle from "./Toggle";
import useAudioTest from "./useAudioTest";

// Audio & video settings: device pickers, a loopback test with a live level
// meter, mic processing toggles and the talking sensitivity used by calls.
// Device + processing changes apply to the next call you join; the
// sensitivity threshold applies live.

const METER_MAX = 0.2; // RMS span of the meter bar; the threshold marker sits inside it

export default function Settings({ settings, onChange, friends, onAddFriend, onRemoveFriend, onClose }) {
  const { mics, cams, spks, monitor, setMonitor, meterLevel, err } = useAudioTest(settings);

  useEffect(() => {
    const onKey = (e) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  const hot = meterLevel > settings.threshold;
  const pct = Math.min(100, (meterLevel / METER_MAX) * 100);
  const markerPct = Math.min(100, (settings.threshold / METER_MAX) * 100);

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
          <NotificationsSection
            enabled={settings.notifications}
            onChange={(v) => onChange({ notifications: v })}
            sound={settings.messageSound}
            onSoundChange={(v) => onChange({ messageSound: v })}
          />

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
            <div className={SECTION}>Sounds</div>
            <Toggle
              on={settings.welcomeSound}
              label="Play welcome sound when the page loads"
              onClick={() => onChange({ welcomeSound: !settings.welcomeSound })}
            />
            <p className="mt-1 text-xs text-faint">Takes effect the next time the page loads.</p>
            <Toggle
              on={settings.callSounds}
              label="Play sounds when people join or leave your call"
              onClick={() => onChange({ callSounds: !settings.callSounds })}
            />
          </section>

          <PeersSection friends={friends} onAddFriend={onAddFriend} onRemoveFriend={onRemoveFriend} />
        </div>

        <div className="border-t border-white/[0.08] px-4 py-2 text-xs text-faint">Esc or click outside to close.</div>
      </div>
    </div>
  );
}
