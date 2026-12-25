import Avatar from "../../components/Avatar";
import { IconArrowDown, IconHash } from "../../components/icons";
import { dayKey, dayLabel } from "./format";
import Message from "./Message";

// The top of a chat's history: who or what it is, like a cover page.
function Beginning({ channel, title }) {
  const dm = channel.kind === "dm";
  return (
    <div className="animate-rise px-5 pb-3 pt-12">
      {dm ? (
        <Avatar id={channel.peer?.id} name={title} size="xl" />
      ) : (
        <span className="flex h-18 w-18 items-center justify-center rounded-2xl border border-line bg-field text-ok">
          <IconHash className="h-8 w-8" />
        </span>
      )}
      <h2 className="title mt-5">{title}</h2>
      <p className="mt-1.5 text-body text-soft">
        {dm
          ? `The start of your messages with ${title}. They stay between your two computers.`
          : "The start of this channel. Say hello, or drop a file anywhere here."}
      </p>
    </div>
  );
}

// Stands in for messages while the first page loads.
const Loading = () => (
  <div role="status" aria-label="Loading messages" className="grid animate-breathe gap-6 px-5 py-4">
    {[60, 35, 75, 45].map((width) => (
      <div key={width} className="flex gap-4">
        <div className="h-10 w-10 shrink-0 rounded-full bg-field" />
        <div className="grid flex-1 content-start gap-2 pt-1">
          <div className="h-3 w-24 rounded bg-field" />
          <div className="h-3 rounded bg-field" style={{ width: width + "%" }} />
        </div>
      </div>
    ))}
  </div>
);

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
      <div ref={scrollRef} className="flex-1 animate-fade overflow-y-auto" onScroll={onScroll}>
        {/* short chats sit at the bottom, next to where you type */}
        <div className="flex min-h-full flex-col justify-end pb-3">
          {(history?.more || history?.error) && (
            <div className="p-4 text-center">
              {history.error && (
                <p role="alert" className="notice mb-3">
                  {history.error}
                </p>
              )}
              <button disabled={history.loading} className="btn btn-sm" onClick={onLoadOlder}>
                {history.loading ? "Loading…" : history.error ? "Retry history" : "Load older messages"}
              </button>
            </div>
          )}
          {history?.loading && messages.length === 0 && <Loading />}
          {history && !history.more && !history.loading && !history.error && (
            <Beginning channel={channel} title={title} />
          )}
          {messages.map((m, i) => {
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
                  <div className="mx-5 mb-1 mt-6 flex items-center gap-4" role="separator">
                    <div className="h-px flex-1 bg-line" />
                    <span className="label">{dayLabel(m.created_at)}</span>
                    <div className="h-px flex-1 bg-line" />
                  </div>
                )}
                <Message msg={m} isOwn={m.sender_id === userID} grouped={grouped} onOpenLightbox={onOpenLightbox} />
              </div>
            );
          })}
        </div>
      </div>

      {showScrollDown && (
        <button
          onClick={onScrollToBottom}
          className="btn btn-sm absolute bottom-2 left-1/2 z-10 -translate-x-1/2 animate-fade rounded-full! border-edge! bg-field! shadow-float"
        >
          Go to latest
          <IconArrowDown className="h-3.5 w-3.5" />
        </button>
      )}
    </div>
  );
}
