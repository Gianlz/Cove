import { useEffect, useState } from "react";
import { IconBell, IconMic, IconUsers, IconX } from "../../components/icons";
import { useLeaving } from "../../components/Leave";
import Modal from "../../components/Modal";
import { isBluetooth } from "../../lib/audio";
import NotificationsSection from "./NotificationsSection";
import PeersSection from "./PeersSection";
import { HINT, SECTION } from "./styles";
import Toggle from "./Toggle";
import useAudioTest from "./useAudioTest";

// Audio & video settings: device pickers, a loopback test with a live level
// meter, mic processing toggles and the talking sensitivity used by calls.
// Device + processing changes apply to the next call you join; the
// sensitivity threshold applies live.

const METER_MAX = 0.2; // RMS span of the meter bar; the threshold marker sits inside it

const TABS = [
  { id: "voice", label: "Voice and video", icon: IconMic },
  { id: "alerts", label: "Notifications", icon: IconBell },
  { id: "friends", label: "Friends", icon: IconUsers },
];

export default function Settings({
  settings,
  onChange,
  friends,
  onAddFriend,
  onRemoveFriend,
  onClose,
  initialTab = "voice",
}) {
  const { mics, cams, spks, testing, setTesting, micLabel, monitor, setMonitor, meterLevel, err } =
    useAudioTest(settings);
  const [tab, setTab] = useState(initialTab);

  // let go of the mic at once, not after the window has faded out
  const leaving = useLeaving();
  useEffect(() => {
    if (leaving) setTesting(false);
  }, [leaving, setTesting]);

  const hot = meterLevel > settings.threshold;
  const pct = Math.min(100, (meterLevel / METER_MAX) * 100);
  const markerPct = Math.min(100, (settings.threshold / METER_MAX) * 100);

  const select = (value, list, onPick) => (
    <select value={value} onChange={(e) => onPick(e.target.value)} className="input">
      <option value="">System default</option>
      {value && !list.some((d) => d.deviceId === value) && <option value={value}>Previously used device</option>}
      {list.map((d) => (
        <option key={d.deviceId} value={d.deviceId}>
          {d.label}
        </option>
      ))}
    </select>
  );

  const pickTab = (id) => {
    setTab(id);
    setTesting(false); // the mic is only open while you can see the test
  };

  return (
    <Modal label="Settings" onClose={onClose} className="h-[min(720px,calc(100dvh-32px))] w-full max-w-4xl">
      <div className="flex h-full max-md:flex-col">
        <nav
          aria-label="Settings sections"
          className="flex shrink-0 gap-1 border-line bg-side p-3 max-md:overflow-x-auto max-md:border-b md:w-56 md:flex-col md:border-r"
        >
          <h2 className="px-3 pb-3 pt-2 font-ui text-lg font-bold text-ink max-md:hidden">Settings</h2>
          {TABS.map(({ id, label, icon: Icon }) => (
            <button
              key={id}
              onClick={() => pickTab(id)}
              aria-current={tab === id ? "page" : undefined}
              data-autofocus={tab === id ? "" : undefined}
              className={
                "flex h-10 shrink-0 items-center gap-3 rounded-lg px-3 text-sm transition-colors " +
                (tab === id ? "bg-pick text-ink" : "text-soft hover:bg-hover hover:text-ink")
              }
            >
              <Icon className="h-4 w-4 shrink-0 max-md:hidden" />
              {label}
            </button>
          ))}
        </nav>

        <div className="flex min-h-0 flex-1 flex-col">
          <div className="flex h-16 shrink-0 items-center justify-between border-b border-line pl-6 pr-4">
            <h2 className="font-semibold text-ink">{TABS.find((t) => t.id === tab).label}</h2>
            <button onClick={onClose} aria-label="Close settings" className="icon-btn">
              <IconX className="h-4 w-4" />
            </button>
          </div>

          <div key={tab} className="grid flex-1 animate-fade content-start gap-8 overflow-y-auto p-6">
            {tab === "friends" && (
              <PeersSection friends={friends} onAddFriend={onAddFriend} onRemoveFriend={onRemoveFriend} />
            )}

            {tab === "alerts" && (
              <>
                <NotificationsSection
                  enabled={settings.notifications}
                  onChange={(v) => onChange({ notifications: v })}
                  sound={settings.messageSound}
                  onSoundChange={(v) => onChange({ messageSound: v })}
                />
                <section>
                  <h3 className={SECTION}>Other sounds</h3>
                  <Toggle
                    on={settings.callSounds}
                    label="When people join or leave your call"
                    onClick={() => onChange({ callSounds: !settings.callSounds })}
                  />
                  <Toggle
                    on={settings.welcomeSound}
                    label="Welcome sound when Cove opens"
                    onClick={() => onChange({ welcomeSound: !settings.welcomeSound })}
                  />
                </section>
              </>
            )}

            {tab === "voice" && (
              <>
                <section>
                  <h3 className={SECTION}>Devices</h3>
                  <div className="grid gap-4 md:grid-cols-2">
                    <label className="grid gap-1.5 md:col-span-2">
                      <span className="text-sm text-soft">Microphone</span>
                      {select(settings.micId, mics, (v) => onChange({ micId: v }))}
                    </label>
                    <label className="grid gap-1.5">
                      <span className="text-sm text-soft">Speaker</span>
                      {select(settings.speakerId, spks, (v) => onChange({ speakerId: v }))}
                    </label>
                    <label className="grid gap-1.5">
                      <span className="text-sm text-soft">Camera</span>
                      {select(settings.camId, cams, (v) => onChange({ camId: v }))}
                    </label>
                  </div>
                  <p className={HINT}>
                    {mics.length === 0 &&
                      "Device names show up once the browser allows the microphone: test it below. "}
                    Changes apply to your next call.
                  </p>
                  <div className="mt-3">
                    <Toggle
                      on={settings.avoidBluetoothMic}
                      label="Keep Bluetooth headset sound clear"
                      hint={`A Bluetooth headset drops to phone-call sound while its own microphone is on. "System default" uses your computer's microphone instead.`}
                      onClick={() => onChange({ avoidBluetoothMic: !settings.avoidBluetoothMic })}
                    />
                  </div>
                </section>

                <section>
                  <h3 className={SECTION}>Microphone test</h3>
                  <div className="grid gap-4 rounded-xl border border-line bg-ground p-4">
                    <div className="flex items-center gap-4">
                      <button
                        onClick={() => setTesting((t) => !t)}
                        className={"btn w-32 " + (testing ? "" : "btn-main")}
                      >
                        {testing ? "Stop test" : "Start test"}
                      </button>
                      {/* your level, with the talking threshold as a marker */}
                      <div className="relative h-2 flex-1 rounded-full bg-line">
                        <div
                          className={
                            "h-full rounded-full transition-[width] duration-100 " + (hot ? "bg-ok" : "bg-soft")
                          }
                          style={{ width: pct + "%" }}
                        />
                        <div
                          className="absolute -inset-y-1.5 w-0.5 rounded-full bg-warn"
                          style={{ left: markerPct + "%" }}
                        />
                      </div>
                      <span className={"w-16 shrink-0 text-right font-ui text-xs " + (hot ? "text-ok" : "text-soft")}>
                        {testing ? (hot ? "talking" : "quiet") : "off"}
                      </span>
                    </div>
                    {testing && (
                      <div className="flex items-center justify-between gap-4">
                        <p className="truncate text-sm text-soft">{micLabel && `Using ${micLabel}`}</p>
                        <button onClick={() => setMonitor((m) => !m)} aria-pressed={monitor} className="btn btn-sm">
                          {monitor ? "Stop hearing yourself" : "Hear yourself"}
                        </button>
                      </div>
                    )}
                    {isBluetooth(micLabel) && (
                      <p className="notice notice-warn">
                        This is a Bluetooth microphone, so everything you hear on that headset sounds worse while it is
                        on.
                      </p>
                    )}
                    {err && (
                      <p role="alert" className="notice">
                        {err}
                      </p>
                    )}
                    <label className="grid gap-2 border-t border-line pt-4">
                      <span className="flex justify-between text-sm">
                        <span className="text-ink">Talking sensitivity</span>
                        <span className="font-ui text-xs text-soft">{settings.threshold.toFixed(3)}</span>
                      </span>
                      <input
                        type="range"
                        min="0.005"
                        max="0.1"
                        step="0.005"
                        value={settings.threshold}
                        onChange={(e) => onChange({ threshold: Number(e.target.value) })}
                        className="w-full accent-ok"
                      />
                      <span className="text-sm text-soft">
                        Further left, quieter sounds count as talking. It is the marker on the bar above.
                      </span>
                    </label>
                  </div>
                </section>

                <section>
                  <h3 className={SECTION}>Audio processing</h3>
                  <Toggle
                    on={settings.noiseSuppression}
                    label="Noise suppression"
                    hint="Removes fans, typing and other background noise."
                    onClick={() => onChange({ noiseSuppression: !settings.noiseSuppression })}
                  />
                  <Toggle
                    on={settings.echoCancellation}
                    label="Echo cancellation"
                    hint="Stops friends from hearing themselves. Not needed with headphones."
                    onClick={() => onChange({ echoCancellation: !settings.echoCancellation })}
                  />
                  <Toggle
                    on={settings.autoGainControl}
                    label="Automatic volume"
                    hint="Evens out how loud you sound."
                    onClick={() => onChange({ autoGainControl: !settings.autoGainControl })}
                  />
                </section>
              </>
            )}
          </div>
        </div>
      </div>
    </Modal>
  );
}
