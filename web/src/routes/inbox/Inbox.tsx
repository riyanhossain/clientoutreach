import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useLocation, useSearchParams } from "react-router";
import { api } from "../../api/client";
import { PageHeader } from "../../components/PageHeader";
import { agentOf } from "../../nav";
import { plural } from "../leads/format";
import type { LeadDetail } from "../leads/types";
import { Alerts } from "./Alerts";
import { LeadPane } from "./LeadPane";
import { Replies } from "./Replies";
import { Thread } from "./Thread";
import { chosenReply, type InboxPage } from "./reply";

/**
 * Inbox is the alerts above three panes (design/web-r11/inbox.html): the replies, the chosen reply's thread and
 * its lead. Narrower, the lead pane opens from the thread; on a phone one pane shows at a time.
 */
export function Inbox() {
  // from the raw path: useParams decodes %2F, which would let a link put ../ into the API path
  const agent = agentOf(useLocation().pathname) ?? "";
  const [params, setParams] = useSearchParams();
  const [leadOpen, setLeadOpen] = useState(false);
  const current = params.get("class") ?? "";
  const { data } = useQuery({
    queryKey: ["inbox", agent, current],
    queryFn: () =>
      api<InboxPage>(`/api/agents/${agent}/inbox${current ? `?class=${encodeURIComponent(current)}` : ""}`),
    enabled: agent !== "",
  });
  const chosen = data && chosenReply(params, data.replies);
  // a lead ID reaches the API path only as a whole number
  const leadID = chosen && Number.isSafeInteger(chosen.lead_id) && chosen.lead_id > 0 ? chosen.lead_id : 0;
  const lead = useQuery({
    // the lead page's key, so the actions it shares with the thread refresh both
    queryKey: ["lead", agent, String(leadID)],
    queryFn: () => api<LeadDetail>(`/api/agents/${agent}/leads/${leadID}`),
    enabled: agent !== "" && leadID > 0,
  });
  if (!data) return null;

  // on a phone, no ?reply= shows the list, and a chosen reply shows its thread
  const phoneThread = params.has("reply");
  const choose = (id: number) => {
    const next = new URLSearchParams(params);
    next.set("reply", String(id));
    return `?${next}`;
  };

  return (
    <>
      <PageHeader
        title="Inbox"
        sub={
          <span className="tabular-nums">
            {data.total ? (
              <>
                <b>{plural(data.total, "reply", "replies")}.</b> {data.waiting} {data.waiting === 1 ? "is" : "are"}{" "}
                waiting for your answer.
              </>
            ) : (
              <>
                <b>No replies yet.</b> Replies to the agent's emails appear here.
              </>
            )}
          </span>
        }
      />

      <Alerts agent={agent} />

      {data.total > 0 && (
        <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3 frame:grid-cols-[300px_minmax(0,1fr)] xl:grid-cols-[300px_minmax(0,1fr)_280px]">
          <Replies
            data={data}
            current={current}
            chosen={chosen}
            onClass={(cls) => setParams(cls ? { class: cls } : {})}
            onChoose={choose}
            onPick={() => setLeadOpen(false)}
            className={phoneThread ? "max-frame:hidden" : undefined}
          />
          {chosen && (
            <Thread
              key={chosen.id}
              reply={chosen}
              data={lead.data}
              agent={agent}
              onBack={() => {
                setLeadOpen(false);
                setParams(current ? { class: current } : {});
              }}
              onLead={() => setLeadOpen(true)}
              className={`${phoneThread ? "" : "max-frame:hidden"} ${leadOpen ? "max-xl:hidden" : ""}`}
            />
          )}
          {lead.data && (
            <LeadPane
              data={lead.data}
              agent={agent}
              onBack={() => setLeadOpen(false)}
              className={`${leadOpen ? "" : "max-xl:hidden"} ${leadOpen && !phoneThread ? "max-frame:hidden" : ""}`}
            />
          )}
        </div>
      )}
    </>
  );
}
