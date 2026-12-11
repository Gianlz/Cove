import { IconArrowDown, IconHash, IconMessageSquare } from "../../components/icons";
import { dayKey, dayLabel } from "./format";
import Message from "./Message";

// Scrollable message history: load-older control, empty state, day
// separators, grouped messages, and the scroll-to-latest button.
export default function MessageList({
  scrollRef,
  onScroll,
  history,
  onLoadOlder,
  messages,
  channel,
  title,
  userID,
  friends,
  onOpenLightbox,
  showScrollDown,
  onScrollToBottom,
}) {
  return (
    <div className="relative flex min-h-0 flex-1 flex-col">
      <div ref={scrollRef} className="flex-1 overflow-y-auto px-5 py-4" onScroll={onScroll}>
        {(history?.more || history?.error) && (
          <div className="text-center">
            {history.error && (
              <p role="alert" className="text-xs text-bad">
                {history.error}
              </p>
            )}
            <button
              disabled={history.loading}
              className="rounded-lg px-3 py-1 text-xs text-mute hover:bg-pop hover:text-bright disabled:opacity-50"
              onClick={onLoadOlder}
            >
              {history.loading ? "Loading…" : history.error ? "Retry history" : "Load older messages"}
            </button>
          </div>
        )}
        {messages.length === 0 ? (
          <div className="fade-in flex min-h-[60%] flex-col items-center justify-center gap-4 text-center">
            <div className="flex h-12 w-12 items-center justify-center rounded-xl border border-line bg-card text-dim">
              {channel.kind === "dm" ? <IconMessageSquare className="h-5 w-5" /> : <IconHash className="h-5 w-5" />}
            </div>
            <p className="text-sm text-mute">
              {channel.kind === "dm"
                ? `This is the beginning of your direct message with ${title}.`
                : `This is the start of #${title}.`}
            </p>
            <p className="text-sm text-faint">Say hi — or drop an image here.</p>
          </div>
        ) : (
          messages.map((m, i) => {
            const prev = messages[i - 1];
            const newDay = !prev || dayKey(prev.created_at) !== dayKey(m.created_at);
            const grouped =
              !newDay &&
              prev.sender_id === m.sender_id &&
              m.created_at - prev.created_at < 5 * 60 * 1000 &&
              !prev.blob &&
              !m.blob;
            return (
              <div key={m.id}>
                {newDay && (
                  <div className="my-5 flex items-center gap-3" role="separator">
                    <div className="h-px flex-1 bg-white/[0.08]" />
                    <span className="font-ui text-xs font-semibold uppercase tracking-widest text-mute">
                      {dayLabel(m.created_at)}
                    </span>
                    <div className="h-px flex-1 bg-white/[0.08]" />
                  </div>
                )}
                <Message
                  msg={m}
                  isOwn={m.sender_id === userID}
                  peerAddr={m.blob ? friends.find((f) => f.id === m.sender_id)?.addr : undefined}
                  grouped={grouped}
                  onOpenLightbox={onOpenLightbox}
                />
              </div>
            );
          })
        )}
      </div>

      {showScrollDown && (
        <button
          onClick={onScrollToBottom}
          aria-label="Scroll to latest message"
          title="Scroll to latest"
          className="pop-in absolute bottom-4 right-5 z-10 flex h-10 w-10 items-center justify-center rounded-full border border-line bg-card/95 text-dim shadow-[0_18px_40px_rgba(0,0,0,0.4)] backdrop-blur-md transition hover:bg-pop hover:text-bright active:scale-[0.97]"
        >
          <IconArrowDown className="h-4 w-4" />
        </button>
      )}
    </div>
  );
}
