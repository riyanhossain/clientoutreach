import {
  Bell,
  CircleAlert,
  Compass,
  Globe,
  Lightbulb,
  ListChecks,
  Mail,
  Newspaper,
  TriangleAlert,
  UserSearch,
  type LucideIcon,
} from "lucide-react";
import { Link } from "react-router";
import { Pill } from "../../components/Pill";
import { Button } from "../../components/ui/button";
import type { Need } from "../overview/figures";

/** NeedItem is a waiting item; leads to check also link each lead (CO-198). */
export type NeedItem = Need & { leads?: { name: string; href: string }[] };

// Each item's icon follows the screen its button opens.
const icons: Record<string, LucideIcon> = {
  approvals: ListChecks,
  inbox: Bell,
  channels: TriangleAlert,
  connections: Mail,
  suggestions: Lightbulb,
  leads: UserSearch,
  posts: Newspaper,
  strategy: Compass,
  browsers: Globe,
};

function needIcon(need: NeedItem): LucideIcon {
  if (need.stopped) return TriangleAlert;
  const screen = need.href.split("/").find((part) => part in icons);
  return screen ? icons[screen] : CircleAlert;
}

/** NeedRow is one waiting item in a list: its icon, what it is, where, and the button that opens it. compact drops the note and the leads. */
export function NeedRow({ need, compact }: { need: NeedItem; compact?: boolean }) {
  const Icon = needIcon(need);
  return (
    <li className="flex items-center gap-3 border-t border-rule py-3 first:border-t-0 first:pt-0 last:pb-0">
      <span className="grid size-8 flex-none place-items-center rounded-control bg-raised text-muted">
        <Icon aria-hidden="true" className="size-4" strokeWidth={1.75} />
      </span>
      <div className="grid min-w-0 flex-1 gap-0.5">
        <span className="font-medium">{need.what}</span>
        <span className="flex min-w-0 items-center gap-1.5 text-small text-muted">
          {need.stopped && <Pill tone="negative">Stopped</Pill>}
          <span className={compact ? "truncate" : undefined}>{compact ? need.where : `${need.where} · ${need.note}`}</span>
        </span>
        {!compact && need.leads && (
          <ul className="mt-1 flex flex-wrap gap-x-3 gap-y-1 text-small">
            {need.leads.map((l) => (
              <li key={l.href}>
                <Link to={l.href} className="underline">
                  {l.name}
                </Link>
              </li>
            ))}
          </ul>
        )}
      </div>
      <Button asChild size="sm">
        <Link to={need.href}>{need.action}</Link>
      </Button>
    </li>
  );
}
