import type { FormEvent, ReactNode } from "react";
import { Brand } from "./Mark";

/** AuthCard is the one card on the frame that the screens before sign-in use (design/web/signin.html). */
export function AuthCard({
  title,
  sub,
  onSubmit,
  children,
}: {
  title: string;
  sub: string;
  onSubmit?: (e: FormEvent<HTMLFormElement>) => void;
  children: ReactNode;
}) {
  return (
    <main className="grid min-h-svh place-items-center p-6">
      <form
        noValidate
        onSubmit={onSubmit}
        className="grid w-[400px] max-w-full gap-5 rounded-sheet border bg-surface p-8"
      >
        <Brand />
        <div>
          <h1 className="text-title font-semibold">{title}</h1>
          <p className="mt-1 text-muted">{sub}</p>
        </div>
        {children}
      </form>
    </main>
  );
}

/** FormError is a message about the whole form, read out as soon as it appears. */
export function FormError({ children }: { children: ReactNode }) {
  return (
    <p role="alert" className="text-negative">
      {children}
    </p>
  );
}

/** Hint is the quiet footnote under the form, with commands in a monospace face. */
export function Hint({ children }: { children: ReactNode }) {
  return <p className="text-small leading-[18px] text-muted [&_code]:rounded [&_code]:bg-raised [&_code]:px-1 [&_code]:font-mono [&_code]:text-ink">{children}</p>;
}
