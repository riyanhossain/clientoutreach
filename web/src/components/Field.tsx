import type { ComponentProps } from "react";
import { Input } from "./ui/input";
import { Label } from "./ui/label";

/** Field is a labelled input with the server's message for it shown beneath. */
export function Field({ id, label, error, ...input }: { id: string; label: string; error?: string } & ComponentProps<"input">) {
  return (
    <div className="grid gap-2">
      <Label htmlFor={id}>{label}</Label>
      <Input
        id={id}
        name={id}
        aria-invalid={error ? true : undefined}
        aria-describedby={error ? `${id}-error` : undefined}
        {...input}
      />
      {error && (
        <p id={`${id}-error`} className="text-small text-negative">
          {error}
        </p>
      )}
    </div>
  );
}
