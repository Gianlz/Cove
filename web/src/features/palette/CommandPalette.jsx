import { useEffect, useMemo, useRef, useState } from "react";
import { IconSearch } from "../../components/icons";
import Modal from "../../components/Modal";

// How well a name matches: lower is better, -1 is no match. The last resort
// is the letters in order, so "wkp" finds "weekend-plans".
function score(name, query) {
  const text = name.toLowerCase();
  const at = text.indexOf(query);
  if (at === 0) return 0;
  if (at > 0) return /[\s-]/.test(text[at - 1]) ? 1 : 2;
  let from = 0;
  for (const c of query) {
    from = text.indexOf(c, from) + 1;
    if (!from) return -1;
  }
  return 3;
}

// Go anywhere or do anything by typing. `items` are {id, group, name, icon,
// note, run}, already in the order to show them before anything is typed.
export default function CommandPalette({ items, onClose }) {
  const [query, setQuery] = useState("");
  const [at, setAt] = useState(0);
  const list = useRef(null);

  const found = useMemo(() => {
    const q = query.trim().toLowerCase().replace(/^[#@]/, "");
    if (!q) return items;
    return items
      .map((item) => ({ item, rank: score(item.name, q) }))
      .filter(({ rank }) => rank >= 0)
      .sort((a, b) => a.rank - b.rank)
      .map(({ item }) => item);
  }, [items, query]);

  useEffect(() => {
    list.current?.querySelector("[aria-selected=true]")?.scrollIntoView({ block: "nearest" });
  }, [at, found]);

  const run = (item) => {
    onClose();
    item.run();
  };

  function onKeyDown(e) {
    if (e.nativeEvent.isComposing) return;
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
    if (step && found.length) {
      e.preventDefault();
      setAt((at + step + found.length) % found.length);
    } else if (e.key === "Enter" && found[at]) {
      e.preventDefault();
      run(found[at]);
    }
  }

  return (
    <Modal label="Jump to" onClose={onClose} className="mt-[12vh] w-full max-w-xl">
      <div className="flex items-center gap-3 border-b border-line px-4">
        <IconSearch className="h-4 w-4 shrink-0 text-soft" />
        <input
          data-autofocus
          value={query}
          onChange={(e) => {
            setQuery(e.target.value);
            setAt(0);
          }}
          onKeyDown={onKeyDown}
          placeholder="Jump to a channel, a friend or an action"
          role="combobox"
          aria-expanded="true"
          aria-controls="palette-list"
          aria-activedescendant={found[at] ? `palette-${found[at].id}` : undefined}
          aria-label="Jump to"
          autoComplete="off"
          className="h-14 flex-1 bg-transparent text-base text-ink outline-none"
        />
        <span className="kbd">esc</span>
      </div>
      <ul ref={list} id="palette-list" role="listbox" aria-label="Results" className="max-h-[50vh] overflow-y-auto p-2">
        {found.map((item, i) => (
          <li key={item.id} role="presentation">
            {!query && item.group !== found[i - 1]?.group && (
              <div role="presentation" className={"label px-3 pb-1 " + (i ? "pt-4" : "pt-2")}>
                {item.group}
              </div>
            )}
            <div
              id={`palette-${item.id}`}
              role="option"
              aria-selected={i === at}
              onMouseMove={() => i !== at && setAt(i)}
              onClick={() => run(item)}
              className={
                "flex h-11 cursor-pointer items-center gap-3 rounded-lg px-3 text-sm " +
                (i === at ? "bg-pick text-ink" : "text-text")
              }
            >
              <span className="flex w-7 shrink-0 justify-center text-soft">{item.icon}</span>
              <span className="flex-1 truncate">{item.name}</span>
              {item.note && <span className="shrink-0 font-ui text-xs text-soft">{item.note}</span>}
            </div>
          </li>
        ))}
        {found.length === 0 && (
          <li className="px-3 py-8 text-center text-sm text-soft">Nothing called “{query.trim()}”</li>
        )}
      </ul>
    </Modal>
  );
}
