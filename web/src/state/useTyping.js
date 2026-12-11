import { useEffect, useState } from "react";

// Who is typing, per channel: channelID -> { userId -> {name, until} }.
// Entries expire on their own: pulses arrive every ~4s with a 6s TTL.
export default function useTyping() {
  const [typing, setTyping] = useState({}); // channelID -> { userId -> {name, until} }

  // prune expired typing entries once a second; typing pulses are every ~4s
  // with a 6s TTL, so a stopped typist fades out on their own
  useEffect(() => {
    const timer = setInterval(() => {
      setTyping((prev) => {
        const now = Date.now();
        let changed = false;
        const next = {};
        for (const [chID, users] of Object.entries(prev)) {
          const kept = {};
          for (const [u, e] of Object.entries(users)) {
            if (e.until > now) kept[u] = e;
            else changed = true;
          }
          if (Object.keys(kept).length > 0) next[chID] = kept;
          else changed = true;
        }
        return changed ? next : prev;
      });
    }, 1000);
    return () => clearInterval(timer);
  }, []);

  return [typing, setTyping];
}
