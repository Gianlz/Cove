import { createContext, useContext, useEffect, useRef, useState } from "react";

const LEAVE_MS = 180; // as long as the leaving animations in styles.css

const Leaving = createContext(false);

// True inside a <Leave> while its content is on its way out.
export const useLeaving = () => useContext(Leaving);

// React removes things at once, so they can't animate away. This keeps showing
// the last content for a moment after `children` becomes empty.
export default function Leave({ children }) {
  const last = useRef(null);
  const [, redraw] = useState(0);
  const open = !!children;
  if (open) last.current = children;

  useEffect(() => {
    if (open || !last.current) return;
    const timer = setTimeout(() => {
      last.current = null;
      redraw((n) => n + 1);
    }, LEAVE_MS);
    return () => clearTimeout(timer);
  }, [open]);

  return <Leaving.Provider value={!open}>{last.current}</Leaving.Provider>;
}

function FoldBox({ children }) {
  const leaving = useLeaving();
  return (
    <div className="fold" data-leaving={leaving || undefined} inert={leaving}>
      <div className="min-h-0 overflow-hidden">{children}</div>
    </div>
  );
}

// Content that unfolds into place and folds away, moving what is below it
// smoothly instead of making it jump.
export function Fold({ children }) {
  return <Leave>{children && <FoldBox>{children}</FoldBox>}</Leave>;
}
