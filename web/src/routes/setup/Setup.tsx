import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { api, ApiError } from "../../api/client";
import { AuthCard, FormError, Hint } from "../../components/AuthCard";
import { Field } from "../../components/Field";
import { Button } from "../../components/ui/button";

const noLink = (
  <Hint>
    Open the setup link from the service's log, or run <code>outreach setup-link</code> on the server to print it
    again.
  </Hint>
);

/**
 * Setup creates the owner account with the one-time code from the setup
 * link (POST /api/auth/setup). The password is asked for twice.
 */
export function Setup() {
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const code = params.get("code") ?? "";
  const [mismatch, setMismatch] = useState(false);
  const setup = useMutation({
    mutationFn: (body: { code: string; email: string; password: string }) =>
      api("/api/auth/setup", { method: "POST", body: JSON.stringify(body) }),
    onSuccess: () => navigate("/", { replace: true }),
  });
  const err = setup.error instanceof ApiError ? setup.error : null;

  if (err?.code === "owner_exists") {
    return (
      <AuthCard title="The owner account exists" sub="This install already has its owner account.">
        <Button asChild variant="primary" size="lg">
          <Link to="/sign-in">Sign in</Link>
        </Button>
      </AuthCard>
    );
  }
  if (!code || err?.code === "bad_code") {
    return (
      <AuthCard
        title="Create the owner account"
        sub={code ? "This setup link has been used or replaced by a newer one." : "This address needs the setup link."}
      >
        {noLink}
      </AuthCard>
    );
  }

  return (
    <AuthCard
      title="Create the owner account"
      sub="One account signs in to every agent. Your email is only your username; nothing is sent to it."
      onSubmit={(e) => {
        e.preventDefault();
        const f = new FormData(e.currentTarget);
        const password = String(f.get("password"));
        const same = password === String(f.get("repeat"));
        setMismatch(!same);
        if (same) setup.mutate({ code, email: String(f.get("email")), password });
      }}
    >
      <Field id="email" label="Email" type="email" autoComplete="username" required error={err?.fields.email} />
      <Field
        id="password"
        label="Password"
        type="password"
        autoComplete="new-password"
        required
        error={err?.fields.password}
      />
      <Field
        id="repeat"
        label="Password again"
        type="password"
        autoComplete="new-password"
        required
        error={mismatch ? "The two passwords differ." : undefined}
      />
      {setup.isError && !err?.fields.email && !err?.fields.password && (
        <FormError>Something went wrong. Try again.</FormError>
      )}
      <Button type="submit" variant="primary" size="lg" disabled={setup.isPending}>
        Create the account
      </Button>
    </AuthCard>
  );
}
