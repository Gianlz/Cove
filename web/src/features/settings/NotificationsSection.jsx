import { useState } from "react";
import { SECTION } from "./styles";
import Toggle from "./Toggle";

const currentPermission = () => (typeof Notification === "undefined" ? "unsupported" : Notification.permission);

const HINTS = {
  unsupported: "This browser doesn't support notifications here.",
  denied: "Notifications are blocked for this site. Allow them in your browser's site settings, then try again.",
  default: "Your browser will ask for permission when you turn this on.",
  granted: "Shown while a Cove tab is open, except for the chat you're looking at.",
};

export default function NotificationsSection({ enabled, onChange, sound, onSoundChange }) {
  const [permission, setPermission] = useState(currentPermission);

  // permission prompts need a user gesture, so it is only requested from here
  async function toggle() {
    let state = currentPermission();
    if (enabled && state === "granted") return onChange(false);
    if (state === "default") {
      try {
        state = await Notification.requestPermission();
      } catch (err) {
        console.warn("notification permission request failed:", err.message);
      }
    }
    setPermission(state);
    if (state === "granted") onChange(true);
  }

  return (
    <section>
      <h3 className={SECTION}>New messages</h3>
      <Toggle
        on={enabled && permission === "granted"}
        label="Browser notifications"
        hint={permission === "denied" ? undefined : HINTS[permission]}
        onClick={toggle}
      />
      {permission === "denied" && <p className="notice notice-warn">{HINTS.denied}</p>}
      <Toggle
        on={sound}
        label="Play a sound"
        hint="Not for the chat you're looking at."
        onClick={() => onSoundChange(!sound)}
      />
    </section>
  );
}
