import { useEffect, useRef, useState } from "react";
import { onToast } from "../lib/toast";
import { IconCheck, IconX } from "./icons";

const LIFE_MS = { info: 3000, error: 8000 };

export default function Toasts() {
  const [toasts, setToasts] = useState([]);
  const box = useRef(null);
  const newest = useRef(0);
  newest.current = Math.max(newest.current, toasts.at(-1)?.id || 0);

  const dismiss = (id) => {
    setToasts((list) => list.map((t) => (t.id === id ? { ...t, leaving: true } : t)));
    setTimeout(() => setToasts((list) => list.filter((t) => t.id !== id)), 180);
  };

  useEffect(
    () =>
      onToast((t) => {
        setToasts((list) => [...list.slice(-2), t]);
        setTimeout(() => dismiss(t.id), LIFE_MS[t.kind]);
      }),
    [],
  );

  // a popover, shown again for each toast, so it sits above any open dialog
  useEffect(() => {
    if (!newest.current) return;
    box.current.hidePopover();
    box.current.showPopover();
  }, [newest.current]);

  return (
    <div
      ref={box}
      popover="manual"
      className="pointer-events-none fixed inset-x-4 bottom-auto top-20 m-0 w-auto flex-col items-center gap-2 overflow-visible border-0 bg-transparent p-0 open:flex"
    >
      {toasts.map((t) => (
        <div
          key={t.id}
          role={t.kind === "error" ? "alert" : "status"}
          data-leaving={t.leaving}
          className={
            (t.leaving ? "animate-drop " : t.id === newest.current ? "animate-pop " : "") +
            "pointer-events-auto flex max-w-md items-center gap-3 rounded-xl border border-edge bg-field py-2 pl-4 pr-2 text-sm text-ink shadow-float"
          }
        >
          {t.kind === "info" && <IconCheck className="h-4 w-4 shrink-0 text-ok" />}
          <span className={"wrap-anywhere " + (t.kind === "error" ? "text-bad" : "")}>{t.text}</span>
          <button onClick={() => dismiss(t.id)} aria-label="Dismiss" className="icon-btn h-7 w-7">
            <IconX className="h-3.5 w-3.5" />
          </button>
        </div>
      ))}
    </div>
  );
}
