// Full-page states shown before the app proper: loading, boot failure, and the
// frame for a page with one thing to do.

export function Wordmark({ className = "text-lg" }) {
  return (
    <span className={"font-ui font-bold tracking-tight text-ink " + className}>
      cove<span className="text-ok">.</span>
    </span>
  );
}

export function Screen({ step, children }) {
  return (
    <main
      className="flex h-full overflow-y-auto p-4"
      style={{
        background: "radial-gradient(60% 50% at 50% 0%, rgba(127,186,153,0.09), transparent), var(--color-side)",
      }}
    >
      <div className="m-auto w-full max-w-md animate-rise">
        <div className="mb-6 flex items-center justify-between px-1">
          <Wordmark className="text-2xl" />
          {step && <span className="label">Step {step} of 2</span>}
        </div>
        <div className="grid justify-items-start gap-5 rounded-2xl border border-line bg-ground p-8 shadow-float max-md:p-6">
          {children}
        </div>
      </div>
    </main>
  );
}

export function SplashScreen() {
  return (
    <main className="flex h-full items-center justify-center">
      <span role="status" aria-label="Opening Cove" className="flex animate-fade items-center gap-3">
        <Wordmark className="text-2xl" />
        <span className="h-2 w-2 animate-breathe rounded-full bg-ok" />
      </span>
    </main>
  );
}

export function BootErrorScreen({ message, onRetry }) {
  return (
    <Screen>
      <h1 className="title">Cove didn't open</h1>
      <p role="alert" className="notice w-full">
        {message}
      </p>
      <p className="text-sm text-soft">Check that Cove is still running in your terminal.</p>
      <button onClick={onRetry} className="btn btn-main">
        Try again
      </button>
    </Screen>
  );
}
