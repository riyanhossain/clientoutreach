import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { api, ApiError } from "../../api/client";
import { Panel } from "../../components/Panel";
import { Button } from "../../components/ui/button";
import { AddToDoNotContact } from "./DoNotContact";

/** Account shows the signed-in email and lets the owner change their password or sign out. */
export function Account() {
  const { data: me, isError } = useQuery({
    queryKey: ["me"],
    queryFn: () => api<{ email: string }>("/api/auth/me"),
  });
  const [oldPassword, setOldPassword] = useState("");
  const [newPassword, setNewPassword] = useState("");
  const [success, setSuccess] = useState("");
  const changePassword = useMutation({
    mutationFn: () => api("/api/auth/password", {
      method: "POST",
      body: JSON.stringify({ old: oldPassword, new: newPassword }),
    }),
    onSuccess: () => {
      setOldPassword("");
      setNewPassword("");
      setSuccess("Password updated. Other sessions have been signed out.");
    },
  });
  const signOut = useMutation({
    mutationFn: () => api("/api/auth/sign-out", { method: "POST" }),
    onSuccess: () => location.assign("/sign-in"),
  });
  const fields = changePassword.error instanceof ApiError ? changePassword.error.fields : {};

  return (
    <div className="grid max-w-3xl gap-5">
      <header>
        <h1 className="text-title font-semibold">Account</h1>
        <p className="mt-1 text-muted">Manage the owner account for this Outreach installation.</p>
      </header>
      {isError && <p className="text-negative" role="alert">Account details could not be loaded.</p>}
      <Panel title="Email address">
        <p className="break-all font-medium">{me?.email ?? "Loading…"}</p>
        <p className="mt-1 text-small text-muted">Used to sign in. Outreach does not send email to this address.</p>
      </Panel>

      <Panel title="Change password">
        <form
          className="grid max-w-xl gap-4"
          onSubmit={(event) => {
            event.preventDefault();
            setSuccess("");
            changePassword.mutate();
          }}
        >
          <label className="grid gap-1.5 text-small font-medium">
            Current password
            <input
              type="password"
              autoComplete="current-password"
              required
              value={oldPassword}
              onChange={(event) => setOldPassword(event.target.value)}
              className="h-9 rounded-control border border-control bg-surface px-3 text-body font-normal text-ink"
            />
            {fields.old && <span className="font-normal text-negative">{fields.old}</span>}
          </label>
          <label className="grid gap-1.5 text-small font-medium">
            New password
            <input
              type="password"
              autoComplete="new-password"
              minLength={12}
              maxLength={256}
              required
              value={newPassword}
              onChange={(event) => setNewPassword(event.target.value)}
              className="h-9 rounded-control border border-control bg-surface px-3 text-body font-normal text-ink"
            />
            <span className="font-normal text-muted">Use 12 to 256 characters.</span>
            {fields.new && <span className="font-normal text-negative">{fields.new}</span>}
          </label>
          {changePassword.isError && !fields.old && !fields.new && (
            <p className="text-small text-negative" role="alert">The password could not be changed. Try again.</p>
          )}
          {success && <p className="text-small text-positive" role="status">{success}</p>}
          <div><Button variant="primary" disabled={changePassword.isPending}>Update password</Button></div>
        </form>
      </Panel>

      <Panel title="Do-not-contact list">
        <div className="flex flex-wrap items-center justify-between gap-4">
          <p className="max-w-prose text-muted">
            Everyone who asked not to be contacted, shared by every agent. A copy is also kept each night in the data folder.
          </p>
          <Button variant="outline" asChild>
            <a href="/api/suppressions.csv" download="do-not-contact.csv">Download the do-not-contact list</a>
          </Button>
        </div>
        <AddToDoNotContact />
      </Panel>

      <Panel title="Sign out">
        <div className="flex flex-wrap items-center justify-between gap-4">
          <p className="text-muted">End this session on this device.</p>
          <Button variant="outline" disabled={signOut.isPending} onClick={() => signOut.mutate()}>Sign out</Button>
        </div>
        {signOut.isError && <p className="mt-3 text-small text-negative" role="alert">Could not sign out. Try again.</p>}
      </Panel>
    </div>
  );
}
