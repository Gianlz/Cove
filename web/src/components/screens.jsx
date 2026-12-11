// Full-page states shown before the app proper: loading and boot failure.

export function SplashScreen() {
  return (
    <div className="flex h-full items-center justify-center bg-ink">
      <span className="fade-in font-ui text-lg font-bold tracking-tight text-bright">
        cove<span className="text-ok">.</span>
        <span className="pulse-soft ml-2 inline-block h-2 w-2 rounded-full bg-ok align-middle" />
      </span>
    </div>
  );
}

export function BootErrorScreen({ message, onRetry }) {
  return (
    <main className="flex h-full flex-col items-center justify-center gap-3">
      <p role="alert" className="text-sm text-bad">
        {message}
      </p>
      <button onClick={onRetry} className="rounded-lg bg-txt px-4 py-2 text-sm text-deep">
        Try again
      </button>
    </main>
  );
}
