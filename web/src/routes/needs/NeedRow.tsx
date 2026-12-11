import { Link } from "react-router";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import type { Need } from "../overview/figures";

/** NeedRow is one waiting item: what it is, where, and the button that opens it. compact drops the note. */
export function NeedRow({ need, compact }: { need: Need; compact?: boolean }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-0.5 border-b border-rule py-3 last:border-0">
      <span className="font-medium">{need.what}</span>
      <Button asChild size="sm" className="row-span-2">
        <Link to={need.href}>{need.action}</Link>
      </Button>
      <span className="flex min-w-0 items-center gap-1.5 text-small text-muted">
        {need.stopped && <Pill tone="negative">Stopped</Pill>}
        <span className="truncate">{compact ? need.where : `${need.where} · ${need.note}`}</span>
      </span>
    </div>
  );
}
