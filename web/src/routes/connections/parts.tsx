import { useMutation, useQueryClient } from "@tanstack/react-query";
import type { ComponentProps, ReactNode } from "react";
import { useState } from "react";
import { Button } from "../../components/ui/button";
import { Input } from "../../components/ui/input";
import { Label } from "../../components/ui/label";
import { post } from "../channels/parts";
import type { TestResult } from "../channels/types";
import { savedLabel } from "./secret";
import type { SecretState } from "./types";

/**
 * usePost posts a form of agent's and keeps the answer; one that passed
 * refreshes the agent's screens, since it may have saved something.
 */
export function usePost<T extends TestResult = TestResult>(agent: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ path, body }: { path: string; body?: unknown }) => post<T>(`/api/agents/${agent}${path}`, body),
    onSuccess: (r) => {
      if (!r || r.ok) return qc.invalidateQueries({ queryKey: ["agents", agent] });
    },
  });
}

/** failure is what to show when a post did not reach a test at all. */
export const failure: TestResult = { ok: false, lines: ["That did not go through. Reload the page and try again."] };

/** Section is one area of the screen: its title and what it is for beside its panel. */
export function Section({ title, desc, children }: { title: string; desc: ReactNode; children: ReactNode }) {
  return (
    <section aria-label={title} className="grid gap-4 border-t py-6 first:border-t-0 first:pt-0 xl:grid-cols-[300px_minmax(0,1fr)] xl:gap-8">
      <div className="grid content-start gap-2">
        <h2 className="text-section font-semibold">{title}</h2>
        <div className="grid gap-2 text-muted">{desc}</div>
      </div>
      <div className="min-w-0">{children}</div>
    </section>
  );
}

/**
 * SecretField is a write-only secret: once one is kept it shows only that
 * it is ("Key saved · added 11:38") and a Replace button. Left empty, the
 * form sends nothing and the server keeps, and tests with, the kept one.
 */
export function SecretField({
  id,
  label,
  noun,
  state,
  placeholder,
}: {
  id: string;
  label: ReactNode;
  noun: string;
  state: SecretState;
  placeholder: string;
}) {
  const [replacing, setReplacing] = useState(false);
  return (
    <div className="grid gap-2">
      <Label htmlFor={id}>{label}</Label>
      {!state.set || replacing ? (
        <Input id={id} name={id} type="password" autoComplete="off" spellCheck={false} placeholder={placeholder} />
      ) : (
        <div className="flex h-10 items-center gap-2 rounded-control border border-dashed border-control pr-1 pl-3">
          <span className="truncate text-muted">{savedLabel(noun, state, new Date())}</span>
          <Button id={id} variant="ghost" size="sm" className="ml-auto" onClick={() => setReplacing(true)}>
            Replace
          </Button>
        </div>
      )}
    </div>
  );
}

/** Select is a native select drawn like the inputs. */
export function Select(props: ComponentProps<"select">) {
  return (
    <select
      className="h-10 w-full rounded-control border border-control bg-surface px-3 text-ink outline-none focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent"
      {...props}
    />
  );
}

/** text reads a form field as text. */
export const text = (f: FormData, name: string) => String(f.get(name) ?? "");
