import { useEffect, useState } from "react";

// A button for things that can't be undone: the first press asks, the second
// does it. It goes back to normal if you leave it alone.
export default function ConfirmButton({ children, confirm, onConfirm, className = "btn btn-sm", ...rest }) {
  const [asking, setAsking] = useState(false);

  useEffect(() => {
    if (!asking) return;
    const timer = setTimeout(() => setAsking(false), 4000);
    return () => clearTimeout(timer);
  }, [asking]);

  return (
    <button
      {...rest}
      aria-label={asking ? undefined : rest["aria-label"]}
      onBlur={() => setAsking(false)}
      onClick={(e) => {
        if (asking && e.detail > 1) return; // a double-click is not a yes
        setAsking(!asking);
        if (asking) onConfirm();
      }}
      className={className + (asking ? " btn-bad" : "")}
    >
      {asking ? confirm : children}
    </button>
  );
}
