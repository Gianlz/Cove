import { useLayoutEffect, useRef } from "react";
import { useLeaving } from "./Leave";

// A dialog over the app. The native <dialog> keeps keyboard focus inside, makes
// the page behind it inert and gives focus back when it closes. Escape and a
// click outside both close it. Inside <Leave> it fades out. Mark the field to focus with data-autofocus.
export default function Modal({ label, onClose, className = "", children }) {
  const ref = useRef(null);
  const leaving = useLeaving();

  // a layout effect, so closing runs while the dialog is still in the page and
  // the browser can give focus back
  useLayoutEffect(() => {
    if (leaving) return;
    const dialog = ref.current;
    dialog.showModal();
    dialog.querySelector("[data-autofocus]")?.focus();
    return () => {
      dialog.close();
      // If what had focus before is gone, focus stays in here while the dialog
      // fades out, and the next keys you press would be lost.
      if (dialog.contains(document.activeElement)) document.activeElement.blur();
    };
  }, [leaving]);

  return (
    <dialog
      ref={ref}
      aria-label={label}
      data-leaving={leaving || undefined}
      inert={leaving}
      onCancel={(e) => {
        e.preventDefault();
        onClose();
      }}
      onMouseDown={(e) => e.target === ref.current && onClose()}
      className={"modal " + className}
    >
      {children}
    </dialog>
  );
}
