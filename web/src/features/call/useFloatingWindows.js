import { useEffect, useRef, useState } from "react";

// Hyprland-style window manager state for the call UI: one floating window per
// participant (key "me" | peer id -> {x, y, w, h, z, max}) plus a draggable dock.
// Placed windows are never moved by the app, only spawned and kept fitted.
export default function useFloatingWindows(peers) {
  // floating windows: key "me" | peer id -> {x, y, w, h, z, max}
  const [tiles, setTiles] = useState({});
  const [dockPos, setDockPos] = useState(null); // null = default bottom-left spot
  const zTop = useRef(1);
  const spawnCount = useRef(0);
  const dockRef = useRef(null);
  const stopGesture = useRef(null);

  // every participant gets a floating window; new ones cascade in from the
  // top-right, placed windows are never moved by the app
  useEffect(() => {
    setTiles((t) => {
      const want = ["me", ...peers.map((p) => String(p.id))];
      const next = {};
      let changed = false;
      for (const k of want) {
        if (t[k]) {
          next[k] = t[k];
          continue;
        }
        const i = spawnCount.current++;
        next[k] = {
          x: Math.max(16, window.innerWidth - 344 - (i % 5) * 24),
          y: 24 + (i % 5) * 24,
          w: 320,
          h: 212,
          z: ++zTop.current,
          max: null,
        };
        changed = true;
      }
      if (Object.keys(next).length !== Object.keys(t).length) changed = true; // someone left
      return changed ? next : t;
    });
  }, [peers]);

  // keep maximized windows fitted when the viewport itself changes
  useEffect(() => {
    const onResize = () =>
      setTiles((t) => {
        let changed = false;
        const next = { ...t };
        for (const k of Object.keys(next)) {
          if (next[k].max) {
            next[k] = { ...next[k], w: window.innerWidth - 32, h: window.innerHeight - 32 };
            changed = true;
          }
        }
        return changed ? next : t;
      });
    window.addEventListener("resize", onResize);
    return () => window.removeEventListener("resize", onResize);
  }, []);

  // ── floating window gestures ─────────────────────────────────────
  const bringToFront = (key) =>
    setTiles((t) => {
      const g = t[key];
      if (!g || g.z === zTop.current) return t;
      return { ...t, [key]: { ...g, z: ++zTop.current } };
    });

  function trackGesture(move) {
    stopGesture.current?.();
    const end = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", end);
      window.removeEventListener("pointercancel", end);
      stopGesture.current = null;
    };
    stopGesture.current = end;
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", end);
    window.addEventListener("pointercancel", end);
  }

  // drag/resize a tile; a maximized window restores itself first, then follows
  // the cursor from its restored geometry
  function beginTileGesture(e, key, mode) {
    if (e.button !== 0) return;
    e.preventDefault();
    e.stopPropagation();
    const cur = tiles[key];
    if (!cur) return;
    const start = cur.max ? { ...cur, ...cur.max, max: null } : cur;
    const sx = e.clientX;
    const sy = e.clientY;
    const clamp = (v, lo, hi) => Math.min(Math.max(v, lo), hi);
    let moving = false;
    const move = (ev) => {
      const dx = ev.clientX - sx;
      const dy = ev.clientY - sy;
      if (!moving && Math.abs(dx) + Math.abs(dy) < 3) return;
      moving = true;
      setTiles((t) => {
        const current = t[key];
        if (!current) return t;
        const g = current.max ? { ...start, z: current.z } : current;
        if (mode === "move") {
          // keep 80px on screen so a window can always be grabbed back
          return {
            ...t,
            [key]: {
              ...g,
              x: clamp(start.x + dx, 80 - start.w, window.innerWidth - 80),
              y: clamp(start.y + dy, 0, window.innerHeight - 40),
            },
          };
        }
        return {
          ...t,
          [key]: {
            ...g,
            w: mode === "e" || mode === "se" ? clamp(start.w + dx, 240, window.innerWidth - start.x) : start.w,
            h: mode === "s" || mode === "se" ? clamp(start.h + dy, 180, window.innerHeight - start.y) : start.h,
          },
        };
      });
    };
    trackGesture(move);
  }

  function toggleTileMax(key) {
    setTiles((t) => {
      const g = t[key];
      if (!g) return t;
      if (g.max) {
        return { ...t, [key]: { ...g, ...g.max, max: null, z: ++zTop.current } };
      }
      return {
        ...t,
        [key]: {
          ...g,
          max: { x: g.x, y: g.y, w: g.w, h: g.h },
          x: 16,
          y: 16,
          w: window.innerWidth - 32,
          h: window.innerHeight - 32,
          z: ++zTop.current,
        },
      };
    });
  }

  // the control dock is draggable too; null position = default bottom-left
  function beginDockGesture(e) {
    if (e.button !== 0 || !dockRef.current) return;
    e.preventDefault();
    const start = dockRef.current.getBoundingClientRect();
    const sx = e.clientX;
    const sy = e.clientY;
    const clamp = (v, lo, hi) => Math.min(Math.max(v, lo), hi);
    const move = (ev) =>
      setDockPos({
        x: clamp(start.left + ev.clientX - sx, 80 - start.width, window.innerWidth - 80),
        y: clamp(start.top + ev.clientY - sy, 0, window.innerHeight - 48),
      });
    trackGesture(move);
  }

  return { tiles, dockPos, dockRef, stopGesture, bringToFront, beginTileGesture, toggleTileMax, beginDockGesture };
}
