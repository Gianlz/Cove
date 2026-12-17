// Plays the bundled bear.mp3 once per page load, unless the user turned it off
// in Settings. Browsers block audible autoplay until the user interacts with
// the page, so a blocked attempt is retried on the first pointer press or key
// press.
import { loadSettings } from "./settings";

let started = false;

export function playWelcomeSound() {
  if (started || !loadSettings().welcomeSound) return;
  started = true;

  const audio = new Audio(import.meta.env.BASE_URL + "bear.mp3");
  audio.preload = "auto";

  const retryOnInteraction = () => {
    const retry = () => {
      window.removeEventListener("pointerdown", retry, true);
      window.removeEventListener("keydown", retry, true);
      if (!loadSettings().welcomeSound) return; // switched off while waiting
      audio.play().catch((e) => console.warn("welcome sound blocked:", e.message));
    };
    window.addEventListener("pointerdown", retry, true);
    window.addEventListener("keydown", retry, true);
  };

  audio.play().catch((e) => {
    if (e.name === "NotAllowedError") retryOnInteraction();
    else console.warn("welcome sound failed:", e.message);
  });
}
