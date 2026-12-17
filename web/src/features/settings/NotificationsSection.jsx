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

export default function NotificationsSection({ enabled, onChange }) {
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
      <div className={SECTION}>Notifications</div>
      <Toggle on={enabled && permission === "granted"} label="Browser notifications for new messages" onClick={toggle} />
      <p className={"mt-1 text-xs " + (permission === "denied" ? "text-warn" : "text-faint")}>{HINTS[permission]}</p>
    </section>
  );
}
